from datetime import datetime
from unittest.mock import AsyncMock

import pytest
from aiogram import Dispatcher
from aiogram.fsm.storage.base import StorageKey
from aiogram.types import Chat, Message, Update, User

from queue_bot.handlers import admin, bans, navigation, start, student
from queue_bot.handlers.common import Guard
from queue_bot.services import queues, users


@pytest.fixture
def app(conn, make_user):
    make_user(100, 'Адмін Власник')
    make_user(1, 'Петренко Іван')
    subjects = [{'id': 1, 'name': 'Предмет', 'teachers': [{'id': 1, 'name': 'Викладач'}]}]
    for r in (navigation.router, bans.router, start.router, admin.router, student.router, start.fallback_router):
        r._parent_router = None
    dp = Dispatcher(conn=conn, subjects=subjects)
    dp.message.outer_middleware(Guard())
    dp.message.outer_middleware(navigation.LegacyButtons())
    dp.callback_query.outer_middleware(Guard())
    dp.include_routers(navigation.router, bans.router, start.router, admin.router, student.router, start.fallback_router)
    bot = AsyncMock()
    bot.id = 5
    return dp, bot


async def send(app, text, uid=100):
    dp, bot = app
    msg = Message(message_id=1, date=datetime.now(), chat=Chat(id=uid, type='private'),
                  from_user=User(id=uid, is_bot=False, first_name='Тест'), text=text)
    await dp.feed_update(bot, Update(update_id=1, message=msg))


async def data(app, uid=100):
    return await app[0].storage.get_data(StorageKey(bot_id=5, chat_id=uid, user_id=uid))


async def click(app, callback_data, uid=100):
    from aiogram.types import CallbackQuery
    dp, bot = app
    msg = Message(message_id=7, date=datetime.now(), chat=Chat(id=uid, type='private'),
                  from_user=User(id=5, is_bot=True, first_name='Бот'), text='Картка')
    callback = CallbackQuery(id='c', from_user=User(id=uid, is_bot=False, first_name='Тест'),
                             chat_instance='private', message=msg, data=callback_data)
    await dp.feed_update(bot, Update(update_id=2, callback_query=callback))


def last(app):
    """Останнє надіслане або відредаговане повідомлення."""
    return next(call.args[0] for call in reversed(app[1].call_args_list)
                if call.args and isinstance(getattr(call.args[0], 'text', None), str))


def inline(app):
    return {b.text: b.callback_data for row in last(app).reply_markup.inline_keyboard for b in row}


@pytest.mark.asyncio
async def test_full_user_list_has_ukrainian_order_without_pages_and_survives_card_return(conn, app):
    names = ['Антоненко Іван', 'Бондар Іван', 'Василенко Іван', 'Гнатюк Іван', 'Денисюк Іван',
             'Емець Андрій', 'Єдиний Максим', 'Жук Іван', 'Зінченко Іван',
             'Іваненко Іван', 'Їжакевич Іван', 'Йовенко Іван']
    for name in reversed(names):
        users.admin_create_placeholder(conn, 100, name)
    await send(app, '👥 Усі користувачі')
    method = app[1].call_args[0][0]
    text = method.text
    assert all(name in text for name in names)
    assert text.index('Емець Андрій') < text.index('Єдиний Максим') < text.index('Жук Іван')
    assert 'Сторінка' not in text
    buttons = [b.text for row in method.reply_markup.keyboard for b in row]
    assert len([b for b in buttons if b.startswith('👤 #')]) == len(names) + 2
    assert '⬅️' not in buttons and '➡️' not in buttons
    selected = next(b for b in buttons if 'Єдиний Максим' in b)
    await send(app, selected)
    await send(app, '⬅️ Назад')
    assert all(name in app[1].call_args[0][0].text for name in names)
    await send(app, '🔍 Знайти користувача')
    await send(app, 'Іван')
    found = [b.text for row in app[1].call_args[0][0].reply_markup.keyboard for b in row if b.text.startswith('👤 #')]
    assert len(found) == len(users.search_users(conn, 'Іван')) > 8


@pytest.mark.asyncio
@pytest.mark.parametrize('back', ['⬅️ Назад', '⬅️ Назад'])
async def test_admin_list_returns_to_management_then_settings_without_queue_context(conn, app, back):
    for text in ('🛡 Адмінка', '⚙️ Налаштування', '👥 Адміністратори', '👥 Список адміністраторів'):
        await send(app, text)
    storage_key = StorageKey(bot_id=5,chat_id=100,user_id=100)
    assert await app[0].storage.get_state(storage_key) == admin.AdminManageState.viewing_admins.state
    await send(app, back)
    assert await app[0].storage.get_state(storage_key) == admin.AdminManageState.in_admins_menu.state
    await send(app, '⬅️ Назад')
    assert await app[0].storage.get_state(storage_key) == admin.AdminPanelState.in_settings_menu.state
    assert not any('Потрібно знову обрати чергу' in str(c) for c in app[1].call_args_list)


@pytest.mark.asyncio
async def test_admin_add_remove_and_cancel_preserve_the_management_return_path(conn, app, make_user):
    from queue_bot.services import admins
    make_user(2, 'Адмін Другий')
    for text in ('👥 Адміністратори', '➕ Додати адміністратора', '⬅️ Назад'):
        await send(app, text)
    storage_key = StorageKey(bot_id=5,chat_id=100,user_id=100)
    assert await app[0].storage.get_state(storage_key) == admin.AdminManageState.in_admins_menu.state
    await send(app, '➕ Додати адміністратора')
    await send(app, '2')
    assert admins.is_admin(conn, 2)
    assert await app[0].storage.get_state(storage_key) == admin.AdminManageState.viewing_admins.state
    await send(app, '⬅️ Назад')
    await send(app, '❌ Видалити адміністратора')
    await send(app, '⬅️ Назад')
    assert await app[0].storage.get_state(storage_key) == admin.AdminManageState.in_admins_menu.state
    await send(app, '❌ Видалити адміністратора')
    await send(app, '❌ Видалити: Адмін Другий (2)')
    assert not admins.is_admin(conn, 2)
    assert await app[0].storage.get_state(storage_key) == admin.AdminManageState.viewing_admins.state
    await send(app, '⬅️ Назад')
    await send(app, '⬅️ Назад')
    assert await app[0].storage.get_state(storage_key) == admin.AdminPanelState.in_settings_menu.state


@pytest.mark.asyncio
async def test_old_back_button_recovers_safely_after_admin_menu_state_was_lost(conn, app):
    await send(app, '⬅️ Назад')
    assert await app[0].storage.get_state(StorageKey(bot_id=5,chat_id=100,user_id=100)) == admin.AdminPanelState.in_main_menu.state
    assert 'Потрібно знову обрати чергу' not in str(app[1].call_args_list)


@pytest.mark.asyncio
@pytest.mark.parametrize('button', [
    '📊 Звіти та статистика', '📥 Завантажити звіт (PDF)',
    '📥 Експорт зведеної таблиці (CSV)', '📊 Звіти за предметами',
])
async def test_old_report_button_cannot_reopen_removed_section(conn, app, button):
    await send(app, button)
    buttons = [b.text for row in last(app).reply_markup.keyboard for b in row]
    assert button not in buttons
    assert '📋 Черги' in buttons
    assert 'меню' in last(app).text


@pytest.mark.asyncio
@pytest.mark.parametrize('uid,owner', [(100, True), (2, False)])
async def test_admin_panel_contains_all_actions_and_returns_to_student_mode(conn, app, make_user, uid, owner):
    from queue_bot.services import admins
    if not owner:
        make_user(uid, 'Адмін Другий')
        admins.add_admin(conn, 100, uid)

    def buttons():
        return [b.text for row in app[1].call_args[0][0].reply_markup.keyboard for b in row]

    await send(app, '🏠 Меню', uid=uid)
    assert '🛡 Адмінка' in buttons()
    await send(app, '🛡 Адмінка', uid=uid)
    assert (await data(app, uid))['ui_mode'] == 'admin'
    assert {'📋 Керування чергами', '📅 Розклад і заміни', '🗳 Опитування',
            '👥 Користувачі', '📓 Журнал', '🏠 Меню'} <= set(buttons())
    assert ('⚙️ Налаштування' in buttons()) is owner
    assert 'Ще для адміна' not in buttons()
    assert '👤 Режим студента' not in buttons()

    await send(app, '📋 Керування чергами', uid=uid)
    await send(app, '🛡 Адмінка', uid=uid)
    assert (await data(app, uid))['ui_mode'] == 'admin'
    assert '🗳 Опитування' in buttons()
    await send(app, '🏠 Меню', uid=uid)
    assert await data(app, uid) == {'ui_mode': 'student'}
    assert '📋 Черги' in buttons() and '🛡 Адмінка' in buttons()
    assert '🗳 Опитування' not in buttons()


@pytest.mark.asyncio
async def test_student_cannot_open_admin_panel_by_typing_button_text(conn, app):
    await send(app, '🏠 Меню', uid=1)
    buttons = [b.text for row in app[1].call_args[0][0].reply_markup.keyboard for b in row]
    assert '🛡 Адмінка' not in buttons
    before = len(app[1].call_args_list)
    for label in ('🛡 Адмінка', 'Ще для адміна'):
        await send(app, label, uid=1)
    assert (await data(app, uid=1)).get('ui_mode') == 'student'
    assert not any('🗳 Опитування' in str(call) or '⚙️ Налаштування' in str(call)
                   for call in app[1].call_args_list[before:])


@pytest.mark.asyncio
async def test_queue_mode_roundtrip_discards_draft_preserves_queue(conn, app):
    sid = queues.create_session(conn, 100, 1, 1)
    queues.join_queue(conn, 1, sid)
    key = StorageKey(bot_id=5, chat_id=100, user_id=100)
    await app[0].storage.set_state(key, admin.AdminOrderState.entering_name)
    await app[0].storage.set_data(key, {'session_id': sid, 'pending_name': 'Чернетка'})
    await click(app, f'aq:{sid}:student')
    assert (await data(app)) == {'session_id': sid, 'ui_mode': 'student'}
    assert '[ID:' not in last(app).text
    await click(app, f'queue:{sid}:admin')
    assert (await data(app)) == {'session_id': sid, 'ui_mode': 'admin'}
    assert '[ID: 1]' in last(app).text
    assert (await app[0].storage.get_state(key)).startswith('Admin')
    await click(app, f'aq:{sid}:student')
    assert '[ID:' not in last(app).text
    await click(app, f'queue:{sid}:admin')
    assert '[ID: 1]' in last(app).text
    await send(app, '⬅️ Назад')
    assert (await app[0].storage.get_state(key)).startswith('Admin')


@pytest.mark.asyncio
async def test_non_admin_cannot_enter_admin_mode(conn, app):
    sid = queues.create_session(conn, 100, 1, 1)
    await click(app, f'queue:{sid}:admin', uid=1)
    assert (await data(app, 1)).get('ui_mode') != 'admin'
    assert '[ID:' not in str(app[1].call_args_list)


@pytest.mark.asyncio
async def test_archived_queue_switch_recovers_to_menu(conn, app):
    sid = queues.create_session(conn, 100, 1, 1)
    queues.finish_session(conn, 100, sid)
    await click(app, f'queue:{sid}:admin')
    assert 'session_id' not in await data(app)
    assert 'Адмінка' in last(app).text


@pytest.mark.asyncio
async def test_ban_wizard_validates_confirms_and_removes_student(conn, app):
    user = users.get_user(conn, 1)
    sid = queues.create_session(conn, 100, 1, 1)
    queues.join_queue(conn, 1, sid)
    key = StorageKey(bot_id=5, chat_id=100, user_id=100)
    await app[0].storage.set_state(key, admin.AdminUserState.viewing_card)
    await app[0].storage.set_data(key, {'current_user_id': user['id']})
    await send(app, '⏳ Бан на N днів')
    await send(app, '0')
    assert not users.get_user(conn, 1)['is_blocked']
    await send(app, '3')
    assert not users.get_user(conn, 1)['is_blocked']
    await send(app, '✅ Підтвердити бан')
    assert users.get_user(conn, 1)['banned_until']
    assert queues.get_user_position(conn, 1, sid) is None
    assert (await app[0].storage.get_state(key)) == admin.AdminUserState.viewing_card.state


@pytest.mark.asyncio
async def test_cancel_ban_and_forbidden_ban(conn, app):
    key = StorageKey(bot_id=5, chat_id=100, user_id=100)
    await app[0].storage.set_data(key, {'current_user_id': users.get_user(conn, 1)['id']})
    await send(app, '⏳ Бан на N днів')
    await send(app, '✖️ Скасувати')
    assert not users.get_user(conn, 1)['is_blocked']
    await send(app, '⏳ Бан на N днів', uid=1)
    assert (await data(app, 1)).get('ban_user_id') is None


@pytest.mark.asyncio
@pytest.mark.parametrize('exit_label', ['🏠 Меню', '⬅️ Назад'])
async def test_exit_admin_panel_clears_admin_context(conn, app, exit_label):
    await send(app, '🛡 Адмінка')
    await send(app, exit_label)
    assert await data(app) == {'ui_mode': 'student'}
    key = StorageKey(bot_id=5, chat_id=100, user_id=100)
    assert await app[0].storage.get_state(key) is None


@pytest.mark.asyncio
async def test_user_card_opens_and_ban_button_is_visible(conn, app):
    user = users.get_user(conn, 1)
    await send(app, f'👤 #{user["id"]} Петренко Іван')
    method = app[1].call_args[0][0]
    assert '⏳ Бан на N днів' in [b.text for row in method.reply_markup.keyboard for b in row]


@pytest.mark.asyncio
async def test_admin_selected_queue_stays_admin_on_refresh(conn, app):
    sid = queues.create_session(conn, 100, 1, 1)
    await send(app, '📋 Керування чергами')
    assert f'aq:{sid}:open' in inline(app).values()
    await click(app, f'aq:{sid}:open')
    key = StorageKey(bot_id=5, chat_id=100, user_id=100)
    assert (await app[0].storage.get_state(key) or '').startswith('Admin')
    await click(app, f'aq:{sid}:refresh')
    assert 'Керування чергою' in last(app).text


@pytest.mark.asyncio
async def test_cancel_switch_during_queue_ban_preserves_selected_queue(conn, app):
    sid = queues.create_session(conn, 100, 1, 1)
    queues.join_queue(conn, 1, sid)
    entry = queues.get_entries(conn, sid)[0]
    key = StorageKey(bot_id=5, chat_id=100, user_id=100)
    await app[0].storage.set_state(key, admin.AdminOrderState.managing_entry)
    await app[0].storage.set_data(key, {'session_id': sid, 'entry_id': entry['id']})
    await send(app, '⏳ Бан на N днів')
    await click(app, f'aq:{sid}:student')
    assert (await data(app)) == {'session_id': sid, 'ui_mode': 'student'}
    assert not users.get_user(conn, 1)['is_blocked']


@pytest.mark.asyncio
async def test_stale_unblock_card_never_installs_permanent_ban(conn, app, monkeypatch):
    from datetime import timedelta, timezone
    from queue_bot.services import restrictions
    now = datetime.now(timezone.utc)
    user = users.get_user(conn, 1)
    restrictions.set_restriction(conn, 100, user['id'], days=1, now=now)
    key = StorageKey(bot_id=5, chat_id=100, user_id=100)
    await app[0].storage.set_state(key, admin.AdminUserState.viewing_card)
    await app[0].storage.set_data(key, {'current_user_id': user['id']})
    monkeypatch.setattr(restrictions, 'utc_now', lambda: now + timedelta(days=2))
    await send(app, '🟢 Розблокувати')
    assert not users.get_user(conn, 1)['is_blocked']


@pytest.mark.asyncio
async def test_admin_opens_one_queue_list_and_manages_the_selected_queue(conn, app):
    sid = queues.create_session(conn, 100, 1, 1)
    queues.join_queue(conn, 1, sid)
    await send(app, '📋 Керування чергами')
    assert '➕ Створити чергу' in inline(app)
    await click(app, f'aq:{sid}:open')
    assert {'➕ Додати студентів', '👥 Студенти й порядок', '🗑 Видалити чергу', '⬅️ Назад'} <= set(inline(app))
    await click(app, f'aq:{sid}:students')
    assert 'Студенти в черзі' in last(app).text
    entry = queues.get_entries(conn, sid)[0]
    assert inline(app)['1. Петренко Іван'] == f'ae:{entry["id"]}:open'
    await click(app, inline(app)['⬅️ Назад'])
    assert 'Керування чергою' in last(app).text
    await click(app, f'aq:{sid}:list')
    assert 'Керування чергами' in last(app).text


@pytest.mark.asyncio
async def test_admin_can_cancel_or_confirm_deleting_the_selected_queue(conn, app):
    from queue_bot.handlers.common import queue_label
    sid = queues.create_session(conn, 100, 1, 1)
    queues.join_queue(conn, 1, sid)
    await click(app, f'aq:{sid}:delete')
    assert queue_label(app[0]['subjects'], queues.get_session(conn, sid)) in last(app).text
    assert inline(app)['⬅️ Назад'] == f'aq:{sid}:open'
    assert queues.get_session(conn, sid)['status'] == 'open'
    await click(app, f'aq:{sid}:open')
    assert queues.get_session(conn, sid)['status'] == 'open'

    await click(app, f'aq:{sid}:deleteok', uid=1)
    assert queues.get_session(conn, sid)['status'] == 'open'
    await click(app, f'aq:{sid}:deleteok')
    assert queues.get_session(conn, sid) is None
    assert 'Активних черг немає' in last(app).text