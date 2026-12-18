import json

import pytest

from queue_bot.services import queues
from queue_bot.services.errors import BotError


def test_invalid_selection_and_unselected_pass_preserve_numbered_entry(conn, make_user):
    make_user(1, 'Петренко Іван')
    sid = queues.create_session(conn, 100, 1, 1)
    queues.join_queue(conn, 1, sid, lab_numbers=[1, 2], planned_minutes=20)
    entry = queues.get_entries(conn, sid)[0]
    with pytest.raises(BotError):
        queues.set_own_lab_selection(conn, 1, sid, [])
    with pytest.raises(BotError):
        queues.record_own_passed_lab_numbers(conn, 1, sid, [3], entry_id=entry['id'], expected_revision=entry['entry_revision'])
    assert json.loads(queues.get_entries(conn, sid)[0]['selected_labs']) == [1, 2]
