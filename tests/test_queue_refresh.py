from datetime import datetime

import pytest
from aiogram.exceptions import TelegramBadRequest
from aiogram.methods import EditMessageText, SendMessage
from aiogram.types import CallbackQuery, Chat, Message, Update, User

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
async def test_deleted_queue_message_is_replaced_once_then_refreshed(conn, app):
    fail_edits(app, 'Bad Request: message to edit not found', sent=response(app, mid=99))
    await refresh_callback(app, app[2])
    assert sum(isinstance(c.args[0], SendMessage) for c in app[1].call_args_list) == 1
    app[1].reset_mock(side_effect=True)
    await refresh_callback(app, app[2], mid=99)
    assert edits(app)[0].message_id == 99
    assert not any(isinstance(c.args[0], SendMessage) for c in app[1].call_args_list)
