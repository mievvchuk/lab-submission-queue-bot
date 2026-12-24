"""Статуси помилок, обмеження частоти й перевірка готовності."""
from unittest.mock import AsyncMock, MagicMock

import pytest
from aiohttp.test_utils import TestClient, TestServer

from queue_bot import web as web_module
from queue_bot.mini_app import api
from queue_bot.services import queues
from tests.test_mini_app import client, headers  # noqa: F401
from tests.test_navigation_bans import app  # noqa: F401


@pytest.mark.asyncio
async def test_missing_and_stale_records_have_distinct_statuses(client, conn):  # noqa: F811
    assert (await client.get('/api/miniapp/queues/999', headers=headers())).status == 404
    sid = queues.create_session(conn, 100, 1, 1)
    queues.join_queue(conn, 1, sid)
    entry = queues.get_entries(conn, sid)[0]
    stale = await client.post(f'/api/miniapp/queues/{sid}/leave', headers=headers(),
                              json={'entry_id': entry['id'], 'revision': entry['entry_revision'] + 1})
    assert stale.status == 409 and 'змінився' in (await stale.json())['error']
    assert queues.get_user_position(conn, 1, sid) == 1


@pytest.mark.asyncio
async def test_rate_limit_is_per_student_and_expires(client, monkeypatch):  # noqa: F811
    monkeypatch.setitem(api.RATE_LIMITS, 'GET', 2)
    url = '/api/miniapp/history'
    assert [(await client.get(url, headers=headers(1))).status for _ in range(3)] == [200, 200, 429]
    blocked = await client.get(url, headers=headers(1))
    assert blocked.headers['Retry-After'] == '60'
    assert (await client.get(url, headers=headers(2))).status == 200
    monkeypatch.setattr(api, 'RATE_WINDOW', 0)
    assert (await client.get(url, headers=headers(1))).status == 200


@pytest.mark.asyncio
async def test_api_health_reports_database_state_without_details(client, monkeypatch):  # noqa: F811
    response = await client.get('/api/health')
    assert response.status == 200 and set(await response.json()) == {'status', 'version'}

    broken = MagicMock()
    broken.execute.side_effect = RuntimeError('postgresql://user:secret@host/db')
    server = web_module.create_web_app(conn=broken, bot=AsyncMock(), bot_token='x')
    async with TestClient(TestServer(server)) as other:
        first = await other.get('/api/health')
        assert first.status == 503 and 'secret' not in await first.text()
        await other.get('/api/health')
    broken.execute.assert_called_once()


@pytest.mark.asyncio
async def test_long_bug_report_with_photo_stays_readable(app, conn):  # noqa: F811
    from queue_bot.services import bugs
    from tests.test_navigation_bans import last, send
    bugs.create_bug_report(conn, 1, 'я' * 2000, photo_file_id='photo')
    await send(app, '🐞 Баг-репорти', 100)
    captions = [getattr(call.args[0], 'caption', None) for call in app[1].call_args_list if call.args]
    assert all(len(text) <= 1024 for text in captions if isinstance(text, str))
    assert 'я' * 2000 in last(app).text
