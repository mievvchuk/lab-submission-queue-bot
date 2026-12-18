import pytest

from queue_bot.services import attendance, queues, users
from queue_bot.services.errors import BotError
from tests.test_mini_app import client, headers
def test_hundredth_slot_and_admin_removal_preserve_number(conn, make_user):
    make_user(1,'Петренко Іван')
    make_user(2,'Коваль Андрій')
    sid = queues.create_session(conn,100,1,1)
    queues.join_queue(conn,1,sid,position=100)
    row = queues._own_active_entry(conn,1,sid)
    queues.remove_entry(conn,100,row['id'])
    assert queues.get_entries(conn,sid)[99]['user_id'] is None
    queues.join_queue(conn,2,sid,position=100)
    assert queues.get_user_position(conn,2,sid) == 100
    for pos in (0,101,True,1.5):
        with pytest.raises(BotError):
            queues.join_queue(conn,1,sid,position=pos)


def test_vacant_slot_never_inherits_attendance_or_laboratory_results(conn, make_user):
    make_user(1,'Петренко Іван')
    make_user(2,'Коваль Андрій')
    sid = queues.create_session(conn,100,1,1)
    queues.join_queue(conn,1,sid,position=14,lab_numbers=[1,2],planned_minutes=15)
    attendance.start(conn,100,sid)
    attendance.respond(conn,1,attendance.view(conn,sid,1)['own']['token'],'present')
    queues.leave_queue(conn,1,sid)
    queues.join_queue(conn,2,sid,position=14,lab_numbers=[3],planned_minutes=10)
    attendance.tick(conn)
    state = attendance.view(conn,sid,2)
    assert state['own']['state'] == 'pending'
    assert queues._own_active_entry(conn,2,sid)['selected_labs'] == '[3]'


@pytest.mark.asyncio
async def test_no_append_or_admin_shift_beyond_limit(client, conn):
    sid = queues.create_session(conn, 100, 1, 1)
    queues.join_queue(conn, 1, sid, position=100)
    url = f'/api/miniapp/queues/{sid}'
    data = await (await client.get(url, headers=headers(2))).json()
    assert data['append_position'] is None
    with pytest.raises(BotError):
        queues.join_queue(conn, 2, sid)
    with pytest.raises(BotError):
        queues.add_student_by_admin(conn, 100, sid, users.get_user(conn, 2)['id'], position=100)
    queues.join_queue(conn, 2, sid, position=99)
    assert len(queues.get_entries(conn, sid)) == 100
    assert queues.get_user_position(conn, 1, sid) == 100
