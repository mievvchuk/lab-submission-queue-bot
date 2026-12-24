"""Прогрес за лабораторними та склад групи."""
from datetime import datetime
from unittest.mock import AsyncMock

import pytest

from queue_bot.services import group, journal, lab_progress, lab_reminders, preferences, queues, schedule
from queue_bot.services.errors import PermissionDenied
from tests.test_mini_app import client, headers  # noqa: F401
from tests.test_navigation_bans import app, click, inline, last, send  # noqa: F401


@pytest.fixture
def subjects():
    from tests.sample_catalog import SUBJECTS
    return SUBJECTS


def row(data, name):
    return next(item for item in data['subjects'] if item['name'] == name)


def test_progress_combines_journal_and_queue_marks(conn, make_user, subjects):
    make_user(1, 'Петренко Іван')
    make_user(2, 'Коваль Андрій')
    before = lab_progress.view(conn, 1, subjects)
    assert before['done'] == 0 and before['total'] == sum(item['total'] for item in before['subjects'])
    target = next(item for item in before['subjects'] if len(item['works']) >= 3)
    subject = next(item for item in subjects if item['name'] == target['name'])
    works = [work for work in target['works'] if work['number'] < 50]
    layout = next(item for item in journal.catalog(subjects, conn=conn) if item['key'] == target['key'])
    parts = {work['number']: work['parts'] for work in layout['labs']}
    if works[0]['number'] in parts and layout['labs'][0]['title'] != 'Оцінка':
        for part in range(1, parts[works[0]['number']] + 1):
            journal.submit(conn, 1, subjects, {'subject_key': target['key'], 'kind': 'lab',
                                               'number': works[0]['number'], 'part': part, 'grade': 5})
    sid = queues.create_session(conn, 100, subject['id'], subject['teachers'][0]['id'])
    queues.join_queue(conn, 1, sid, lab_numbers=[works[1]['number']])
    entry = queues.get_entries(conn, sid)[0]
    queues.record_own_passed_lab_numbers(conn, 1, sid, [works[1]['number']], entry_id=entry['id'],
                                         expected_revision=entry['entry_revision'])
    states = {work['number']: work['status'] for work in row(lab_progress.view(conn, 1, subjects), target['name'])['works']}
    assert states[works[1]['number']] == 'passed' and states[works[2]['number']] == 'missing'
    assert lab_progress.view(conn, 2, subjects)['done'] == 0


def test_group_overview_has_no_identifiers(conn, make_user):
    make_user(1, 'Петренко Іван')
    make_user(2, 'Коваль Андрій')
    data = group.overview(conn, 1)
    assert [set(member) for member in data['members']] == [{'name', 'subgroup', 'role', 'is_me'}] * len(data['members'])
    assert [member['name'] for member in data['members'] if member['is_me']] == ['Петренко Іван']
    with pytest.raises(PermissionDenied):
        group.overview(conn, 999)


@pytest.mark.asyncio
async def test_bootstrap_returns_progress_group_and_version(client):  # noqa: F811
    data = await (await client.get('/api/miniapp/bootstrap', headers=headers(1))).json()
    assert {'done', 'total', 'subjects'} <= set(data['labs']) and data['version'] and data['group']
    members = await (await client.get('/api/miniapp/group', headers=headers(1))).json()
    assert 'telegram_id' not in str(members)
    assert (await client.get('/api/miniapp/group')).status == 401


@pytest.mark.asyncio
async def test_bot_sections_show_own_labs_and_group(app, conn):  # noqa: F811
    await send(app, '🧪 Мої лабораторні', 1)
    assert 'Мої лабораторні' in last(app).text
    buttons = inline(app) if last(app).reply_markup else {}
    if buttons:
        await click(app, next(iter(buttons.values())), 1)
        assert 'Здано 0 з' in last(app).text
    await click(app, 'labs:deadbeef', 1)
    assert 'Мої лабораторні' in last(app).text
    await send(app, '👥 Моя група', 1)
    assert 'це ви' in last(app).text and last(app).reply_markup is None
    await send(app, '/group', 100)
    assert inline(app) == {'🛡 Керувати чергами': 'aqlist:1'}


@pytest.mark.asyncio
async def test_weekly_reminder_is_opt_in_and_sent_once(conn, make_user, subjects):
    make_user(1, 'Петренко Іван')
    make_user(2, 'Коваль Андрій')
    preferences.update(conn, 1, {'notify_labs': True})
    bot = AsyncMock()
    sunday = datetime(2026, 11, 8, 18, 5, tzinfo=schedule.UK_TZ)
    assert await lab_reminders.send_due(bot, conn, subjects, now=sunday.replace(hour=17)) == 0
    assert await lab_reminders.send_due(bot, conn, subjects, now=sunday) == 1
    assert await lab_reminders.send_due(bot, conn, subjects, now=sunday.replace(hour=20)) == 0
    assert bot.send_message.call_args.args[0] == 1 and 'Ще не здано' in bot.send_message.call_args.args[1]


@pytest.mark.asyncio
async def test_old_menu_label_opens_section_and_replaces_keyboard(app, conn):  # noqa: F811
    await send(app, '📋 Черги', 1)
    texts = [call.args[0].text for call in app[1].call_args_list if getattr(call.args[0], 'text', None)]
    assert any('черги' in text.lower() for text in texts[:-1]) and 'Меню оновлено' in texts[-1]
    assert last(app).reply_markup.keyboard[0][0].text == '📋 Електронна черга'


@pytest.mark.asyncio
@pytest.mark.parametrize('text', ['📓 Мої оцінки', '📖 Електронний журнал', '/grades', '/journal'])
async def test_removed_journal_entry_replaces_the_old_keyboard(app, conn, text):  # noqa: F811
    await send(app, text, 1)
    assert 'збережено в Mini App' in last(app).text
    buttons = [button.text for row in last(app).reply_markup.keyboard for button in row]
    assert '🧪 Мої лабораторні' in buttons and not any('оцінки' in button for button in buttons)


@pytest.mark.asyncio
async def test_bot_ignores_grade_series_and_shows_no_grades(app, conn):  # noqa: F811
    subjects = app[0]['subjects']
    await send(app, f"{subjects[0]['name']} 545", 1)
    assert conn.execute('SELECT COUNT(*) FROM journal_cells').fetchone()[0] == 0
    key = lab_progress.view(conn, 1, subjects)['subjects'][0]['key']
    journal.submit(conn, 1, subjects, {'subject_key': key, 'kind': 'lab', 'number': 1, 'grade': 4.5})
    await send(app, '/labs', 1)
    await click(app, next(iter(inline(app).values())), 1)
    assert '— здано' in last(app).text and '4,5' not in last(app).text
