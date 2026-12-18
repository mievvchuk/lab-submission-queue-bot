import pytest

from queue_bot.services import queues, restrictions, users
from queue_bot.services.errors import BotError


def complete(conn, uid, sid, numbers, entry):
    return queues.record_own_passed_lab_numbers(
        conn, uid, sid, numbers, entry_id=entry['id'], expected_revision=entry['entry_revision']
    )


def test_old_confirmation_cannot_finish_a_new_entry_and_blocked_user_cannot_finish(conn, make_user):
    make_user(1, 'Петренко Іван')
    sid = queues.create_session(conn, 100, 1, 1)
    queues.join_queue(conn, 1, sid, lab_numbers=[1, 2])
    old = queues.get_entries(conn, sid)[0]
    queues.leave_queue(conn, 1, sid)
    queues.join_queue(conn, 1, sid, lab_numbers=[1, 2])
    with pytest.raises(BotError):
        complete(conn, 1, sid, [1, 2], old)
    current = queues.get_entries(conn, sid)[0]
    with pytest.raises(BotError):
        complete(conn, 999, sid, [1, 2], current)
    restrictions.set_restriction(conn, 100, users.get_user(conn, 1)['id'], days=1)
    with pytest.raises(BotError):
        complete(conn, 1, sid, [1, 2], current)
