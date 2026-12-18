from unittest.mock import AsyncMock
import pytest
import pytest_asyncio
from aiohttp.test_utils import TestClient, TestServer
from tests.test_mini_app import headers
from queue_bot.web import create_web_app

@pytest_asyncio.fixture
async def feature_client(conn, make_user):
    make_user(1, 'Петренко Іван')
    make_user(2, 'Коваль Андрій')
    make_user(100, 'Адмін Власник')
    catalog=[{'id':1,'name':'Тестовий модуль Альфа','teachers':[{'id':1,'name':'Викладач'}]},
             {'id':7,'name':'Курсова робота з ТЕХ','teachers':[{'id':1,'name':'Викладач'}]}]
    app=create_web_app(conn=conn, subjects=catalog, bot=AsyncMock(), bot_token='123456:offline-test-token')
    async with TestClient(TestServer(app)) as client:
        yield client


@pytest.mark.asyncio
async def test_student_creates_valid_queue_and_duplicate_returns_existing(feature_client,conn):
    payload={'subject_id':1,'teacher_id':1,'type':'normal'}
    response=await feature_client.post('/api/miniapp/queues',headers=headers(),json=payload)
    assert response.status==200
    sid=(await response.json())['session_id']
    again=await feature_client.post('/api/miniapp/queues',headers=headers(),json=payload)
    assert (await again.json())['session_id']==sid
    assert (await feature_client.post('/api/miniapp/queues',headers=headers(),json={**payload,'teacher_id':999})).status==400


@pytest.mark.asyncio
async def test_private_bug_reports_and_proposals_never_leak_between_students(feature_client,conn):
    assert (await feature_client.post('/api/miniapp/bugs',headers=headers(),json={'text':'Не працює кнопка'})).status==200
    mine=await (await feature_client.get('/api/miniapp/bugs',headers=headers())).json()
    peer=await (await feature_client.get('/api/miniapp/bugs',headers=headers(2))).json()
    assert len(mine['items'])==1 and peer['items']==[]
    assert 'user_telegram_id' not in mine['items'][0]
    assert (await feature_client.post('/api/miniapp/proposals',headers=headers(),json={'kind':'teacher','subject_id':1,'teacher_name':'Інший Викладач'})).status==200
    own=await (await feature_client.get('/api/miniapp/proposals',headers=headers())).json()
    peer=await (await feature_client.get('/api/miniapp/proposals',headers=headers(2))).json()
    assert len(own['items'])==1 and peer['items']==[]
    assert 'user_telegram_id' not in own['items'][0]


@pytest.mark.asyncio
async def test_bug_screenshot_is_private_and_large_description_reaches_owner(feature_client,conn):
    import base64
    from types import SimpleNamespace
    from queue_bot.mini_app import api
    bot=feature_client.server.app[api.CONTEXT]['bot']
    bot.send_photo.return_value=SimpleNamespace(photo=[SimpleNamespace(file_id='test-photo')])
    png=base64.b64encode(b'\x89PNG\r\n\x1a\n' + b'offline-photo').decode()
    response=await feature_client.post('/api/miniapp/bugs',headers=headers(),json={'text':'Опис '*350,'image':png})
    assert response.status==200
    assert all(len(call.kwargs.get('caption',''))<=1024 for call in bot.send_photo.await_args_list)
    assert bot.send_message.await_count>=1
    rid=(await response.json())['report_id']
    assert (await feature_client.get(f'/api/miniapp/bugs/{rid}/photo',headers=headers(2))).status==403
