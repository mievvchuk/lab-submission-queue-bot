from unittest.mock import AsyncMock

import pytest

from tests.conftest import fail_admin_log
from aiogram.fsm.storage.base import StorageKey

from queue_bot.services import lab_catalog, lab_definitions, queues
from tests.sample_catalog import sample_catalog
from queue_bot.services.errors import BotError
from tests.test_mini_app import client, headers
from tests.test_navigation_bans import send
@pytest.fixture
def catalog():
    return sample_catalog()


def test_invalid_batches_do_not_partially_save(conn, catalog):
    for text in ['', 'без номера', '0. Назва', '101. Назва', '1 | ',
        '1. '+('А'*101), '1. Назва\n1. Інша назва', '1 | Назва | 0', '1 | Назва | 241', '1 | Назва | abc']:
        with pytest.raises(BotError):
            lab_definitions.save_batch(conn, 100, catalog, 6, text)
        assert lab_catalog.labs_for_session({'subject_id':6}, conn=conn) == ()


def test_batch_permissions_total_limit_and_audit_rollback(conn, catalog):
    with pytest.raises(BotError):
        lab_definitions.save_batch(conn, 1, catalog, 6, '1. Назва')
    with pytest.raises(BotError):
        lab_definitions.save_batch(conn, 100, catalog, 999, '1. Назва')
    lab_definitions.save_batch(conn, 100, catalog, 6, '\n'.join(f'{n}. Робота {n}' for n in range(1,21)))
    with pytest.raises(BotError):
        lab_definitions.save_batch(conn, 100, catalog, 6, '21. Зайва робота')
    fail_admin_log(conn, 'save_lab_definitions', 'audit error')
    with pytest.raises(Exception, match='audit error'):
        lab_definitions.save_batch(conn, 100, catalog, 6, '1. Оновлена назва\n2. Ще одна')
    assert lab_catalog.labs_for_session({'subject_id':6}, conn=conn)[0]['title'] == 'Робота 1'


@pytest.fixture
def labs_app(conn, make_user, catalog):
    from queue_bot.routing import ordered_routers, create_dispatcher
    make_user(100, 'Адмін Власник')
    make_user(1, 'Петренко Іван')
    for router in ordered_routers():
        router._parent_router = None
    dp = create_dispatcher(conn, catalog)
    bot = AsyncMock()
    bot.id = 5
    return dp, bot


@pytest.mark.asyncio
async def test_admin_subject_batch_preview_confirmation_and_student_picker(conn, labs_app):
    app = labs_app
    await send(app, '🧪 Лабораторні')
    await send(app, '🧪 Тестовий модуль Дзета ПС')
    await send(app, '➕ Додати / змінити лабораторні')
    await send(app, '1. Макет інтерфейсу\n2 | Інтерактивний прототип | 30')
    assert lab_catalog.labs_for_session({'subject_id':6}, conn=conn) == ()
    assert 'Інтерактивний прототип' in app[1].call_args.args[0].text
    await send(app, '✅ Зберегти лабораторні')
    assert len(lab_catalog.labs_for_session({'subject_id':6}, conn=conn)) == 2
    sid = queues.create_session(conn, 100, 6, 6)
    from queue_bot.handlers.lab_counts import begin_lab_count
    from aiogram.fsm.context import FSMContext
    from aiogram.types import Message, Chat, User
    from datetime import datetime
    state = FSMContext(storage=app[0].storage, key=StorageKey(bot_id=5,chat_id=1,user_id=1))
    message = Message(message_id=1, date=datetime.now(), chat=Chat(id=1,type='private'),
        from_user=User(id=1,is_bot=False,first_name='Іван')).as_(app[1])
    await begin_lab_count(message, state, conn, sid, subjects=app[0]['subjects'])
    assert 'Макет інтерфейсу' in app[1].call_args.args[0].text
    assert 'Інтерактивний прототип' in app[1].call_args.args[0].text


@pytest.mark.asyncio
async def test_cancelling_preview_and_non_admin_cannot_save(conn, labs_app):
    app = labs_app
    await send(app, '🧪 Лабораторні')
    await send(app, '🧪 Тестовий модуль Дзета ПС')
    await send(app, '➕ Додати / змінити лабораторні')
    await send(app, '1. Макет')
    await send(app, '⬅️ Назад')
    await send(app, '✅ Зберегти лабораторні')
    await send(app, '🧪 Лабораторні', uid=1)
    await send(app, '1. Чужа робота', uid=1)
    await send(app, '✅ Зберегти лабораторні', uid=1)
    assert lab_catalog.labs_for_session({'subject_id':6}, conn=conn) == ()
