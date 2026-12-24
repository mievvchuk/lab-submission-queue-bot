"""Показ оцінок групі і необов'язкові сповіщення."""
from unittest.mock import AsyncMock

import pytest

from queue_bot.services import journal, preferences, queues, updates, users
from queue_bot.services.errors import BotError, PermissionDenied
from tests.test_journal_results import SUBJECTS, subject_key, submit
from tests.test_mini_app import client, headers  # noqa: F401
from tests.test_navigation_bans import app  # noqa: F401
from tests.test_services import filled, session  # noqa: F401


def group_view(conn):
    return journal.view(conn, 100, SUBJECTS, group=True, period='2026-2027:1')


def edit_as_admin(conn, target, **changes):
    return journal.submit(conn, 100, SUBJECTS, {
        'period': '2026-2027:1', 'subject_key': subject_key(conn), 'kind': 'lab',
        'number': 1, 'user_id': target, **changes}, admin_mode=True)


def test_group_journal_hides_students_who_turned_sharing_off(conn, make_user):
    make_user(1, 'Петренко Іван')
    make_user(2, 'Коваль Андрій')
    make_user(100, 'Адмін Власник')
    record = submit(conn, grade=4, uid=1, note='особисте')
    submit(conn, grade=3, uid=2)
    target = users.get_user(conn, 1)['id']

    assert group_view(conn)['hidden_students'] == 0, 'за замовчуванням видно всіх'
    for uid in (1, 2):
        preferences.update(conn, uid, {'share_journal': False})
    closed = group_view(conn)
    assert closed['records'] == [] and closed['hidden_students'] == 2
    assert [row['name'] for row in closed['students']] == ['Адмін Власник']
    assert set(closed['averages']) == {str(closed['viewer_id'])}
    with pytest.raises(PermissionDenied):
        edit_as_admin(conn, target, grade=2, record_id=record, revision=0)
    with pytest.raises(PermissionDenied):
        journal.delete_grade(conn, 100, {'user_id': target, 'record_id': record, 'revision': 0}, admin_mode=True)

    preferences.update(conn, 1, {'share_journal': True})
    shared = group_view(conn)
    assert [row['grade'] for row in shared['records']] == [4]
    assert 'особисте' not in str(shared)
    edit_as_admin(conn, target, grade=5, note='', record_id=record, revision=0)
    own = journal.view(conn, 1, SUBJECTS, period='2026-2027:1')['records'][0]
    assert (own['grade'], own['note']) == (5, 'особисте')


def test_opt_out_survives_removal_and_new_registration(conn, make_user):
    make_user(1, 'Петренко Іван')
    preferences.update(conn, 1, {'share_journal': False})
    users.admin_delete_user(conn, 100, users.get_user(conn, 1)['id'])
    make_user(1, 'Петренко Іван')
    assert preferences.read(conn, 1)['share_journal'] is False


@pytest.mark.parametrize('changes', [{}, {'is_blocked': False}, {'notify_swaps': 1}, None])
def test_unknown_or_malformed_preferences_are_rejected(conn, make_user, changes):
    make_user(1, 'Петренко Іван')
    with pytest.raises(BotError):
        preferences.update(conn, 1, changes)


def test_muted_schedule_does_not_mute_important_broadcasts(conn, make_user):
    make_user(1, 'Петренко Іван')
    make_user(2, 'Коваль Андрій')
    preferences.update(conn, 1, {'notify_schedule': False})
    assert updates.get_schedule_subscriber_ids(conn) == [2]
    assert sorted(updates.get_active_user_ids(conn)) == [1, 2]


@pytest.mark.asyncio
async def test_muted_student_gets_no_swap_hints(conn, filled):  # noqa: F811
    from queue_bot.handlers import common
    common._swap_wish_cooldowns.clear()
    preferences.update(conn, 1, {'notify_swaps': False})
    queues.apply_swap_wish(conn, 2, filled, 'higher')
    bot = AsyncMock()
    await common.notify_swap_wishes(bot, conn, [], filled, 2, 'higher')
    bot.send_message.assert_not_awaited()


@pytest.mark.asyncio
async def test_settings_are_shared_between_bot_and_mini_app(app, conn, make_user):  # noqa: F811
    from tests.test_navigation_bans import click, inline
    await click(app, 'profile:settings', 1)
    share = next(data for text, data in inline(app).items() if 'оцінки' in text)
    await click(app, share, 1)
    await click(app, share, 1)
    assert preferences.read(conn, 1)['share_journal'] is False
    assert any(text.startswith('⬜️') and 'оцінки' in text for text in inline(app))


@pytest.mark.asyncio
async def test_settings_api_changes_only_the_caller(client, conn):  # noqa: F811
    response = await client.post('/api/miniapp/settings', json={'notify_schedule': False}, headers=headers(1))
    assert response.status == 200 and (await response.json())['settings']['notify_schedule'] is False
    bootstrap = await (await client.get('/api/miniapp/bootstrap', headers=headers(1))).json()
    assert bootstrap['me']['settings']['notify_schedule'] is False
    assert preferences.read(conn, 2)['notify_schedule'] is True
    assert (await client.post('/api/miniapp/settings', json={'telegram_id': 2, 'notify_schedule': False},
                              headers=headers(1))).status == 400
