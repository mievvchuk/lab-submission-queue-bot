from datetime import datetime, timedelta, timezone

import pytest

from queue_bot.services import queues, swap_requests
from queue_bot.services.errors import BotError
from queue_bot.storage import database


@pytest.fixture
def pair(conn, make_user):
    sid = queues.create_session(conn, 100, 1, 1)
    make_user(1, 'Студент Один')
    make_user(2, 'Студент Два')
    queues.join_queue(conn, 1, sid)
    queues.join_queue(conn, 2, sid)
    a, b = queues.get_entries(conn, sid)
    return a['id'], b['id']


NOW = datetime(2026, 10, 29, 10, tzinfo=timezone.utc)


def test_pending_duplicate_and_reverse_blocked_until_exact_deadline(conn, pair):
    a, b = pair
    request = swap_requests.create(conn, 1, a, b, now=NOW)
    for actor, left, right in [(1, a, b), (2, b, a)]:
        with pytest.raises(BotError, match='10 хв'):
            swap_requests.create(conn, actor, left, right, now=NOW + timedelta(minutes=9, seconds=59))
    newer = swap_requests.create(conn, 1, a, b, now=NOW + timedelta(minutes=10))
    assert newer['token'] != request['token']
    assert conn.execute('SELECT status FROM swap_requests WHERE id = ?', (request['id'],)).fetchone()['status'] == 'expired'
    with pytest.raises(BotError, match='10 хв'):
        swap_requests.respond(conn, 2, request['token'], accept=True, now=NOW + timedelta(minutes=10))
    assert queues.get_entry(conn, a)['position'] == 1


def test_request_survives_restart_and_expires_for_both_answers(conn, pair, db_path):
    a, b = pair
    request = swap_requests.create(conn, 1, a, b, now=NOW)
    reopened = database.connect(db_path)
    try:
        for accept in (False, True):
            with pytest.raises(BotError, match='10 хв'):
                swap_requests.respond(reopened, 2, request['token'], accept=accept, now=NOW + timedelta(minutes=10))
        assert reopened.execute('SELECT status FROM swap_requests WHERE id = ?', (request['id'],)).fetchone()['status'] == 'expired'
    finally:
        reopened.close()


def test_only_recipient_can_accept_once_and_a_fresh_request_allows_another_swap(conn, pair):
    a, b = pair
    request = swap_requests.create(conn, 1, a, b, now=NOW)
    with pytest.raises(BotError):
        swap_requests.respond(conn, 1, request['token'], accept=True, now=NOW)
    swap_requests.respond(conn, 2, request['token'], accept=True, now=NOW)
    assert queues.get_entry(conn, a)['position'] == 2
    for when in (NOW, NOW + timedelta(hours=1)):
        with pytest.raises(BotError):
            swap_requests.respond(conn, 2, request['token'], accept=True, now=when)
        assert queues.get_entry(conn, a)['position'] == 2
    fresh = swap_requests.create(conn, 1, a, b, now=NOW)
    swap_requests.respond(conn, 2, fresh['token'], accept=True, now=NOW)
    assert queues.get_entry(conn, a)['position'] == 1


def test_decline_and_failed_delivery_allow_retry(conn, pair):
    a, b = pair
    request = swap_requests.create(conn, 1, a, b, now=NOW)
    swap_requests.respond(conn, 2, request['token'], accept=False, now=NOW)
    fresh = swap_requests.create(conn, 1, a, b, now=NOW)
    swap_requests.cancel_delivery(conn, fresh['token'])
    assert swap_requests.create(conn, 1, a, b, now=NOW)['token'] != fresh['token']


def test_request_rejects_reused_slot_and_changed_queue(conn, pair):
    a, b = pair
    request = swap_requests.create(conn, 1, a, b, now=NOW)
    sid = queues.get_entry(conn, b)['session_id']
    queues.leave_queue(conn, 2, sid)
    queues.join_queue(conn, 2, sid)
    with pytest.raises(BotError):
        swap_requests.respond(conn, 2, request['token'], accept=True, now=NOW)
    assert queues.get_entry(conn, a)['position'] == 1


def test_sender_ownership_and_cross_queue_rejected(conn, pair, make_user):
    a, b = pair
    with pytest.raises(BotError):
        swap_requests.create(conn, 2, a, b, now=NOW)
    sid = queues.create_session(conn, 100, 2, 1)
    queues.join_queue(conn, 2, sid)
    other = queues._own_active_entry(conn, 2, sid)
    with pytest.raises(BotError):
        swap_requests.create(conn, 1, a, other['id'], now=NOW)


def test_rejoining_another_slot_cannot_duplicate_pending_student_pair(conn, pair):
    a, b = pair
    sid = queues.get_entry(conn, a)['session_id']
    swap_requests.create(conn, 1, a, b, now=NOW)
    queues.leave_queue(conn, 1, sid)
    queues.join_queue(conn, 1, sid)
    new_entry = queues._own_active_entry(conn, 1, sid)
    assert new_entry['id'] != a
    with pytest.raises(BotError, match='10 хв'):
        swap_requests.create(conn, 1, new_entry['id'], b, now=NOW)


@pytest.mark.asyncio
@pytest.mark.parametrize('path', ['direct', 'notification'])
async def test_both_send_paths_share_duplicate_guard_and_delivery_retry(conn, pair, monkeypatch, path):
    from unittest.mock import AsyncMock, MagicMock
    from aiogram.types import Message
    from queue_bot.handlers import student
    a, b = pair
    monkeypatch.setattr(student, 'open_queue_screen', AsyncMock())
    event = MagicMock()
    event.from_user.id = 1
    event.bot.send_message = AsyncMock()
    event.message = MagicMock(spec=Message)
    event.message.edit_text = AsyncMock()
    event.text = '✅ Підтвердити обмін'
    sender, target = queues.get_entry(conn, a), queues.get_entry(conn, b)
    event.data = swap_requests.notification_button(sender, target)
    state = AsyncMock()
    state.get_data.return_value = {'session_id': queues.get_entry(conn, a)['session_id'], 'target_entry_id': b,
                                   'swap_snapshot': swap_requests.snapshot(sender, target)}
    subjects = [{'id': 1, 'name': 'Предмет', 'teachers': [{'id': 1, 'name': 'Викладач'}]}]

    async def send():
        if path == 'direct':
            await student.send_swap_request(event.bot, conn, subjects, 1, queues.get_entry(conn, a),
                                            queues.get_entry(conn, b), swap_requests.snapshot(sender, target))
        else:
            await student.swap_request_from_notification(event, conn, subjects)

    event.bot.send_message.side_effect = RuntimeError('delivery failed')
    with pytest.raises(BotError):
        await send()
    event.bot.send_message.side_effect = None
    await send()
    assert '10 хв' in event.bot.send_message.call_args.args[1]
    request = conn.execute("SELECT * FROM swap_requests WHERE status = 'pending'").fetchone()
    keyboard = event.bot.send_message.call_args.kwargs['reply_markup']
    assert keyboard.inline_keyboard[0][0].callback_data == f"sw_yes:{request['token']}"
    with pytest.raises(BotError, match='10 хв'):
        await send()
    assert event.bot.send_message.await_count == 2


@pytest.mark.asyncio
@pytest.mark.parametrize('accept', [True, False])
async def test_answer_handlers_reject_expired_and_preupgrade_buttons(conn, pair, monkeypatch, accept):
    from unittest.mock import AsyncMock, MagicMock
    from queue_bot.handlers import student
    a, b = pair
    request = swap_requests.create(conn, 1, a, b, now=NOW)
    monkeypatch.setattr(swap_requests, 'utc_now', lambda: NOW + timedelta(minutes=10))
    event = MagicMock()
    event.from_user.id = 2
    event.bot.send_message = AsyncMock()
    prefix = 'sw_yes' if accept else 'sw_no'
    event.data = f"{prefix}:{request['token']}"
    handler = student.swap_accept if accept else student.swap_decline
    with pytest.raises(BotError, match='10 хв'):
        await handler(event, conn, [])
    event.data = f'{prefix}:{a}:{b}'
    with pytest.raises(BotError, match='застарів'):
        await handler(event, conn, [])
    event.bot.send_message.assert_not_awaited()
    assert queues.get_entry(conn, a)['position'] == 1


def card_callback(user_id=1):
    from unittest.mock import AsyncMock, MagicMock
    callback = MagicMock(answer=AsyncMock(), bot=AsyncMock())
    callback.from_user.id = user_id
    return callback


@pytest.mark.asyncio
async def test_stale_choice_and_confirmation_never_invite_replacement(conn, pair, make_user, monkeypatch):
    from unittest.mock import AsyncMock
    from queue_bot.handlers import student
    a, b = pair
    sid = queues.get_entry(conn, a)['session_id']
    data = {'session_id': sid}
    state = AsyncMock()
    state.get_data.side_effect = lambda: dict(data)
    state.update_data.side_effect = lambda **kw: data.update(kw)
    monkeypatch.setattr(student, 'open_queue_screen', AsyncMock())
    callback = card_callback()
    await student._swap_list(callback, state, conn, [], sid, 1)
    assert list(data['swap_choices']) == [str(b)]
    await student._swap_confirm(callback, state, conn, [], sid, str(b))
    assert data['swap_target'] == b
    old_button = swap_requests.notification_button(queues.get_entry(conn, a), queues.get_entry(conn, b))
    queues.leave_queue(conn, 2, sid)
    make_user(3, 'Student Three')
    queues.join_queue(conn, 3, sid, position=2)
    with pytest.raises(BotError):
        await student._swap_send(callback, state, conn, [], sid)
    callback.data = old_button
    with pytest.raises(BotError):
        await student.swap_request_from_notification(callback, conn, [])
    # Застарілий вибір зі списку не надсилає запит новому студенту на тому ж місці.
    await student._swap_confirm(callback, state, conn, [], sid, str(b))
    callback.answer.assert_awaited()
    callback.bot.send_message.assert_not_awaited()
    assert conn.execute('SELECT COUNT(*) FROM swap_requests').fetchone()[0] == 0


@pytest.mark.asyncio
async def test_swap_page_clamps_and_stops_when_sender_leaves(conn, pair, monkeypatch):
    from unittest.mock import AsyncMock
    from queue_bot.handlers import student
    sid = queues.get_entry(conn, pair[0])['session_id']
    state = AsyncMock()
    state.get_data.return_value = {'session_id': sid}
    monkeypatch.setattr(student, 'open_queue_screen', AsyncMock())
    await student._swap_list(card_callback(), state, conn, [], sid, 3)
    markup = student.open_queue_screen.await_args.kwargs['markup']
    assert [b.callback_data for row in markup.inline_keyboard for b in row][0] == f'queue:{sid}:swapto:{pair[1]}'
    queues.leave_queue(conn, 1, sid)
    with pytest.raises(BotError):
        await student._swap_list(card_callback(), state, conn, [], sid, 1)


def test_move_between_selection_and_create_rejected(conn, pair):
    a, b = pair
    expected = swap_requests.snapshot(queues.get_entry(conn, a), queues.get_entry(conn, b))
    queues.move_up(conn, 100, b)
    with pytest.raises(BotError):
        swap_requests.create(conn, 1, a, b, expected=expected)
