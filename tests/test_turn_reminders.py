from unittest.mock import AsyncMock

import pytest

from tests.test_attendance import lesson, own, answer
from queue_bot.services import attendance as a, queues
from queue_bot.services.errors import BotError
from queue_bot.services.lesson_notifier import deliver


def begin(conn, sid):
    answer(conn, sid, 1, 'present')
    answer(conn, sid, 1, 'ready')
    answer(conn, sid, 2, 'present')


@pytest.mark.asyncio
async def test_extension_replaces_old_deadline_and_rejects_old_buttons(conn, lesson):
    sid, clock = lesson
    begin(conn, sid)
    clock[0] += 900
    a.tick(conn)
    await deliver(AsyncMock(), conn, [])
    old_deadline = own(conn, sid, 1)['deadline']
    token = own(conn, sid, 1)['token']
    clock[0] += 599
    answer(conn, sid, 1, 'extend', minutes=5)
    extended = own(conn, sid, 1)
    assert extended['deadline'] is None and extended['turn_due'] == clock[0] + 300
    with pytest.raises(BotError):
        a.respond(conn, 1, token, 'extend', minutes=5)
    clock[0] = old_deadline
    a.tick(conn)
    assert own(conn, sid, 1)['state'] == 'serving'
    clock[0] = extended['turn_due']
    a.tick(conn)
    await deliver(AsyncMock(), conn, [])
    assert own(conn, sid, 1)['deadline'] == clock[0] + 600


@pytest.mark.asyncio
async def test_reminder_waits_for_delivery_and_does_not_repeat(conn, lesson):
    sid, clock = lesson
    begin(conn, sid)
    clock[0] += 900
    a.tick(conn)
    bot = AsyncMock()
    bot.send_message.side_effect = RuntimeError('offline')
    await deliver(bot, conn, [])
    clock[0] += 601
    a.tick(conn)
    assert own(conn, sid, 1)['state'] == 'serving' and own(conn, sid, 1)['deadline'] is None
    bot.send_message.side_effect = None
    await deliver(bot, conn, [])
    assert own(conn, sid, 1)['deadline'] == clock[0] + 600
    bot.reset_mock()
    a.tick(conn)
    await deliver(bot, conn, [])
    assert not any('Ви вже завершили' in c.args[1] for c in bot.send_message.call_args_list)


@pytest.mark.asyncio
async def test_expired_answer_cannot_extend_or_mark_success_before_worker_tick(conn, lesson):
    sid, clock = lesson
    begin(conn, sid)
    clock[0] += 900
    a.tick(conn)
    await deliver(AsyncMock(), conn, [])
    clock[0] += 600
    with pytest.raises(BotError):
        answer(conn, sid, 1, 'extend', minutes=5)
    with pytest.raises(BotError):
        queues.finish_own_entry(conn, 1, sid, passed=True)
    a.tick(conn)
    assert queues.get_user_position(conn, 1, sid) == 1


def test_missing_estimate_requires_student_duration_not_a_guessed_default(conn, make_user, monkeypatch):
    monkeypatch.setattr(a, 'now_seconds', lambda: 10000)
    make_user(1, 'Петренко Іван')
    sid = queues.create_session(conn, 100, 1, 1)
    queues.join_queue(conn, 1, sid)
    a.start(conn, 100, sid)
    answer(conn, sid, 1, 'present')
    with pytest.raises(BotError, match='скільки хвилин'):
        answer(conn, sid, 1, 'ready')
    answer(conn, sid, 1, 'ready', minutes=20)
    assert own(conn, sid, 1)['turn_due'] == 11200


@pytest.mark.parametrize('minutes', [0, -1, True, 1.5, 241, None])
def test_invalid_or_foreign_extension_does_not_change_timer(conn, lesson, minutes):
    sid, _ = lesson
    begin(conn, sid)
    before = dict(own(conn, sid, 1))
    with pytest.raises(BotError):
        answer(conn, sid, 1, 'extend', minutes=minutes)
    with pytest.raises(BotError):
        a.respond(conn, 2, before['token'], 'extend', minutes=5)
    assert dict(own(conn, sid, 1)) == before


def test_upgrade_of_already_serving_student_keeps_results_and_starts_from_known_estimate(db_url, conn, monkeypatch):
    from queue_bot.storage import database as db
    from queue_bot.services import users
    monkeypatch.setattr(a, 'now_seconds', lambda: 10000)
    users.register_user(conn, 1, 'Петренко Іван')
    sid = queues.create_session(conn, 100, 1, 1)
    queues.join_queue(conn, 1, sid, lab_numbers=[1,2], planned_minutes=15)
    entry = queues.get_entries(conn, sid)[0]
    # База до появи нагадувань: колонки turn_due ще немає, студент уже здає.
    conn.execute('ALTER TABLE lesson_attendance DROP COLUMN turn_due')
    rid = conn.execute('INSERT INTO lesson_runs(session_id,started_at,ends_at) VALUES (?,9000,20000) RETURNING id', (sid,)).fetchone()['id']
    conn.execute("INSERT INTO lesson_attendance(run_id,entry_id,user_id,state,token) VALUES (?,?,?,'serving','legacy-turn')", (rid,entry['id'],entry['user_id']))
    conn.close()
    new = db.connect(db_url)
    try:
        a.tick(new)
        assert own(new, sid, 1)['turn_due'] == 10900
        assert queues.get_entries(new, sid)[0]['selected_labs'] == '[1, 2]'
        assert queues.get_user_position(new, 1, sid) == 1
    finally:
        new.close()
