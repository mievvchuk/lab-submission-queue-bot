"""Історія черг студента та команди швидкого доступу."""
import pytest

from queue_bot import config
from queue_bot.services import journal, queues
from tests.test_mini_app import client, headers  # noqa: F401
from tests.test_navigation_bans import app, click, last, send  # noqa: F401


def finish(conn, uid, times=1):
    sid = queues.create_session(conn, 100, 1, 1)
    for _ in range(times):
        queues.join_queue(conn, uid, sid)
        queues.leave_queue(conn, uid, sid)
    return sid


@pytest.mark.asyncio
async def test_history_api_returns_own_finished_entries_in_pages(client, conn):  # noqa: F811
    sid = finish(conn, 1, times=21)
    queues.join_queue(conn, 2, sid)
    queues.finish_own_entry(conn, 2, sid, passed=True)
    first = await (await client.get('/api/miniapp/history', headers=headers(1))).json()
    second = await (await client.get('/api/miniapp/history?page=2', headers=headers(1))).json()
    assert (len(first['items']), first['more']) == (20, True)
    assert (len(second['items']), second['more']) == (1, False)
    assert {item['status'] for item in first['items'] + second['items']} == {'Вихід із черги'}
    assert len({item['id'] for item in first['items'] + second['items']}) == 21
    for page in ('0', 'x', '-1'):
        assert (await client.get('/api/miniapp/history?page=' + page, headers=headers(1))).status == 400


@pytest.mark.asyncio
async def test_history_in_bot_ignores_other_students(app, conn):  # noqa: F811
    await click(app, 'findhistory:1', 1)
    assert 'Завершених записів ще немає' in last(app).text
    finish(conn, 1)
    await click(app, 'findhistory:1', 1)
    assert 'Вихід із черги' in last(app).text


@pytest.mark.asyncio
@pytest.mark.parametrize('command,expected', [('/queue', 'черги'), ('/grades', 'Електронний журнал'), ('/menu', 'Головне меню')])
async def test_short_commands_open_sections(app, conn, command, expected):  # noqa: F811
    await send(app, command, 1)
    assert expected in last(app).text


@pytest.mark.asyncio
async def test_app_command_opens_mini_app_or_explains(app, conn, monkeypatch):  # noqa: F811
    monkeypatch.setattr(config, 'MINI_APP_URL', '')
    await send(app, '/app', 1)
    assert 'недоступний' in last(app).text
    monkeypatch.setattr(config, 'MINI_APP_URL', 'https://example.org/app/')
    await send(app, '/app', 1)
    assert last(app).reply_markup.inline_keyboard[0][0].web_app.url == 'https://example.org/app/'


@pytest.mark.asyncio
async def test_home_shows_recent_own_grades_only(client, conn):  # noqa: F811
    subjects = [{'id': 1, 'name': 'Програмування', 'teachers': []}]
    subject = journal.catalog(subjects, conn=conn)[0]
    period = journal.current_period()
    for uid, grade in ((1, 4.5), (2, 2)):
        journal.submit(conn, uid, subjects, {'period': period, 'subject_key': subject['key'], 'kind': 'lab',
                                             'number': subject['labs'][0]['number'], 'grade': grade})
    journal.submit(conn, 1, subjects, {'period': period, 'subject_key': subject['key'], 'kind': 'credit',
                                       'number': 1, 'grade': 1})
    grades = (await (await client.get('/api/miniapp/bootstrap', headers=headers(1))).json())['recent_grades']
    assert {(row['work'], row['grade']) for row in grades} == {(subject['labs'][0]['title'], '4,5'), ('Залік', 'Зараховано')}
