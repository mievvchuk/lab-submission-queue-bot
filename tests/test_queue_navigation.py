from datetime import datetime

import pytest
from aiogram.fsm.storage.base import StorageKey
from aiogram.types import CallbackQuery, Chat, Message, Update, User

from queue_bot.handlers.student import StudentFlow
from queue_bot.services import queues
from tests.test_numbered_flow import app


async def send(app, text, uid=1):
    message = Message(message_id=1, date=datetime.now(), chat=Chat(id=uid, type='private'),
                      from_user=User(id=uid, is_bot=False, first_name='Студент'), text=text)
    await app[0].feed_update(app[1], Update(update_id=1, message=message))


async def click(app, data, uid=1):
    message = Message(message_id=10, date=datetime.now(), chat=Chat(id=uid, type='private'),
                      from_user=User(id=5, is_bot=True, first_name='Бот'), text='Картка')
    callback = CallbackQuery(id='nav', from_user=User(id=uid, is_bot=False, first_name='Студент'),
                             chat_instance='private', message=message, data=data)
    await app[0].feed_update(app[1], Update(update_id=2, callback_query=callback))


def state(app, uid=1):
    from aiogram.fsm.context import FSMContext
    return FSMContext(app[0].storage, StorageKey(bot_id=5, chat_id=uid, user_id=uid))


def last(app):
    """Останнє надіслане або відредаговане повідомлення."""
    return next(call.args[0] for call in reversed(app[1].call_args_list)
                if call.args and isinstance(getattr(call.args[0], 'text', None), str))


def queue_buttons(app):
    return [b.callback_data for row in last(app).reply_markup.inline_keyboard for b in row
            if b.callback_data.startswith('findq:')]


@pytest.mark.asyncio
async def test_my_queue_return_survives_settings_and_never_shows_another_students_records(conn, app):
    sid = app[2]
    queues.join_queue(conn, 1, sid, lab_numbers=[1], planned_minutes=10)
    other = queues.create_session(conn, 100, 2, 1)
    queues.join_queue(conn, 2, other)
    await send(app, '📋 Черги')
    assert 'Мої черги' in last(app).text and queue_buttons(app) == [f'findq:{sid}']
    await click(app, f'findq:{sid}')
    await click(app, f'queue:{sid}:labs')
    await click(app, f'queue:{sid}:open')
    await click(app, f'queue:{sid}:back')
    assert await state(app).get_state() == StudentFlow.browsing_queues.state
    assert 'Мої черги' in last(app).text and queue_buttons(app) == [f'findq:{sid}']


@pytest.mark.asyncio
async def test_each_student_has_their_own_return_destination(conn, app):
    sid = app[2]
    for uid in (1, 2):
        queues.join_queue(conn, uid, sid)
    await send(app, '📋 Черги', uid=1)
    await click(app, f'findq:{sid}', uid=1)
    await send(app, '📋 Черги', uid=2)
    await click(app, 'findscope:all', uid=2)
    await click(app, f'findq:{sid}', uid=2)
    await click(app, f'queue:{sid}:back', uid=1)
    await click(app, f'queue:{sid}:back', uid=2)
    assert (await state(app, 1).get_data())['queue_scope'] == 'mine'
    assert (await state(app, 2).get_data())['queue_scope'] == 'all'


@pytest.mark.asyncio
async def test_my_queue_page_is_restored_and_clamped_after_completing_last_entry(conn, app):
    sids = [app[2]] + [queues.create_session(conn, 100, n, 1) for n in range(2, 7)]
    for sid in sids:
        queues.join_queue(conn, 1, sid)
    await send(app, '📋 Черги')
    await click(app, 'findpage:2')
    assert (await state(app).get_data())['page'] == 2
    selected, = queue_buttons(app)
    sid = int(selected.split(':')[1])
    await click(app, selected)
    await click(app, f'queue:{sid}:back')
    assert (await state(app).get_data())['page'] == 2
    await click(app, selected)
    await click(app, f'queue:{sid}:complete')
    await click(app, f'queue:{sid}:back')
    assert await state(app).get_state() == StudentFlow.browsing_queues.state
    assert (await state(app).get_data())['page'] == 1
    assert len(queues.list_user_sessions(conn, 1)) == 5


@pytest.mark.asyncio
async def test_finishing_the_only_queue_returns_to_empty_my_queues(conn, app):
    queues.join_queue(conn, 1, app[2])
    await send(app, '📋 Черги')
    await click(app, f'findq:{app[2]}')
    await click(app, f'queue:{app[2]}:complete')
    await click(app, f'queue:{app[2]}:back')
    assert not queues.list_user_sessions(conn, 1)
    assert 'Мої черги' in last(app).text and 'не записані' in last(app).text
