import pytest

from queue_bot.services import queues
from queue_bot.services import subjects as subjects_module
from queue_bot.services.errors import BotError, PermissionDenied
from queue_bot.storage import catalog
from tests.test_mini_app import client, headers  # noqa: F401  фікстури pytest


def catalog_with_two(conn):
    items = [{'id': 1, 'name': 'Програмування', 'teachers': [{'id': 1, 'name': 'Викладач'}]},
             {'id': 2, 'name': 'Бази даних', 'teachers': [{'id': 1, 'name': 'Викладач'}]}]
    catalog.insert_subjects(conn, items)
    return items


def test_archived_subject_blocks_new_queues_and_closes_open_ones(conn, make_user):
    make_user(1, 'Петренко Іван')
    items = catalog_with_two(conn)
    open_id = queues.create_session(conn, 100, 1, 1)
    queues.join_queue(conn, 1, open_id)

    with pytest.raises(PermissionDenied):
        subjects_module.set_subject_archived(conn, 1, items, 1, True)
    assert subjects_module.set_subject_archived(conn, 100, items, 1, True) == 1

    assert queues.get_session(conn, open_id)['status'] == 'archived'
    assert [s['id'] for s in subjects_module.active_subjects(items)] == [2]
    # Архів зберігається в базі й читається після перезапуску.
    assert catalog.subjects(conn)[0].get('archived') is True
    for create in (lambda: queues.create_session(conn, 100, 1, 1),
                   lambda: queues.create_queue(conn, 1, 1, 1)):
        with pytest.raises(BotError, match='в архіві'):
            create()
    queues.create_queue(conn, 1, 2, 1)  # інші предмети не зачеплено

    with pytest.raises(BotError, match='уже в архіві'):
        subjects_module.set_subject_archived(conn, 100, items, 1, True)
    assert subjects_module.set_subject_archived(conn, 100, items, 1, False) == 0
    assert 'archived' not in catalog.subjects(conn)[0]
    queues.create_session(conn, 100, 1, 1)


@pytest.mark.asyncio
async def test_mini_app_hides_archived_subjects_and_lets_admin_restore(client, conn):
    from queue_bot.mini_app import api
    ctx = client.server.app[api.CONTEXT]
    catalog.insert_subjects(conn, ctx['subjects'])
    archive = await client.post('/api/miniapp/admin/manage/subjects?mode=admin', headers=headers(100),
                                json={'action': 'archive', 'subject_id': 1})
    assert archive.status == 200, await archive.text()
    listed = await (await client.get('/api/miniapp/catalog', headers=headers(1))).json()
    assert [s['id'] for s in listed['subjects']] == [7]
    created = await client.post('/api/miniapp/queues', headers=headers(1),
                                json={'subject_id': 1, 'teacher_id': 1, 'type': 'lesson'})
    assert created.status == 400 and 'архів' in (await created.json())['error']
    student = await client.post('/api/miniapp/admin/manage/subjects?mode=admin', headers=headers(1),
                                json={'action': 'restore', 'subject_id': 1})
    assert student.status == 403
    restore = await client.post('/api/miniapp/admin/manage/subjects?mode=admin', headers=headers(100),
                                json={'action': 'restore', 'subject_id': 1})
    assert restore.status == 200
    assert 1 in [s['id'] for s in (await (await client.get('/api/miniapp/catalog', headers=headers(1))).json())['subjects']]


@pytest.mark.asyncio
async def test_bot_archive_asks_before_closing_queues_then_archives(conn, make_user):
    from unittest.mock import AsyncMock, MagicMock
    from queue_bot.handlers.admin.subjects import admin_subject_archive_callback
    items = catalog_with_two(conn)
    queues.create_session(conn, 100, 1, 1)

    def press(data):
        callback = MagicMock(data=data, message=None)
        callback.from_user.id = 100
        callback.answer, callback.bot.send_message = AsyncMock(), AsyncMock()
        return callback

    ask = press('subjarch:1:ask')
    await admin_subject_archive_callback(ask, conn, items)
    text = ask.bot.send_message.call_args.args[1]
    assert 'Відкритих черг: 1' in text and 'archived' not in items[0]
    done = press('subjarch:1:archive')
    await admin_subject_archive_callback(done, conn, items)
    assert items[0]['archived'] is True
    assert 'Закрито черг: 1' in done.answer.call_args.args[0]
    assert '🗄 Програмування' in str(done.bot.send_message.call_args.kwargs['reply_markup'])
