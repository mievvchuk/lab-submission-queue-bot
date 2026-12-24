"""Прогрес за лабораторними та склад групи."""
from datetime import datetime
from unittest.mock import AsyncMock

import pytest

from queue_bot.services import group, lab_progress, lab_reminders, preferences, queues, schedule
from queue_bot.services.errors import PermissionDenied
from queue_bot.services.lesson_scheduler import subject_name
from tests.test_mini_app import client, headers  # noqa: F401
from tests.test_navigation_bans import app, click, inline, last, send  # noqa: F401


@pytest.fixture
def subjects():
    from tests.sample_catalog import SUBJECTS
    return SUBJECTS


def row(data, name):
    return next(item for item in data['subjects'] if item['name'] == name)


def save_grade(conn, uid, subject, number, part=1, period=None):
    """Запис колишнього журналу: нових уже не створюємо, але старі зберігаємо."""
    conn.execute("""INSERT INTO journal_cells(id, user_id, period, subject_key, subject_name, kind, number, part, grade)
        VALUES (?, (SELECT id FROM users WHERE telegram_id = ?), ?, ?, ?, 'lab', ?, ?, 4.5)""",
                 (f'{uid}-{number}-{part}-{period}', uid, period or lab_progress.current_period(),
                  subject_name(subject['name']), subject['name'], number, part))


def test_progress_counts_queue_marks(conn, make_user, subjects):
    make_user(1, 'Петренко Іван')
    make_user(2, 'Коваль Андрій')
    before = lab_progress.view(conn, 1, subjects)
    assert before['done'] == 0 and before['total'] == sum(item['total'] for item in before['subjects'])
    subject = subjects[0]
    sid = queues.create_session(conn, 100, subject['id'], subject['teachers'][0]['id'])
    queues.join_queue(conn, 1, sid, lab_numbers=[2])
    entry = queues.get_entries(conn, sid)[0]
    queues.record_own_passed_lab_numbers(conn, 1, sid, [2], entry_id=entry['id'],
                                         expected_revision=entry['entry_revision'])
    works = row(lab_progress.view(conn, 1, subjects), subject['name'])['works']
    assert [work['number'] for work in works if work['status'] == 'done'] == [2]
    assert lab_progress.view(conn, 2, subjects)['done'] == 0


def test_admin_mark_counts_all_selected_labs(conn, make_user, subjects):
    make_user(1, 'Петренко Іван')
    subject = subjects[0]
    sid = queues.create_session(conn, 100, subject['id'], subject['teachers'][0]['id'])
    queues.join_queue(conn, 1, sid, lab_numbers=[1, 3])
    queues.mark_done(conn, 100, queues.get_entries(conn, sid)[0]['id'])
    works = row(lab_progress.view(conn, 1, subjects), subject['name'])['works']
    assert [work['number'] for work in works if work['status'] == 'done'] == [1, 3]


def test_saved_grades_still_count_only_when_the_work_is_complete(conn, make_user, subjects, monkeypatch):
    from queue_bot.services.catalog_settings import settings
    make_user(1, 'Петренко Іван')
    subject = subjects[0]
    monkeypatch.setitem(settings, 'structure', {subject['name']: {'parts': [1, 3], 'first': 1, 'optional': True}})
    save_grade(conn, 1, subject, 1)
    save_grade(conn, 1, subject, 2)
    save_grade(conn, 1, subject, 3, period='2020-2021:1')
    done = lambda: [work['number'] for work in row(lab_progress.view(conn, 1, subjects), subject['name'])['works']
                    if work['status'] == 'done']
    assert done() == [1]
    save_grade(conn, 1, subject, 2, part=2)
    assert done() == [1, 2]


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
    assert 'Журнал оцінок прибрано' in last(app).text
    buttons = [button.text for row in last(app).reply_markup.keyboard for button in row]
    assert '🧪 Мої лабораторні' in buttons and not any('оцінки' in button for button in buttons)


@pytest.mark.asyncio
async def test_journal_api_is_removed_and_grades_are_not_returned(client, conn, subjects):  # noqa: F811
    assert (await client.get('/api/miniapp/journal', headers=headers(1))).status == 404
    assert (await client.get('/app/journal.js')).status == 404
    bootstrap = await (await client.get('/api/miniapp/bootstrap', headers=headers(1))).json()
    assert 'recent_grades' not in bootstrap and 'share_journal' not in bootstrap['me']['settings']
    assert all(set(work) == {'number', 'title', 'status', 'status_label'}
               for subject in bootstrap['labs']['subjects'] for work in subject['works'])
