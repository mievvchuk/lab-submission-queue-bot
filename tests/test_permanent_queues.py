import pytest

from tests.test_mini_app import client, headers
from tests.test_navigation_bans import app, click, data, inline, last, send
@pytest.mark.asyncio
async def test_help_and_bug_report_are_inline_and_cancel_clears_state(conn, app):
    from aiogram.fsm.storage.base import StorageKey
    key = StorageKey(bot_id=5, chat_id=100, user_id=100)
    await send(app, '🛡 Адмінка')
    await send(app, '❓ Допомога')
    assert 'Допомога' in last(app).text and inline(app)['📋 Запис у чергу'] == 'help:join'
    await send(app, '🐞 Повідомити про баг')
    assert await app[0].storage.get_state(key) == 'NameForm:reporting_bug'
    await send(app, '✖️ Скасувати')
    assert await app[0].storage.get_state(key) is None
    assert 'Профіль' in last(app).text


@pytest.mark.asyncio
async def test_profile_holds_subgroup_help_and_bug_report(app):
    await send(app, '👤 Мій профіль', uid=1)
    assert 'Підгрупа: 1' in last(app).text
    assert {'🏷 Змінити підгрупу', '❓ Допомога', '🐞 Повідомити про баг'} <= set(inline(app))
    await click(app, 'help:index', uid=1)
    await click(app, 'help:swap', uid=1)
    assert 'Обмін місцями' in last(app).text and inline(app) == {'⬅️ Назад': 'help:index'}
    await click(app, 'profile:bug', uid=1)
    assert (await data(app, 1)) == {}
    await click(app, 'profile:open', uid=1)
    assert 'Профіль' in last(app).text
    await send(app, '🏠 Меню', uid=1)
    buttons = [b.text for row in last(app).reply_markup.keyboard for b in row]
    assert buttons == ['📋 Електронна черга', '📓 Мої оцінки', '🧪 Мої лабораторні', '👥 Моя група', '📅 Розклад', '👤 Мій профіль', '❓ Допомога']
