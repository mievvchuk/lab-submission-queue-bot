import hashlib
import hmac
import json
import time
from urllib.parse import urlencode
from unittest.mock import AsyncMock

import pytest
import pytest_asyncio
from aiohttp.test_utils import TestClient, TestServer

from queue_bot import config
from queue_bot.mini_app.api import CONTEXT
from queue_bot.mini_app.auth import authenticate, AuthenticationError
from queue_bot.services import queues
from queue_bot.web import create_web_app


TOKEN = '123456:offline-test-token'


def signed(uid=1, *, when=None, **extra):
    data = {'auth_date': str(int(time.time()) if when is None else when),
            'user': json.dumps({'id': uid, 'first_name': 'Тест'}, separators=(',', ':')), **extra}
    secret = hmac.new(b'WebAppData', TOKEN.encode(), hashlib.sha256).digest()
    data['hash'] = hmac.new(secret, '\n'.join(f'{k}={v}' for k, v in sorted(data.items())).encode(), hashlib.sha256).hexdigest()
    return urlencode(data)


def headers(uid=1):
    return {'Authorization': 'tma ' + signed(uid)}


def test_authentication_proves_identity_not_unsafe_user_field():
    assert authenticate(signed(123), TOKEN) == 123
    with pytest.raises(AuthenticationError):
        authenticate(signed().replace('auth_date=', 'auth_date=1'), TOKEN)


def test_authentication_rejects_missing_expired_future_and_duplicate_fields():
    for value in ['', 'user=1', signed(when=1), signed(when=1700000120), signed(when=1700000000)+'&user=forged']:
        with pytest.raises(AuthenticationError):
            authenticate(value, TOKEN, now=1700000000)


@pytest_asyncio.fixture
async def client(conn, make_user):
    make_user(1, 'Петренко Іван')
    make_user(2, 'Коваль Андрій')
    make_user(100, 'Адмін Власник')
    subjects = [{'id': 1, 'name': 'Програмування', 'teachers': [{'id': 1, 'name': 'Викладач'}]},
                {'id': 7, 'name': 'Курсова', 'teachers': [{'id': 1, 'name': 'Викладач'}]}]
    app = create_web_app(conn=conn, subjects=subjects, bot=AsyncMock(), bot_token=TOKEN)
    async with TestClient(TestServer(app)) as test_client:
        yield test_client


@pytest.mark.asyncio
async def test_timetable_returns_five_slots_separately_from_real_lessons(client, monkeypatch, tmp_path):
    path = tmp_path / 'schedule.json'
    path.write_text(json.dumps({'tuesday': [{'pair': 2, 'subject': 'Тестовий модуль Гама'}]}), encoding='utf-8')
    monkeypatch.setattr(config, 'SCHEDULE_PATH', str(path))
    for date in ('2026-11-03', '2026-11-08'):
        result = await client.get('/api/miniapp/schedule?date=' + date, headers=headers())
        assert result.status == 200
        data = await result.json()
        assert len(data['slots']) == 5
        assert data['slots'][4] == {'number': 5, 'startTime': '14:50', 'endTime': '16:10', 'lessons': []}
        assert len(data['lessons']) == (1 if date == '2026-11-03' else 0)
        assert data['slots'][0]['lessons'] == []


@pytest.mark.asyncio
async def test_health_and_shell_public_but_private_api_requires_signed_identity(client):
    assert (await client.get('/')).status == 200
    assert (await client.get('/app/')).status == 200
    assert (await client.get('/app/app.js')).status == 200
    assert (await client.get('/api/miniapp/bootstrap')).status == 401
    assert (await client.get('/api/miniapp/bootstrap?telegram_id=100')).status == 401
    response = await client.get('/api/miniapp/bootstrap', headers=headers(999))
    assert response.status == 200 and (await response.json())['me']['is_registered'] is False
    assert (await client.get('/api/miniapp/not-a-route', headers=headers())).status == 404


@pytest.mark.asyncio
async def test_admin_identifiers_require_explicit_admin_mode(client):
    assert (await client.get('/api/miniapp/admin/users', headers=headers(100))).status == 403
    assert (await client.get('/api/miniapp/admin/users?mode=admin', headers=headers(100))).status == 200


def test_unsafe_mini_app_urls_fail_runtime_validation(monkeypatch):
    for url in ['http://example.com/app/', 'https://user:password@example.com/app/', 'javascript:alert(1)', 'https://example.com/app/#bad']:
        monkeypatch.setenv('BOT_TOKEN', TOKEN)
        monkeypatch.setattr(config, 'DATABASE_URL', ':memory:')
        monkeypatch.setattr(config, 'OWNER_ID', 100)
        monkeypatch.setattr(config, 'MINI_APP_URL', url, raising=False)
        with pytest.raises(RuntimeError, match='MINI_APP_URL'):
            config.validate_runtime()


@pytest.mark.asyncio
async def test_week_matches_seven_days_across_year_boundary(client):
    url = '/api/miniapp/schedule?date='
    response = await client.get(url+'2026-12-31&view=week', headers=headers())
    assert response.status == 200
    week = await response.json()
    assert len(week) == 7
    assert week[0]['date'] == '2026-12-28' and week[-1]['date'] == '2027-01-03'
    for day in week:
        assert day == await (await client.get(url+day['date'], headers=headers())).json()


def test_card_query_count_does_not_grow_with_list(conn, make_user):
    from queue_bot.mini_app.payloads import queue_cards, queue_view
    from queue_bot.services import attendance
    from tests.sample_catalog import sample_catalog
    make_user(1, 'Student One')
    subjects = sample_catalog()
    for i in range(1, 11):
        sid = queues.create_session(conn, 100, i, 1)
        if i == 1:
            queues.join_queue(conn, 1, sid, position=3)
    sessions = queues.list_sessions(conn, ('open',))
    assert len(sessions) == 10
    for active in [False, True]:
        if active:
            attendance.start(conn, 100, sessions[-1]['id'])
        queries = []
        execute = conn.execute
        conn.execute = lambda sql, params=(): (queries.append(sql), execute(sql, params))[1]
        try:
            cards = queue_cards(conn, subjects, sessions, 1, {})
        finally:
            del conn.execute
        assert len(queries) == (3 if active else 2)
        assert cards == [queue_view(conn, subjects, row, 1, pair_plans={}) for row in sessions]
        assert cards[-1]['my_position'] == 3 and cards[-1]['count'] == 1


@pytest.mark.asyncio
async def test_registration_in_mini_app_notifies_administrators(client):
    response = await client.post('/api/miniapp/register', headers=headers(55), json={'full_name': 'Новенька Олена'})
    assert response.status == 200
    bot = client.server.app[CONTEXT]['bot']
    assert [call.args[0] for call in bot.send_message.await_args_list] == [100]
    assert 'Новенька Олена' in bot.send_message.await_args.args[1]
