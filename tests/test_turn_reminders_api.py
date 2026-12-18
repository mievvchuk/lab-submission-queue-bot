from unittest.mock import AsyncMock

import pytest

from tests.test_mini_app import client, headers
from tests import queue_fixtures
from queue_bot.handlers import attendance as handlers
from queue_bot.services import attendance as a, queues


@pytest.mark.asyncio
async def test_bot_completion_question_does_not_grade_and_extension_uses_student_input(conn, make_user, monkeypatch):
    monkeypatch.setattr(a, 'now_seconds', lambda: 10000)
    make_user(1, 'Петренко Іван')
    sid = queues.create_session(conn, 100, 1, 1)
    queues.join_queue(conn, 1, sid, lab_numbers=[1, 2], planned_minutes=20)
    a.start(conn, 100, sid)
    def token():
        return a.view(conn, sid, 1)['own']['token']
    a.respond(conn, 1, token(), 'present')
    a.respond(conn, 1, token(), 'ready')
    callback = AsyncMock()
    callback.from_user.id = 1
    state = AsyncMock()
    callback.data = f'att:{token()}:review'
    await handlers.attendance_answer(callback, state, conn, [])
    assert not queue_fixtures.get_history(conn, sid)
    assert queues.get_entries(conn, sid)[0]['passed_labs'] == '[]'
    callback.data = f'att:{token()}:extend'
    await handlers.attendance_answer(callback, state, conn, [])
    state.set_state.assert_awaited_with(handlers.TurnTime.minutes)
    state.get_data.return_value = {'turn_token':token(),'turn_action':'extend'}
    message = AsyncMock()
    message.from_user.id = 1
    message.text = '7'
    await handlers.turn_time(message, state, conn, [])
    assert a.view(conn, sid, 1)['own']['turn_due'] == 10420
