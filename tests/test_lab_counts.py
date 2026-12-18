
import pytest

from queue_bot.services import queues
from queue_bot.services.errors import BotError


@pytest.mark.parametrize('bad', [0, -1, 21, 1.5, True, '2'])
def test_invalid_quantity_cannot_create_or_modify_entry(conn, make_user, bad):
    make_user(1, 'Петренко Іван')
    sid = queues.create_session(conn, 100, 1, 1)
    with pytest.raises(BotError):
        queues.join_queue(conn, 1, sid, lab_count=bad)
    assert queues.get_entries(conn, sid) == []
    queues.join_queue(conn, 1, sid, lab_count=2)
    with pytest.raises(BotError):
        queues.set_own_lab_selection(conn, 1, sid, [bad], planned_minutes=20)
    assert queues.get_entries(conn, sid)[0]['lab_count'] == 2


def test_transfer_retry_and_archive_preserve_quantity(conn, make_user):
    make_user(1, 'Петренко Іван')
    sid = queues.create_session(conn, 100, 1, 1)
    queues.join_queue(conn, 1, sid, lab_count=2)
    queues.finish_own_entry(conn, 1, sid, passed=False)
    entry = queues.get_entries(conn, sid)[0]
    new = queues.finish_session(conn, 100, sid, create_new=True, carry={entry['id']: 3})
    assert [r['lab_count'] for r in queues.get_entries(conn, new)] == [None, None, 2]
    assert queues.get_entry(conn, entry['id'])['lab_count'] == 2
    with pytest.raises(BotError):
        queues.set_own_lab_selection(conn, 1, sid, [1], planned_minutes=20)
