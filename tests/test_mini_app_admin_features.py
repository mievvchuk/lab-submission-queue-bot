import base64
from datetime import datetime, timedelta
from types import SimpleNamespace
from unittest.mock import AsyncMock

import pytest
import pytest_asyncio
from aiohttp.test_utils import TestClient, TestServer

from tests import queue_fixtures
from queue_bot import config
from queue_bot.mini_app import admin_api, api
from queue_bot.services import admins, polls, queues
from queue_bot.web import create_web_app
from tests.test_mini_app import TOKEN, headers
@pytest_asyncio.fixture
async def admin_client(conn, make_user, monkeypatch, tmp_path):
    for uid, name in [(1, 'Студент Тестовий'), (100, 'Власник Тестовий'), (101, 'Адмін Тестовий')]:
        make_user(uid, name)
    admins.add_admin(conn, 100, 101)
    monkeypatch.setattr(config, 'SCHEDULE_PATH', str(tmp_path / 'schedule.json'))
    monkeypatch.setattr(config, 'MINI_APP_URL', 'https://example.test/app/')
    catalog = [{'id': 1, 'name': 'Програмування', 'teachers': [{'id': 1, 'name': 'Викладач'}]}]
    bot = AsyncMock()
    bot.get_me.return_value = SimpleNamespace(username='test_bot')
    app = create_web_app(conn=conn, subjects=catalog, bot=bot, bot_token=TOKEN)
    # Parent integrates setup; this fixture also works before that edit arrives.
    if not any('/admin/manage/' in str(route.resource) for route in app.router.routes()):
        admin_api.setup(app)
    async with TestClient(TestServer(app)) as client:
        yield client


async def post(client, section, data, uid=100):
    return await client.post('/api/miniapp/admin/manage/' + section + '?mode=admin', headers=headers(uid), json=data)


@pytest.mark.asyncio
async def test_admin_sections_require_signed_current_role_and_admin_mode(admin_client, conn):
    for section in ['subjects', 'group', 'history', 'replacements', 'saturdays', 'owner', 'admins', 'bugs', 'proposals']:
        path = '/api/miniapp/admin/manage/' + section
        assert (await admin_client.get(path)).status == 401
        assert (await admin_client.get(path, headers=headers(1))).status == 403
        assert (await admin_client.get(path, headers=headers(100))).status == 403
        assert (await admin_client.get(path+'?mode=admin', headers=headers(100))).status == 200


@pytest.mark.asyncio
async def test_owner_only_sections_reject_regular_admin(admin_client):
    for section in ['owner', 'admins', 'bugs', 'proposals']:
        assert (await admin_client.get('/api/miniapp/admin/manage/'+section+'?mode=admin', headers=headers(101))).status == 403


@pytest.mark.asyncio
async def test_removed_report_endpoints_return_gone_without_exposing_data(admin_client):
    for suffix in ['', '&format=csv', '&format=pdf', '&format=pdf&subject_id=1']:
        path = '/api/miniapp/admin/manage/reports?mode=admin'+suffix
        assert (await admin_client.get(path, headers=headers(1))).status == 403
        for uid in (100, 101):
            result = await admin_client.get(path, headers=headers(uid))
            assert result.status == 410
            assert 'прибрано' in (await result.json())['error']


@pytest.mark.asyncio
async def test_recognition_rechecks_role_after_network_wait(admin_client, conn, monkeypatch):
    from queue_bot.services import recognition
    async def revoke(*args, **kwargs):
        conn.execute('DELETE FROM admins WHERE telegram_id = 101')
        return {'replacements': []}
    monkeypatch.setattr(recognition, 'recognize_replacements_from_images', revoke)
    image = base64.b64encode(b'\xff\xd8\xffplaceholder').decode()
    assert (await post(admin_client, 'replacements', {'action': 'recognize', 'images': [image]}, 101)).status == 403


def native_bot(bot):
    bot.send_poll.return_value = SimpleNamespace(message_id=5, poll=SimpleNamespace(id='tg-poll'))
    return bot


@pytest.mark.asyncio
async def test_mini_app_no_longer_serves_polls(admin_client):
    for path in ('/api/miniapp/polls', '/api/miniapp/polls/1'):
        assert (await admin_client.get(path, headers=headers(1))).status == 404
    assert (await admin_client.post('/api/miniapp/polls/1/vote', headers=headers(1), json={'options': [0]})).status in (404, 405)
    for result in (await admin_client.get('/api/miniapp/admin/manage/polls?mode=admin', headers=headers(100)),
                   await post(admin_client, 'polls', {'action': 'create', 'question': 'Так?', 'options': ['Так', 'Ні'], 'target': 'private'})):
        assert result.status == 400
    assert 'group_chat_id' not in await (await admin_client.get('/api/miniapp/admin/manage/owner?mode=admin', headers=headers(100))).json()


@pytest.mark.asyncio
@pytest.mark.parametrize('anonymous,multiple', [(True, False), (False, True)])
async def test_group_poll_is_native_telegram_poll_even_with_mini_app(admin_client, conn, anonymous, multiple):
    polls.set_group_chat_id(conn, -1001234567890)
    bot = native_bot(admin_client.app[api.CONTEXT]['bot'])
    pid = polls.create_poll(conn, 100, 'У групі?', ['Так', 'Ні'], anonymous, multiple, 'group')
    assert await polls.publish_poll(bot, conn, pid) == (1, 0)
    kwargs = bot.send_poll.call_args.kwargs
    assert kwargs['chat_id'] == -1001234567890 and kwargs['options'] == ['Так', 'Ні']
    assert kwargs['is_anonymous'] is anonymous and kwargs['allows_multiple_answers'] is multiple
    assert not polls.is_miniapp_poll(conn, pid)
    assert all('web_app' not in str(call) and 't.me/' not in str(call) for call in bot.send_message.call_args_list)
    if not anonymous:
        assert polls.record_poll_answer(conn, 'tg-poll', 1, 'Студент Тестовий', [0, 1]) == pid
        assert polls.get_poll_results(conn, pid)['total_voters'] == 1


@pytest.mark.asyncio
async def test_private_poll_is_sent_as_native_ballot_to_each_student(admin_client, conn):
    from queue_bot.services.updates import get_active_user_ids
    bot = native_bot(admin_client.app[api.CONTEXT]['bot'])
    pid = polls.create_poll(conn, 100, 'Коли?', ['Сьогодні', 'Завтра'], True, False, 'private')
    sent, failed = await polls.publish_poll(bot, conn, pid)
    assert sent == len(get_active_user_ids(conn)) == bot.send_poll.await_count and failed == 0


@pytest.mark.asyncio
async def test_legacy_mini_app_poll_keeps_votes_and_never_gets_native_ballot(admin_client, conn):
    pid = polls.create_poll(conn, 100, 'Старе?', ['Так', 'Ні'], False)
    conn.execute("INSERT INTO bot_state (key, value) VALUES (?, '1')", (f'miniapp_poll:{pid}',))
    conn.execute("INSERT INTO poll_votes (poll_id, voter_telegram_id, voter_name, option_index) VALUES (?, 1, 'Студент Тестовий', 1)", (pid,))
    bot = native_bot(admin_client.app[api.CONTEXT]['bot'])
    assert await polls.send_poll_to_single_user(bot, conn, pid, 1) is False
    bot.send_poll.assert_not_awaited()
    assert [o['count'] for o in polls.get_poll_results(conn, pid)['options']] == [0, 1]
    await polls.close_poll_and_summarize(bot, conn, pid)
    assert polls.get_poll(conn, pid)['status'] == 'closed'
    assert [o['count'] for o in polls.get_poll_results(conn, pid)['options']] == [0, 1]


@pytest.mark.asyncio
async def test_legacy_anonymous_group_counts_and_native_identity(admin_client, conn):
    pid = polls.create_poll(conn, 100, 'Питання', ['Так', 'Ні'], True, False, 'group')
    polls.register_poll_instance(conn, pid, -100, 1, 'anonymous')
    polls.record_poll_state_update(conn, 'anonymous', [3, 2])
    assert polls.get_poll_results(conn, pid)['total_votes_cast'] == 5
    pid = polls.create_poll(conn, 100, 'Питання', ['Так', 'Ні'], False)
    polls.register_poll_instance(conn, pid, 1, 2, 'identified')
    polls.record_poll_answer(conn, 'identified', 1, 'Native', [0])
    polls.record_poll_answer(conn, 'identified', 1, 'Native', [1])
    assert polls.get_poll_results(conn, pid)['total_voters'] == 1
    conn.execute('UPDATE polls SET closes_at = ? WHERE id = ?', ((datetime.now(polls.UK_TZ)-timedelta(seconds=1)).isoformat(), pid))
    assert polls.record_poll_answer(conn, 'identified', 1, 'Native', [0]) is None
    assert polls.record_poll_state_update(conn, 'identified', [5, 5]) is None


@pytest.mark.asyncio
async def test_expired_legacy_close_captures_final_native_snapshot_and_rejects_late_events(admin_client, conn):
    closing = (datetime.now(polls.UK_TZ)-timedelta(seconds=1)).isoformat()
    pid = polls.create_poll(conn, 100, 'Питання', ['Так', 'Ні'], True, closes_at=closing)
    polls.register_poll_instance(conn, pid, 1, 2, 'expired-private')
    assert polls.record_poll_state_update(conn, 'expired-private', [1, 0]) is None
    bot = admin_client.app[api.CONTEXT]['bot']
    bot.stop_poll.return_value = SimpleNamespace(options=[SimpleNamespace(voter_count=0), SimpleNamespace(voter_count=1)])
    await polls.close_poll_and_summarize(bot, conn, pid)
    assert [option['count'] for option in polls.get_poll_results(conn, pid)['options']] == [0, 1]
    assert polls.record_poll_state_update(conn, 'expired-private', [1, 0]) is None


@pytest.mark.asyncio
async def test_admin_deletes_queue_and_all_completed_history(admin_client, conn):
    from queue_bot.services import attendance, swap_requests

    sid = queues.create_session(conn, 100, 1, 1)
    queues.join_queue(conn, 1, sid)
    queues.join_queue(conn, 100, sid)
    queues.join_queue(conn, 101, sid)
    done, sender, target = queues.get_entries(conn, sid)
    queues.mark_done(conn, 100, done['id'])
    attendance.start(conn, 100, sid)
    swap_requests.create(conn, 100, sender['id'], target['id'])
    payload = {'action': 'delete', 'session_id': sid}
    assert (await post(admin_client, 'history', payload, uid=1)).status == 403
    assert (await post(admin_client, 'history', payload, uid=101)).status == 200

    assert queues.get_session(conn, sid) is None
    assert not queues.get_entries(conn, sid)
    assert not queue_fixtures.get_history(conn, sid)
    assert attendance.active_run(conn, sid) is None
    assert conn.execute('SELECT status FROM swap_requests WHERE session_id = ?', (sid,)).fetchone() is None
    assert queues.create_session(conn, 100, 1, 1) != sid
    assert (await post(admin_client, 'history', payload, uid=101)).status == 400
