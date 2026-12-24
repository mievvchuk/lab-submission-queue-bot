
import pytest

from queue_bot.services import queues, users
from queue_bot.services.errors import BotError
from tests.sample_catalog import sample_catalog
from tests.test_mini_app import client, headers
from tests.test_navigation_bans import app, send
def test_missing_subgroup_and_creation_cannot_bypass_rule(conn, make_user):
    make_user(1, 'Петренко Іван')
    with pytest.raises(BotError, match='іншої підгрупи'):
        queues.create_queue(conn, 1, 5, 2)
    assert queues.list_sessions(conn, ('open',)) == []
    conn.execute('UPDATE users SET subgroup = NULL WHERE telegram_id = 1')
    with pytest.raises(BotError, match='оберіть свою підгрупу'):
        queues.create_queue(conn, 1, 5, 3)
    assert queues.create_queue(conn, 1, 1, 1)


@pytest.mark.asyncio
async def test_telegram_all_queues_show_own_subgroup_and_shared(conn, app):
    first = queues.create_session(conn, 100, 5, 3)
    second = queues.create_session(conn, 100, 5, 2)
    common = queues.create_session(conn, 100, 1, 1)
    await send(app, '📋 Електронна черга', uid=1)
    buttons = app[1].call_args.args[0].reply_markup.inline_keyboard
    links = {b.callback_data for row in buttons for b in row}
    assert {f'findq:{first}', f'findq:{common}'} <= links
    assert f'findq:{second}' not in links
    users.set_subgroup(conn, 1, 2)
    await send(app, '📋 Електронна черга', uid=1)
    buttons = app[1].call_args.args[0].reply_markup.inline_keyboard
    links = {b.callback_data for row in buttons for b in row}
    assert {f'findq:{second}', f'findq:{common}'} <= links
    assert f'findq:{first}' not in links
