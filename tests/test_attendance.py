from unittest.mock import AsyncMock

import pytest

from queue_bot.services import attendance as a, queues
from queue_bot.services.lesson_notifier import deliver
from queue_bot.services.errors import BotError


@pytest.fixture
def lesson(conn, make_user, monkeypatch):
    clock = [10000]
    monkeypatch.setattr(a, 'now_seconds', lambda: clock[0])
    for uid, name in enumerate(('Петренко Іван', 'Коваль Андрій', 'Шевченко Олег', 'Мельник Олена'), 1):
        make_user(uid, name)
    sid = queues.create_session(conn, 100, 1, 1)
    for uid in (1, 2, 3, 4):
        queues.join_queue(conn, uid, sid, lab_numbers=[1, 2], planned_minutes=15)
    # These tests exercise an already collected roll call.
    a.start(conn, 100, sid, minutes=90, now=clock[0] - 600)
    return sid, clock


def own(conn, sid, uid):
    return a.view(conn, sid, uid)['own']


def answer(conn, sid, uid, action, **kwargs):
    return a.respond(conn, uid, own(conn, sid, uid)['token'], action, **kwargs)


@pytest.mark.asyncio
async def test_unanswered_late_reminder_does_not_hold_next_turn(conn, lesson):
    sid, clock = lesson
    answer(conn, sid, 1, 'late', minutes=5)
    answer(conn, sid, 2, 'present')
    answer(conn, sid, 2, 'ready')
    answer(conn, sid, 3, 'present')
    clock[0] += 300
    a.tick(conn)
    await deliver(AsyncMock(), conn, [])
    assert own(conn, sid, 1)['state'] == 'pending'
    queues.finish_own_entry(conn, 2, sid, passed=True)
    a.tick(conn)
    assert own(conn, sid, 3)['state'] == 'called'


@pytest.mark.asyncio
async def test_partial_pass_keeps_turn_until_finish_then_remaining_moves_to_tail(conn, lesson):
    sid, _ = lesson
    entry = queues.get_entries(conn, sid)[0]
    with pytest.raises(BotError, match='дочекайтеся'):
        a.require_turn(conn, queues.get_entry(conn, entry['id']))
    answer(conn, sid, 1, 'present')
    await deliver(AsyncMock(), conn, [])
    answer(conn, sid, 1, 'ready')
    entry = queues.get_entries(conn, sid)[0]
    remaining = queues.record_own_passed_lab_numbers(conn, 1, sid, [1], entry_id=entry['id'], expected_revision=entry['entry_revision'])
    assert remaining == [2]
    assert own(conn, sid, 1)['state'] == 'serving'
    assert queues.get_user_position(conn, 1, sid) == 1
    queues.finish_own_entry(conn, 1, sid, passed=False)
    assert queues.get_user_position(conn, 1, sid) == 4
    entry = queues.get_entry(conn, entry['id'])
    assert entry['selected_labs'] == '[2]'
    assert entry['passed_labs'] == '[1]'
    assert entry['labs_passed'] == 1


@pytest.mark.asyncio
async def test_warning_exactly_two_people_ahead_and_no_repeated_delivery(conn, lesson):
    sid, _ = lesson
    bot = AsyncMock()
    for uid in (1, 2, 3):
        answer(conn, sid, uid, 'present')
    await deliver(bot, conn, [])
    warnings = [c for c in bot.send_message.call_args_list if 'залишилося двоє' in c.args[1]]
    assert len(warnings) == 1 and warnings[0].args[0] == 3
    a.tick(conn)
    await deliver(bot, conn, [])
    assert len([c for c in bot.send_message.call_args_list if 'залишилося двоє' in c.args[1]]) == 1


@pytest.mark.parametrize('state', ['pending', 'present', 'late', 'absent', 'not_ready', 'skipped'])
def test_actual_out_of_order_results_do_not_take_over_current_turn(conn, lesson, state):
    sid, _ = lesson
    answer(conn, sid, 1, 'present')
    answer(conn, sid, 1, 'ready')
    if state == 'skipped':
        a.correct(conn, 100, own(conn, sid, 2)['entry_id'], 'skipped')
    elif state != 'pending':
        action = {'not_ready':'skip'}.get(state, state)
        answer(conn, sid, 2, action, **({'minutes':25} if state == 'late' else {}))
    assert own(conn, sid, 2)['state'] == state
    current = dict(own(conn, sid, 1))
    entry = queues.get_entries(conn, sid)[1]
    with pytest.raises(BotError):
        queues.record_own_passed_lab_numbers(conn, 3, sid, [1], entry_id=entry['id'], expected_revision=entry['entry_revision'])
    remaining = queues.record_own_passed_lab_numbers(conn, 2, sid, [1], entry_id=entry['id'], expected_revision=entry['entry_revision'])
    assert remaining == [2]
    assert queues.get_user_position(conn, 2, sid) == 2
    assert dict(own(conn, sid, 1)) == current
    with pytest.raises(BotError):
        queues.record_own_passed_lab_numbers(conn, 2, sid, [1], entry_id=entry['id'], expected_revision=entry['entry_revision'])
    queues.finish_own_entry(conn, 2, sid, passed=False)
    assert queues.get_user_position(conn, 2, sid) == 4
    assert dict(own(conn, sid, 1)) == current
    updated = queues.get_entry(conn, entry['id'])
    assert updated['passed_labs'] == '[1]' and updated['selected_labs'] == '[2]'
    assert queues.record_own_passed_lab_numbers(conn, 2, sid, [2], entry_id=entry['id'], expected_revision=updated['entry_revision']) == []
    assert queues.get_entry(conn, entry['id'])['status'] == 'completed'
    assert dict(own(conn, sid, 1)) == current
