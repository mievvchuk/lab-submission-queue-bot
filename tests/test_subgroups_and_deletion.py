from unittest.mock import AsyncMock

import pytest

from tests.conftest import fail_admin_log
from queue_bot.storage import database as db
from queue_bot.services import restrictions, users
from queue_bot.services.errors import BotError
from queue_bot.services.subgroups import prompt_missing_subgroups
from tests.test_mini_app import client
from tests.test_navigation_bans import app, send
def test_subgroup_persists_and_validates(conn, db_url, make_user):
    make_user(1, "Петренко Іван")
    conn.execute("UPDATE users SET subgroup = NULL WHERE telegram_id = 1")
    assert users.get_user(conn, 1)["subgroup"] is None
    for invalid in [0, 3, "1", True, None]:
        with pytest.raises(BotError):
            users.set_subgroup(conn, 1, invalid)
    users.set_subgroup(conn, 1, 2)
    reopened = db.connect(db_url)
    assert users.get_user(reopened, 1)["subgroup"] == 2
    reopened.close()
    users.set_subgroup(conn, 1, 1)
    assert users.get_user(conn, 1)["subgroup"] == 1
    with pytest.raises(BotError):
        users.set_subgroup(conn, 999, 1)
    restrictions.set_restriction(conn, 100, users.get_user(conn, 1)["id"])
    with pytest.raises(BotError):
        users.set_subgroup(conn, 1, 2)


@pytest.mark.asyncio
async def test_startup_prompts_only_missing_subgroups_once(conn, make_user):
    for tid, name in [(1, "Петренко Іван"), (2, "Коваль Андрій"), (3, "Бойко Олег")]:
        make_user(tid, name)
    users.set_subgroup(conn, 2, 1)
    restrictions.set_restriction(conn, 100, users.get_user(conn, 3)["id"])
    users.get_or_create_user_by_name(conn, "Мельник Олена")
    conn.execute("UPDATE users SET subgroup = NULL WHERE telegram_id = 1")
    bot = AsyncMock()
    await prompt_missing_subgroups(bot, conn)
    await prompt_missing_subgroups(bot, conn)
    bot.send_message.assert_awaited_once()
    assert bot.send_message.call_args.args[0] == 1


@pytest.mark.asyncio
async def test_failed_prompt_delivery_can_retry(conn, make_user):
    from aiogram.exceptions import TelegramNetworkError
    from aiogram.methods import SendMessage

    make_user(1, "Петренко Іван")
    bot = AsyncMock()
    conn.execute("UPDATE users SET subgroup = NULL WHERE telegram_id = 1")
    bot.send_message.side_effect = TelegramNetworkError(
        method=SendMessage(chat_id=1, text="test"), message="offline")
    await prompt_missing_subgroups(bot, conn)
    assert users.get_user(conn, 1)["subgroup_prompted"] == 0
    bot.send_message.side_effect = None
    await prompt_missing_subgroups(bot, conn)
    assert users.get_user(conn, 1)["subgroup_prompted"] == 1


@pytest.mark.asyncio
@pytest.mark.parametrize('new_user', [False, True])
async def test_subgroup_buttons_complete_onboarding_and_allow_correction(conn, app, new_user):
    from datetime import datetime
    from aiogram.types import CallbackQuery, Chat, Message, Update, User

    uid = 999 if new_user else 1
    if new_user:
        await send(app, '/start', uid=uid)
        await send(app, 'Коваль Андрій', uid=uid)
    else:
        conn.execute('UPDATE users SET subgroup = NULL WHERE telegram_id = ?', (uid,))
        await send(app, 'Черги', uid=uid)
    assert users.get_user(conn, uid)['subgroup'] is None
    prompt = app[1].call_args.args[0].text if new_user else app[1].send_message.call_args.args[1]
    assert 'підгрупу' in prompt
    user = User(id=uid, is_bot=False, first_name='Іван')
    message = Message(message_id=1, date=datetime.now(), chat=Chat(id=uid, type='private'), from_user=user)
    for number in (2, 1):
        callback = CallbackQuery(id=str(number), from_user=user, chat_instance='test',
                                 message=message, data=f'subgroup:{number}')
        await app[0].feed_update(app[1], Update(update_id=number, callback_query=callback))
        assert users.get_user(conn, uid)['subgroup'] == number
        assert 'Головне меню' in app[1].send_message.call_args.args[1]
        await send(app, '/subgroup', uid=uid)
        assert f'Ваша підгрупа: {number}' in app[1].call_args.args[0].text
