from datetime import datetime

import pytest
from aiogram.exceptions import TelegramBadRequest
from aiogram.methods import EditMessageText, SendMessage
from aiogram.types import CallbackQuery, Chat, Message, Update, User

from queue_bot.handlers.common import format_queue
from queue_bot.handlers.queue_card import card_text
from queue_bot.services import queues
from tests.test_queue_navigation import app, state


def response(app, uid=1, mid=42):
    return Message(message_id=mid, date=datetime.now(), chat=Chat(id=uid, type='private'),
                   from_user=User(id=5, is_bot=True, first_name='Бот'), text='Черга').as_(app[1])


async def refresh_callback(app, sid, mid=42, uid=1, data=None):
    callback = CallbackQuery(id='refresh', from_user=User(id=uid, is_bot=False, first_name='Студент'),
                             chat_instance='private', message=response(app, uid=uid, mid=mid),
                             data=data or f'queue:{sid}:refresh')
    await app[0].feed_update(app[1], Update(update_id=2, callback_query=callback))


def edits(app):
    return [c.args[0] for c in app[1].call_args_list if c.args and isinstance(c.args[0], EditMessageText)]


def fail_edits(app, reason, sent=None):
    def bot_call(method, *args, **kwargs):
        if isinstance(method, EditMessageText):
            raise TelegramBadRequest(method=method, message=reason)
        return sent
    app[1].side_effect = bot_call


@pytest.mark.asyncio
async def test_inline_refresh_edits_same_message_and_updates_content_and_controls(conn, app):
    sid = app[2]
    queues.join_queue(conn, 2, sid, lab_numbers=[1], planned_minutes=10)
    await refresh_callback(app, sid)
    edit, = edits(app)
    assert edit.chat_id == 1 and edit.message_id == 42
    assert 'Коваль Андрій' in edit.text
    assert any(b.callback_data == f'queue:{sid}:refresh' for r in edit.reply_markup.inline_keyboard for b in r)
    assert not any(isinstance(call.args[0], SendMessage) for call in app[1].call_args_list)
    assert (await state(app).get_data())['session_id'] == sid


@pytest.mark.asyncio
async def test_unchanged_queue_refresh_is_successful_without_new_message(conn, app):
    fail_edits(app, 'Bad Request: message is not modified')
    await refresh_callback(app, app[2])
    assert not any(isinstance(call.args[0], SendMessage) for call in app[1].call_args_list)
    assert app[1].call_args.args[0].show_alert is None


@pytest.mark.asyncio
async def test_deleted_queue_message_is_replaced_once_then_refreshed(conn, app):
    fail_edits(app, 'Bad Request: message to edit not found', sent=response(app, mid=99))
    await refresh_callback(app, app[2])
    assert sum(isinstance(c.args[0], SendMessage) for c in app[1].call_args_list) == 1
    app[1].reset_mock(side_effect=True)
    await refresh_callback(app, app[2], mid=99)
    assert edits(app)[0].message_id == 99
    assert not any(isinstance(c.args[0], SendMessage) for c in app[1].call_args_list)


@pytest.mark.asyncio
async def test_admin_refresh_keeps_admin_view_and_uses_own_message(conn, app, make_user):
    make_user(100, 'Адмін Власник')
    await refresh_callback(app, app[2], mid=88, uid=100, data=f'aq:{app[2]}:refresh')
    edit, = edits(app)
    assert edit.chat_id == 100 and edit.message_id == 88
    assert 'Керування чергою' in edit.text


def test_active_queue_and_card_have_no_permanence_labels(conn, app):
    sid = app[2]
    queues.join_queue(conn, 1, sid)
    session = queues.get_session(conn, sid)
    for text in (format_queue(app[0]['subjects'], session, queues.get_entries(conn, sid), 1),
                 card_text(conn, app[0]['subjects'], session, 1)):
        assert 'постійна' not in text.casefold() and 'запис доступний завжди' not in text.casefold()
    assert 'Ви <b>№1</b>' in card_text(conn, app[0]['subjects'], session, 1)
