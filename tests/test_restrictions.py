from datetime import datetime, timedelta, timezone
from unittest.mock import AsyncMock, MagicMock

import pytest
from aiogram.types import CallbackQuery, Message

from queue_bot.handlers.common import Guard
from queue_bot.services import queues, users, restrictions


@pytest.fixture
def student(conn, make_user):
    make_user(1, 'Петренко Іван')
    return users.get_user(conn, 1)


@pytest.mark.asyncio
@pytest.mark.parametrize('kind', ['message', 'callback'])
async def test_guard_stops_blocked_user_before_handler(conn, student, kind):
    restrictions.set_restriction(conn, 100, student['id'], days=1)
    event = MagicMock(spec=Message if kind == 'message' else CallbackQuery)
    event.from_user = MagicMock(id=1)
    if kind == 'message':
        event.chat = MagicMock(type='private')
    event.answer = AsyncMock()
    handler = AsyncMock()
    await Guard()(handler, event, {'conn': conn})
    handler.assert_not_awaited()
    event.answer.assert_awaited()


def test_banned_private_poll_answer_and_counts_are_ignored(conn, student):
    from queue_bot.services import polls
    pid = polls.create_poll(conn, 100, 'Питання', ['Так', 'Ні'])
    polls.register_poll_instance(conn, pid, 1, 1, 'poll-a')
    restrictions.set_restriction(conn, 100, student['id'], days=1)
    assert polls.record_poll_answer(conn, 'poll-a', 1, 'Петренко Іван', [0]) is None
    assert polls.record_poll_state_update(conn, 'poll-a', [1, 0]) is None
    assert polls.get_poll_results(conn, pid)['total_votes_cast'] == 0


def test_expired_ban_restores_notifications_without_student_message(conn, student, monkeypatch):
    from queue_bot.services.updates import get_active_user_ids
    now = datetime.now(timezone.utc)
    restrictions.set_restriction(conn, 100, student['id'], days=1, now=now)
    monkeypatch.setattr(restrictions, 'utc_now', lambda: now + timedelta(days=2))
    assert 1 in get_active_user_ids(conn)
    assert users.list_blocked_users(conn) == []


def test_admin_can_add_student_after_ban_expires(conn, student, monkeypatch):
    now = datetime.now(timezone.utc)
    restrictions.set_restriction(conn, 100, student['id'], days=1, now=now)
    monkeypatch.setattr(restrictions, 'utc_now', lambda: now + timedelta(days=2))
    sid = queues.create_session(conn, 100, 1, 1)
    assert queues.add_student_by_admin(conn, 100, sid, student['id']) == 1


def test_expired_placeholder_can_complete_registration(conn, monkeypatch):
    now = datetime.now(timezone.utc)
    user = users.admin_create_placeholder(conn, 100, 'Мельник Олег')
    restrictions.set_restriction(conn, 100, user['id'], days=1, now=now)
    monkeypatch.setattr(restrictions, 'utc_now', lambda: now + timedelta(days=2))
    claimed = users.register_user(conn, 5, 'Мельник Олег')
    assert claimed['id'] == user['id']
    assert not claimed['is_blocked']
