"""Пауза, закриття, відновлення та архів черги."""
from concurrent.futures import ThreadPoolExecutor
from unittest.mock import AsyncMock

import pytest
from aiogram.exceptions import TelegramForbiddenError

from queue_bot.services import attendance, queue_lifecycle, queues
from queue_bot.services.errors import BotError, PermissionDenied
from queue_bot.services.lesson_notifier import deliver
from queue_bot.storage import database as db
from tests.test_attendance import answer, lesson, own  # noqa: F401
from tests.test_mini_app import client, headers  # noqa: F401
from tests.test_navigation_bans import app, click, inline, last, send  # noqa: F401


def actions(conn):
    return [row['action'] for row in conn.execute("SELECT action FROM admin_log ORDER BY id").fetchall()]


def status(conn, sid):
    return queues.get_session(conn, sid)['status']


def test_pause_blocks_joining_keeps_places_and_resume_reopens(conn, make_user):
    make_user(1, 'Петренко Іван')
    make_user(2, 'Коваль Андрій')
    sid = queues.create_session(conn, 100, 1, 1)
    queues.join_queue(conn, 1, sid)
    assert queue_lifecycle.change(conn, 100, sid, 'pause') == (True, [1])
    with pytest.raises(BotError, match='призупинено'):
        queues.join_queue(conn, 2, sid)
    assert queues.get_user_position(conn, 1, sid) == 1
    assert queue_lifecycle.change(conn, 100, sid, 'resume') == (True, [1])
    assert queues.join_queue(conn, 2, sid) == (2, 2)


def test_repeated_action_changes_nothing_and_notifies_nobody(conn, make_user):
    make_user(1, 'Петренко Іван')
    sid = queues.create_session(conn, 100, 1, 1)
    queues.join_queue(conn, 1, sid)
    queue_lifecycle.change(conn, 100, sid, 'close')
    assert queue_lifecycle.change(conn, 100, sid, 'close') == (False, [])
    assert actions(conn).count('close_session') == 1


def test_only_admin_changes_state(conn, make_user):
    make_user(1, 'Петренко Іван')
    sid = queues.create_session(conn, 100, 1, 1)
    for action in queue_lifecycle.ACTIONS:
        with pytest.raises(PermissionDenied):
            queue_lifecycle.change(conn, 1, sid, action)
    with pytest.raises(PermissionDenied):
        queue_lifecycle.archive(conn, 1, sid)
    assert status(conn, sid) == 'open'


def test_archive_keeps_history_and_cannot_be_reopened(conn, make_user):
    make_user(1, 'Петренко Іван')
    sid = queues.create_session(conn, 100, 1, 1)
    queues.join_queue(conn, 1, sid)
    queue_lifecycle.archive(conn, 100, sid)
    assert status(conn, sid) == 'archived'
    assert queues.student_history(conn, 1)[0][0]['status_text'] == 'Прибрано адміністратором'
    with pytest.raises(BotError):
        queue_lifecycle.change(conn, 100, sid, 'resume')


def test_paused_queue_still_occupies_its_subject_and_teacher(conn):
    sid = queues.create_session(conn, 100, 1, 1)
    queue_lifecycle.change(conn, 100, sid, 'pause')
    with pytest.raises(BotError, match='призупинена'):
        queues.create_session(conn, 100, 1, 1)


def test_capacity_limits_only_self_signup(conn, make_user):
    for uid, name in ((1, 'Петренко Іван'), (2, 'Коваль Андрій'), (3, 'Шевченко Олег')):
        make_user(uid, name)
    sid = queues.create_session(conn, 100, 1, 1)
    queue_lifecycle.update_settings(conn, 100, sid, description=' Аудиторія 1 ', capacity=1)
    assert queues.get_session(conn, sid)['description'] == 'Аудиторія 1'
    queues.join_queue(conn, 1, sid)
    with pytest.raises(BotError, match='ліміт'):
        queues.join_queue(conn, 2, sid)
    queues.leave_queue(conn, 1, sid)
    assert queues.join_queue(conn, 2, sid, 1)[0] == 1
    for bad in (0, 101, True):
        with pytest.raises(BotError):
            queue_lifecycle.update_settings(conn, 100, sid, description='', capacity=bad)


def test_two_admins_pausing_at_once_produce_one_change(db_url):
    conn = db.connect(db_url)
    try:
        conn.execute('INSERT INTO admins(telegram_id) VALUES (100) ON CONFLICT DO NOTHING')
        sid = queues.create_session(conn, 100, 1, 1)
        def pause(_):
            own_conn = db.connect(db_url)
            try:
                return queue_lifecycle.change(own_conn, 100, sid, 'pause')[0]
            finally:
                own_conn.close()
        with ThreadPoolExecutor(4) as pool:
            assert sorted(pool.map(pause, range(4))) == [False, False, False, True]
        assert actions(conn).count('pause_session') == 1
    finally:
        conn.close()


@pytest.mark.asyncio
async def test_pause_stops_calls_and_does_not_consume_response_time(conn, lesson):  # noqa: F811
    sid, clock = lesson
    answer(conn, sid, 1, 'present')
    answer(conn, sid, 2, 'present')
    await deliver(AsyncMock(), conn, [])
    deadline = own(conn, sid, 1)['deadline']
    queue_lifecycle.change(conn, 100, sid, 'pause')
    clock[0] += 1800
    bot = AsyncMock()
    attendance.tick(conn)
    await deliver(bot, conn, [])
    assert own(conn, sid, 1)['state'] == 'called' and not bot.send_message.called
    with pytest.raises(BotError, match='призупинено'):
        answer(conn, sid, 1, 'ready')
    queue_lifecycle.change(conn, 100, sid, 'resume')
    attendance.tick(conn)
    assert own(conn, sid, 1)['deadline'] == deadline + 1800
    answer(conn, sid, 1, 'ready')
    assert own(conn, sid, 1)['state'] == 'serving'


def test_closed_queue_keeps_serving_those_already_in_it(conn, lesson):  # noqa: F811
    sid, _ = lesson
    queue_lifecycle.change(conn, 100, sid, 'close')
    answer(conn, sid, 1, 'present')
    assert own(conn, sid, 1)['state'] == 'called'


def test_admin_calls_skipped_student_again_but_never_two_at_once(conn, lesson):  # noqa: F811
    sid, _ = lesson
    answer(conn, sid, 1, 'present')
    first, second = [row['id'] for row in queues.get_entries(conn, sid)[:2]]
    with pytest.raises(BotError, match='Петренко'):
        attendance.correct(conn, 100, second, 'call')
    attendance.correct(conn, 100, first, 'skipped')
    attendance.correct(conn, 100, first, 'call')
    assert own(conn, sid, 1)['state'] == 'called'


def test_legacy_closed_queue_opens_once_during_upgrade(conn):
    sid = queues.create_session(conn, 100, 1, 1)
    conn.execute('ALTER TABLE queue_sessions DROP CONSTRAINT queue_sessions_status_check')
    conn.execute("ALTER TABLE queue_sessions ADD CONSTRAINT queue_sessions_status_check "
                 "CHECK (status IN ('open', 'closed', 'archived'))")
    conn.execute("UPDATE queue_sessions SET status = 'closed' WHERE id = ?", (sid,))
    conn.init_schema()
    assert status(conn, sid) == 'open'
    queue_lifecycle.change(conn, 100, sid, 'close')
    conn.init_schema()
    assert status(conn, sid) == 'closed'


@pytest.mark.asyncio
async def test_api_changes_state_once_and_survives_blocked_recipient(client, conn):  # noqa: F811
    sid = queues.create_session(conn, 100, 1, 1)
    queues.join_queue(conn, 1, sid)
    queues.join_queue(conn, 2, sid)
    from queue_bot.mini_app.api import CONTEXT
    bot = client.app[CONTEXT]['bot']
    bot.send_message.side_effect = [TelegramForbiddenError(method=None, message='blocked'), None]
    url = f'/api/miniapp/admin/queues/{sid}'
    assert (await client.post(url, headers=headers(1), json={'action': 'pause'})).status == 403
    for _ in range(2):
        result = await client.post(url + '?mode=admin', headers=headers(100), json={'action': 'pause'})
        payload = await result.json()
        assert result.status == 200 and payload['status'] == 'paused', payload
    assert [call.args[0] for call in bot.send_message.call_args_list] == [1, 2]
    assert (await client.post(f'/api/miniapp/queues/{sid}/join', headers=headers(100), json={})).status == 400
    detail = await (await client.get(f'/api/miniapp/queues/{sid}', headers=headers(1))).json()
    assert detail['status'] == 'paused' and detail['my_position'] == 1


@pytest.mark.asyncio
async def test_bot_card_offers_state_actions_and_hides_joining(app, conn):  # noqa: F811
    sid = queues.create_session(conn, 100, 1, 1)
    await click(app, f'aq:{sid}:open', 100)
    assert {'⏸ Призупинити', '🔒 Закрити запис', '📦 Завершити чергу'} <= set(inline(app))
    await click(app, f'aq:{sid}:pause', 100)
    assert '▶️ Відновити чергу' in inline(app) and 'призупинено' in last(app).text
    await click(app, f'queue:{sid}:open', 1)
    assert 'призупинено' in last(app).text and '➕ Стати в чергу' not in inline(app)
    await click(app, f'aq:{sid}:archive', 100)
    assert status(conn, sid) == 'paused'
    await click(app, f'aq:{sid}:archiveok', 100)
    assert status(conn, sid) == 'archived'
