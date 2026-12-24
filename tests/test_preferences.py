"""Необов'язкові сповіщення."""
from unittest.mock import AsyncMock

import pytest

from queue_bot.services import preferences, queues, updates, users
from queue_bot.services.errors import BotError
from tests.test_mini_app import client, headers  # noqa: F401
from tests.test_navigation_bans import app  # noqa: F401
from tests.test_services import filled, session  # noqa: F401


@pytest.mark.parametrize('changes', [{}, {'is_blocked': False}, {'notify_swaps': 1}, {'share_journal': True}, None])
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
    hints = next(data for text, data in inline(app).items() if 'обмін' in text)
    await click(app, hints, 1)
    await click(app, hints, 1)
    assert preferences.read(conn, 1)['notify_swaps'] is False
    assert any(text.startswith('⬜️') and 'обмін' in text for text in inline(app))


@pytest.mark.asyncio
async def test_settings_api_changes_only_the_caller(client, conn):  # noqa: F811
    response = await client.post('/api/miniapp/settings', json={'notify_schedule': False}, headers=headers(1))
    assert response.status == 200 and (await response.json())['settings']['notify_schedule'] is False
    bootstrap = await (await client.get('/api/miniapp/bootstrap', headers=headers(1))).json()
    assert bootstrap['me']['settings']['notify_schedule'] is False
    assert preferences.read(conn, 2)['notify_schedule'] is True
    assert (await client.post('/api/miniapp/settings', json={'telegram_id': 2, 'notify_schedule': False},
                              headers=headers(1))).status == 400
