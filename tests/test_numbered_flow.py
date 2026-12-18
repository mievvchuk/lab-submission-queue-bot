from datetime import datetime
import json
from unittest.mock import AsyncMock

import pytest
from aiogram.fsm.storage.base import StorageKey
from aiogram.types import CallbackQuery, Chat, Message, Update, User

from tests import queue_fixtures
from queue_bot.routing import create_dispatcher, ordered_routers
from queue_bot.services import queues


@pytest.fixture
def app(conn, make_user):
    make_user(1, 'Петренко Іван')
    make_user(2, 'Коваль Андрій')
    sid = queues.create_session(conn, 100, 1, 1)
    for router in ordered_routers():
        router._parent_router = None
    subjects = [{'id': i, 'name': f'Предмет {i}', 'teachers': [{'id': 1, 'name': 'Викладач'}]} for i in range(1, 10)]
    dp = create_dispatcher(conn, subjects)
    bot = AsyncMock()
    bot.id = 5
    return dp, bot, sid


def key():
    return StorageKey(bot_id=5, chat_id=1, user_id=1)


async def context(app):
    return await app[0].storage.get_data(key())


# Дії картки черги тепер інлайн-кнопки; тести натискають їх за звичними назвами.
CARD_ACTIONS = {
    '📝 Стати в кінець': 'join', '🔢 Обрати місце': 'pick', '✅ Здав': 'complete',
    '✅ Завершити консультацію': 'endc', '📍 Моє місце': 'open', '⚙️ Дії': 'open',
    '🧪 Обрати лабораторні': 'editlabs', '⏱ Час здачі': 'edittime',
}


async def press(app, action, uid=1):
    message = Message(message_id=10, date=datetime.now(), chat=Chat(id=uid, type='private'),
                      from_user=User(id=5, is_bot=True, first_name='Бот'), text='Картка черги')
    callback = CallbackQuery(id='card', from_user=User(id=uid, is_bot=False, first_name='Іван'),
                             chat_instance='private', message=message, data=f'queue:{app[2]}:{action}')
    await app[0].feed_update(app[1], Update(update_id=2, callback_query=callback))


def last(app):
    """Останнє надіслане або відредаговане повідомлення."""
    return next(call.args[0] for call in reversed(app[1].call_args_list)
                if call.args and isinstance(getattr(call.args[0], 'text', None), str))


async def send(app, *texts):
    if not await context(app):
        await app[0].storage.set_data(key(), {'session_id': app[2]})
    for text in texts:
        if text in CARD_ACTIONS:
            await press(app, CARD_ACTIONS[text])
            continue
        message = Message(message_id=1, date=datetime.now(), chat=Chat(id=1, type='private'),
                          from_user=User(id=1, is_bot=False, first_name='Іван'), text=text)
        await app[0].feed_update(app[1], Update(update_id=1, message=message))


async def click(app, prefix, action, *, nonce=None):
    nonce = nonce or (await context(app)).get('picker_nonce', 'missing')
    message = Message(message_id=10, date=datetime.now(), chat=Chat(id=1, type='private'),
                      from_user=User(id=5, is_bot=True, first_name='Бот'), text='Перелік')
    callback = CallbackQuery(id='pick', from_user=User(id=1, is_bot=False, first_name='Іван'),
                             chat_instance='private', message=message, data=f'{prefix}:{nonce}:{action}')
    await app[0].feed_update(app[1], Update(update_id=2, callback_query=callback))


@pytest.mark.asyncio
@pytest.mark.parametrize('initial,position', [(['📝 Стати в кінець'], 1), (['🔢 Обрати місце', '3'], 3)])
@pytest.mark.parametrize('queue_type', ['lesson', 'consultation'])
async def test_numbered_signup_asks_time_bounded_by_selected_labs(conn, app, initial, position, queue_type):
    conn.execute('UPDATE queue_sessions SET queue_type = ? WHERE id = ?', (queue_type, app[2]))
    await send(app, *initial, '1, 2')
    assert queues.get_user_position(conn, 1, app[2]) is None
    await send(app, '81', '4')
    assert queues.get_user_position(conn, 1, app[2]) is None
    await send(app, '17')
    row = next(r for r in queues.get_entries(conn, app[2]) if r['telegram_id'] == 1)
    assert json.loads(row['selected_labs']) == [1, 2] and row['position'] == position
    assert row['planned_minutes'] == 17
    text = last(app).text
    assert '№1, №2' in text and '≈17 хв із 80' in text


@pytest.mark.asyncio
async def test_inline_multiselect_and_stale_buttons_do_not_mutate_new_draft(conn, app):
    await send(app, '📝 Стати в кінець')
    old_nonce = (await context(app))['picker_nonce']
    await click(app, 'labpick', 't:1')
    await click(app, 'labpick', 't:2')
    assert (await context(app))['picker_selected'] == [1, 2]
    await send(app, '⬅️ Назад', '📝 Стати в кінець')
    new_nonce = (await context(app))['picker_nonce']
    await click(app, 'labpick', 'ok', nonce=old_nonce)
    assert (await context(app))['picker_nonce'] == new_nonce
    assert queues.get_entries(conn, app[2]) == []
    await click(app, 'labpick', 't:2')
    await click(app, 'labpick', 'ok')
    await send(app, '40')
    assert json.loads(queues.get_entries(conn, app[2])[0]['selected_labs']) == [2]


@pytest.mark.asyncio
@pytest.mark.parametrize('queue_type', ['lesson', 'consultation'])
async def test_partial_numbered_completion_keeps_place_and_updates_limit(conn, app, queue_type):
    conn.execute('UPDATE queue_sessions SET subject_id = 5, queue_type = ? WHERE id = ?', (queue_type, app[2]))
    await send(app, '📝 Стати в кінець', '1,2', '35', '✅ Здав')
    assert queues.get_user_position(conn, 1, app[2]) == 1
    await click(app, 'labdone', 't:1')
    await click(app, 'labdone', 'ok')
    row = queues.get_entries(conn, app[2])[0]
    assert row['position'] == 1 and json.loads(row['selected_labs']) == [2]
    assert row['planned_minutes'] == 10 and json.loads(row['passed_labs']) == [1]
    await send(app, '✅ Здав')
    assert queues.get_user_position(conn, 1, app[2]) is None
    assert queue_fixtures.get_history(conn, app[2])[0]['labs_passed'] == 2


@pytest.mark.asyncio
@pytest.mark.parametrize('subject,qtype', [(7, 'lesson'), (7, 'consultation'), (6, 'lesson'), (6, 'consultation'), (9, 'lesson')])
async def test_subjects_without_catalog_skip_labs_and_time(conn, app, subject, qtype):
    conn.execute('UPDATE queue_sessions SET subject_id = ?, queue_type = ? WHERE id = ?', (subject, qtype, app[2]))
    await send(app, '📝 Стати в кінець')
    row = queues.get_entries(conn, app[2])[0]
    assert row['selected_labs'] is None and row['planned_minutes'] is None
    await send(app, '📍 Моє місце')
    method = last(app)
    assert 'ліміт' not in method.text and 'лаб.' not in method.text
    assert all('лаборатор' not in b.text and 'Час здачі' not in b.text for r in method.reply_markup.inline_keyboard for b in r)
    await send(app, '✅ Завершити консультацію' if qtype == 'consultation' or subject == 7 else '✅ Здав')
    assert queues.get_user_position(conn, 1, app[2]) is None


@pytest.mark.asyncio
@pytest.mark.parametrize('stage', ['selection', 'time', 'completion'])
@pytest.mark.parametrize('button', ['⬅️ Назад', '📍 Моє місце', '📋 Черги', '📅 Розклад', '🗳 Опитування'])
async def test_navigation_cancels_numbered_drafts(conn, app, stage, button):
    if stage == 'completion':
        queues.join_queue(conn, 1, app[2], lab_numbers=[1, 2], planned_minutes=20)
        await send(app, '✅ Здав')
    else:
        await send(app, '📝 Стати в кінець')
        if stage == 'time':
            await send(app, '1,2')
    await send(app, button, '1')
    rows = queues.get_entries(conn, app[2])
    if stage == 'completion':
        assert json.loads(rows[0]['selected_labs']) == [1, 2] and rows[0]['labs_passed'] == 0
    else:
        assert rows == []
    assert 'lab_action' not in await context(app) and 'picker_nonce' not in await context(app)


@pytest.mark.asyncio
async def test_invalid_numbers_edit_and_time_only_edit_keep_position(conn, app):
    await send(app, '📝 Стати в кінець', '8', '1,1', '0')
    assert queues.get_entries(conn, app[2]) == []
    await send(app, '1,2', '20', '🧪 Обрати лабораторні', '3,4', '15', '⏱ Час здачі', '5')
    row = queues.get_entries(conn, app[2])[0]
    assert json.loads(row['selected_labs']) == [3, 4] and row['planned_minutes'] == 5 and row['position'] == 1


@pytest.mark.asyncio
async def test_legacy_passed_callback_selects_exact_labs_and_preserves_actor(conn, app):
    queues.join_queue(conn, 1, app[2], lab_numbers=[1, 2], planned_minutes=20)
    message = Message(message_id=1, date=datetime.now(), chat=Chat(id=1, type='private'),
                      from_user=User(id=5, is_bot=True, first_name='Бот'), text='Стара черга')
    callback = CallbackQuery(id='old', from_user=User(id=1, is_bot=False, first_name='Іван'),
                             chat_instance='private', message=message, data=f'sd:{app[2]}')
    await app[0].feed_update(app[1], Update(update_id=2, callback_query=callback))
    assert queues.get_user_position(conn, 1, app[2]) == 1
    await send(app, '3')  # In the subject, but not in this student's entry.
    assert json.loads(queues.get_entries(conn, app[2])[0]['selected_labs']) == [1, 2]
    await send(app, '1')
    assert json.loads(queues.get_entries(conn, app[2])[0]['selected_labs']) == [2]
