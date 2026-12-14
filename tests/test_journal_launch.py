from datetime import datetime

from aiogram.types import CallbackQuery, Chat, Message, Update, User
import pytest

from queue_bot import config
from queue_bot.handlers.common import get_admin_reply_menu, get_reply_menu
from queue_bot.services import journal, users
from queue_bot.services.lesson_scheduler import subject_name
from tests.test_navigation_bans import app, send


def test_journal_reply_buttons_are_plain_text(conn):
    for menu in (get_reply_menu(conn, 999), get_reply_menu(conn, 100), get_admin_reply_menu()):
        buttons = [button for row in menu.keyboard for button in row if button.text == '📖 Електронний журнал']
        assert len(buttons) == 1
        assert buttons[0].web_app is None


async def choose(app, label, uid=1):
    bot = app[1]
    markup = next(
        call.args[0].reply_markup for call in reversed(bot.call_args_list)
        if call.args and getattr(getattr(call.args[0], 'reply_markup', None), 'inline_keyboard', None)
    )
    button = next(b for row in markup.inline_keyboard for b in row if b.text == label)
    message = Message(message_id=10, date=datetime.now(), chat=Chat(id=uid, type='private'),
                      from_user=User(id=5, is_bot=True, first_name='Бот'), text='Журнал')
    callback = CallbackQuery(id='journal', from_user=User(id=uid, is_bot=False, first_name='Тест'),
                             chat_instance='private', message=message, data=button.callback_data)
    await app[0].feed_update(bot, Update(update_id=2, callback_query=callback))


@pytest.mark.asyncio
async def test_journal_edit_works_without_mini_app_url_and_uses_shared_records(app, conn, monkeypatch):
    monkeypatch.setattr(config, 'MINI_APP_URL', '')
    await send(app, '📖 Електронний журнал', uid=1)
    assert 'Мої оцінки' in app[1].call_args.args[0].text
    assert 'Журнал групи' not in str(app[1].call_args.args[0].reply_markup)

    await choose(app, '📅 Навчальний період')
    await choose(app, journal.current_period().replace(':', ' · семестр '))
    await choose(app, '✏️ Змінити оцінки')
    await choose(app, 'Предмет')
    await choose(app, 'Оцінка · —')
    await send(app, '4,5', uid=1)
    data = journal.view(conn, 1, app[0]['subjects'])
    record, = data['records']
    assert (record['grade'], record['user_id'], record['number'], record['part']) == (4.5, data['viewer_id'], 1, 1)
    await choose(app, 'Атестація 2')
    assert '✓ Атестація 2' in str(app[1].call_args.args[0].reply_markup)
    await choose(app, 'Атестація 1')
    assert 'Оцінка · 4.5' in str(app[1].call_args.args[0].reply_markup)

    monkeypatch.setattr(config, 'MINI_APP_URL', 'https://bot.example/app/')
    await send(app, '📖 Електронний журнал', uid=1)
    buttons = [b for row in app[1].call_args.args[0].reply_markup.inline_keyboard for b in row]
    assert next(b for b in buttons if b.web_app).web_app.url == 'https://bot.example/app/?page=journal'


@pytest.mark.asyncio
async def test_group_button_sends_two_separate_tables_without_raw_grades(app, conn, monkeypatch):
    from aiogram.methods import SendPhoto
    from queue_bot.services import journal_overview_image

    app[0]["subjects"].append({"id": 7, "name": "Філософія"})
    for uid, subject, number, grade in (
        (1, "Філософія", 1, 4.499), (1, "Предмет", 1, 0), (100, "Філософія", 1, 4.5),
        (1, "Тестовий модуль Тета", 3, 3.5),
    ):
        journal.submit(conn, uid, app[0]["subjects"], {
            "subject_key": subject_name(subject), "kind": "lab", "number": number,
            "part": 1, "grade": grade, "note": "Приватна примітка",
        })
    snapshots = []
    original = journal_overview_image.render_group

    def render(period, names, by_student, *, attestation):
        snapshots.append((attestation, names, by_student))
        return original(period, names, by_student, attestation=attestation)

    monkeypatch.setattr(journal_overview_image, "render_group", render)
    await send(app, "Електронний журнал", uid=100)
    app[1].reset_mock()
    await choose_from_state(app, "group_overview", uid=100)
    (first, names, rows_first), (second, names_second, rows_second) = snapshots
    assert (first, second) == (1, 2)
    assert names[0] == "Філософія" and names_second == names
    assert dict(rows_first)["Петренко Іван"][0] == 4
    assert dict(rows_first)["Петренко Іван"][names.index("Предмет")] == 0
    assert dict(rows_first)["Адмін Власник"][0] == 5
    assert dict(rows_second)["Петренко Іван"][0] is None
    assert dict(rows_second)["Петренко Іван"][names.index("Тестовий модуль Тета")] == 4
    assert "Приватна примітка" not in str(snapshots)
    photos = [call.args[0] for call in app[1].call_args_list if isinstance(call.args[0], SendPhoto)]
    assert [photo.caption for photo in photos] == ["Журнал групи · Атестація 1", "Журнал групи · Атестація 2"]
    assert all(photo.protect_content is False for photo in photos)
    menu = app[1].call_args.args[0]
    assert not any("Петренко" in b.text for row in menu.reply_markup.inline_keyboard for b in row)
    assert len([b for row in menu.reply_markup.inline_keyboard for b in row]) <= 3


async def choose_from_state(app, action, uid):
    from tests.test_navigation_bans import data

    stored = (await data(app, uid=uid))["journal"]
    index = next(i for i, args in enumerate(stored["actions"]) if args[0] == action)
    message = Message(message_id=10, date=datetime.now(), chat=Chat(id=uid, type='private'),
                      from_user=User(id=5, is_bot=True, first_name='Бот'), text='Журнал')
    callback = CallbackQuery(id='journal', from_user=User(id=uid, is_bot=False, first_name='Тест'),
        chat_instance='private', message=message, data=f"jr:{stored['token']}:{index}")
    await app[0].feed_update(app[1], Update(update_id=2, callback_query=callback))


@pytest.mark.asyncio
async def test_group_callback_checks_admin_role_before_sending_any_report(app, monkeypatch):
    from aiogram.fsm.storage.base import StorageKey
    from aiogram.methods import SendMediaGroup, SendPhoto
    from unittest.mock import Mock
    from queue_bot.services import journal_overview_image

    await app[0].storage.set_data(
        StorageKey(bot_id=5, chat_id=1, user_id=1),
        {"journal": {"token": "testtoken", "actions": [["group_overview"]]}},
    )
    renderer = Mock()
    monkeypatch.setattr(journal_overview_image, "render_group", renderer)
    await choose_from_state(app, "group_overview", uid=1)
    renderer.assert_not_called()
    assert not any(isinstance(call.args[0], (SendPhoto, SendMediaGroup))
                   for call in app[1].call_args_list if call.args)


@pytest.mark.asyncio
async def test_group_report_stays_protected_for_admin_who_does_not_own_the_bot(app, conn):
    from aiogram.methods import SendPhoto
    from queue_bot.services import admins

    admins.add_admin(conn, 100, 1)
    await send(app, "Електронний журнал", uid=1)
    app[1].reset_mock()
    await choose_from_state(app, "group_overview", uid=1)
    photo = next(call.args[0] for call in app[1].call_args_list if isinstance(call.args[0], SendPhoto))
    assert photo.protect_content is True


@pytest.mark.asyncio
async def test_long_personal_report_is_delivered_as_one_private_album(app, monkeypatch):
    from aiogram.methods import SendMediaGroup
    from queue_bot.services import journal_overview_image

    monkeypatch.setattr(journal_overview_image, "render_personal", lambda *_: [b"first", b"second", b"third"])
    await send(app, "Електронний журнал", uid=1)
    album, = [call.args[0] for call in app[1].call_args_list if isinstance(call.args[0], SendMediaGroup)]
    assert album.chat_id == 1 and album.protect_content is False
    assert [item.media.data for item in album.media] == [b"first", b"second", b"third"]


@pytest.mark.asyncio
@pytest.mark.parametrize("uid,expected", [(1, 4.25), (100, 5)])
async def test_personal_button_immediately_sends_all_subjects_but_only_own_grades(app, conn, uid, expected):
    from aiogram.methods import SendPhoto

    subjects = app[0]["subjects"]
    subjects.append({"id": 7, "name": "Філософія"})
    for student, grade in ((1, 4.25), (100, 5)):
        for name in ("Предмет", "Філософія"):
            journal.submit(conn, student, subjects, {
                "subject_key": subject_name(name), "kind": "lab", "number": 1, "part": 1, "grade": grade,
            })

    from queue_bot.services import journal_overview_image
    from unittest.mock import patch
    with patch.object(journal_overview_image, "render_personal", wraps=journal_overview_image.render_personal) as render:
        await send(app, "Електронний журнал", uid=uid)
    name, period, sections, summaries = render.call_args.args
    assert summaries["Філософія"]["1"]["attestation_grade"] == int(expected + 0.5)
    entered = {title: [v for _, _, values in entries for v in values if v is not None]
               for title, entries in sections if entries}
    assert entered == {"Предмет": [expected], "Філософія": [expected]}
    assert "Мої оцінки" in app[1].call_args.args[0].text
    photo = next(call.args[0] for call in app[1].call_args_list if isinstance(call.args[0], SendPhoto))
    assert photo.photo.data.startswith(b"\x89PNG")
    assert photo.chat_id == uid and photo.protect_content is False
    menu = app[1].call_args.args[0]
    buttons = [b.text for row in menu.reply_markup.inline_keyboard for b in row]
    assert "Предмет" not in buttons and "Філософія" not in buttons
    assert "✏️ Змінити оцінки" in buttons
    assert ("👥 Журнал групи" in buttons) is (uid == 100)


@pytest.mark.asyncio
async def test_private_message_assigns_architecture_digits_to_own_grade_cells(app, conn):
    app[0]["subjects"].append({"id": 90, "name": "Тестовий модуль Дельта", "teachers": []})
    key = subject_name("Тестовий модуль Дельта")
    period = journal.current_period()
    own = users.get_user(conn, 1)["id"]
    other = users.get_user(conn, 100)["id"]
    for uid, number, part, grade, note in ((1, 1, 1, 1, "Зберегти примітку"), (1, 2, 3, 3, ""), (100, 1, 1, 2, "")):
        journal.submit(conn, uid, app[0]["subjects"], {
            "period": period, "subject_key": key, "kind": "lab", "number": number, "part": part,
            "grade": grade, "note": note,
        })

    await send(app, "ТМД 4545540", uid=1)
    assert "Перші 7 клітинок" in app[1].call_args.args[0].text
    rows = journal.view(conn, 100, app[0]["subjects"], group=True, period=period)["records"]
    own_rows = sorted((row for row in rows if row["user_id"] == own), key=lambda row: (row["number"], row["part"]))
    assert [(row["number"], row["part"], row["grade"]) for row in own_rows] == [
        (1, 1, 4), (1, 2, 5), (1, 3, 4), (1, 4, 5), (1, 5, 5), (2, 1, 4), (2, 2, 0), (2, 3, 3),
    ]
    assert own_rows[0]["note"] == "Зберегти примітку" and own_rows[0]["revision"] == 1
    assert next(row["grade"] for row in rows if row["user_id"] == other) == 2
    audit = conn.execute("SELECT COUNT(*) FROM journal_cell_events").fetchone()[0]
    await send(app, "ТМД 4545540", uid=1)
    assert conn.execute("SELECT COUNT(*) FROM journal_cell_events").fetchone()[0] == audit


@pytest.mark.asyncio
async def test_physical_education_shortcut_and_invalid_grade_series(app, conn):
    await send(app, "Фізкультура 5674", uid=1)
    assert "цифр від 0 до 5" in app[1].send_message.await_args.args[1]
    assert conn.execute("SELECT COUNT(*) FROM journal_cells").fetchone()[0] == 0
    await send(app, "Фізра 54545", uid=1)
    assert "4 клітинок" in app[1].send_message.await_args.args[1]
    assert conn.execute("SELECT COUNT(*) FROM journal_cells").fetchone()[0] == 0
    await send(app, "ФВ 4505", uid=100)
    assert "Тестовий модуль Тета" in app[1].call_args.args[0].text
    grades = conn.execute("SELECT user_id, grade FROM journal_cells ORDER BY number").fetchall()
    assert [row["grade"] for row in grades] == [4, 5, 0, 5]
    assert {row["user_id"] for row in grades} == {users.get_user(conn, 100)["id"]}


@pytest.mark.asyncio
async def test_coursework_shows_one_grade_menu_after_its_photo(app, conn):
    title = "Курсова робота з ТЕХ"
    app[0]["subjects"].append({"id": 7, "name": title, "teachers": []})
    await send(app, "Електронний журнал", uid=1)
    await choose(app, "✏️ Змінити оцінки")
    await choose(app, title)
    photo, menu = [call.args[0] for call in app[1].call_args_list[-2:]]
    assert photo.photo.data.startswith(b"\x89PNG")
    buttons = [button.text for row in menu.reply_markup.inline_keyboard for button in row]
    assert "➕ Додати оцінку" in buttons
    assert not any("атестація" in label.lower() for label in buttons)
    await choose(app, "➕ Додати оцінку")
    await choose(app, "5")
    record, = journal.view(conn, 1, app[0]["subjects"])["records"]
    assert (record["subject_key"], record["grade"], record["number"], record["part"]) == (
        subject_name(title), 5, 1, 1,
    )


@pytest.mark.asyncio
@pytest.mark.parametrize("failed_photos", [1, 2])
async def test_journal_retries_photo_and_keeps_grade_menu_available(app, conn, monkeypatch, failed_photos):
    from aiogram.exceptions import TelegramNetworkError
    from aiogram.methods import SendMessage, SendPhoto

    from queue_bot.handlers import journal as handler

    monkeypatch.setattr(handler, "_SEND_RETRY_DELAY", 0)
    await send(app, "Електронний журнал", uid=1)
    await choose(app, "✏️ Змінити оцінки")
    attempts = []
    delivered = []

    async def transport(method, **kwargs):
        if isinstance(method, SendPhoto):
            attempts.append(method.photo.data)
            if len(attempts) <= failed_photos:
                raise TelegramNetworkError(method=method, message="Server disconnected")
        if isinstance(method, (SendMessage, SendPhoto)):
            delivered.append(method)
        return True

    app[1].side_effect = transport
    await choose(app, "Предмет")
    assert len(attempts) == 2 and attempts[0] == attempts[1]
    if failed_photos == 1:
        assert isinstance(delivered[0], SendPhoto)
    menu = delivered[-1]
    assert isinstance(menu, SendMessage)
    assert ("Telegram тимчасово" in menu.text) == (failed_photos == 2)
    assert "Зображення оцінок" in str(menu.reply_markup)
    await choose(app, "Оцінка · —")
    await choose(app, "4")
    row, = journal.view(conn, 1, app[0]["subjects"])["records"]
    assert row["grade"] == 4


@pytest.mark.asyncio
async def test_journal_keeps_original_subject_buttons_when_menu_delivery_fails(app, monkeypatch):
    from aiogram.exceptions import TelegramNetworkError
    from aiogram.methods import SendMessage

    from queue_bot.handlers import journal as handler
    from tests.test_navigation_bans import data

    monkeypatch.setattr(handler, "_SEND_RETRY_DELAY", 0)
    await send(app, "Електронний журнал", uid=1)
    await choose(app, "✏️ Змінити оцінки")
    before = (await data(app, uid=1))["journal"]
    failures = []

    async def transport(method, **kwargs):
        if isinstance(method, SendMessage) and method.reply_markup:
            failures.append(method)
            raise TelegramNetworkError(method=method, message="Server disconnected")
        return True

    app[1].side_effect = transport
    await choose(app, "Предмет")
    assert len(failures) == 2
    assert (await data(app, uid=1))["journal"] == before


@pytest.mark.asyncio
async def test_journal_grade_deletion_requires_telegram_confirmation(app, conn):
    subjects = app[0]['subjects']
    journal.submit(conn, 1, subjects, {
        'subject_key': subject_name('Предмет'), 'kind': 'lab', 'number': 1, 'grade': 4,
    })
    await send(app, '📖 Електронний журнал', uid=1)
    await choose(app, '✏️ Змінити оцінки')
    await choose(app, 'Предмет')
    await choose(app, 'Оцінка · 4')
    await choose(app, '🗑 Видалити оцінку')
    assert journal.view(conn, 1, subjects)['records'][0]['grade'] == 4
    await choose(app, '❌ Скасувати')
    assert journal.view(conn, 1, subjects)['records'][0]['grade'] == 4
    await choose(app, '🗑 Видалити оцінку')
    await choose(app, '🗑 Так, видалити')
    assert not journal.view(conn, 1, subjects)['records']
    assert 'Оцінку видалено' in app[1].call_args.args[0].text
    await choose(app, 'Оцінка · —')
    await choose(app, '0')
    assert journal.view(conn, 1, subjects)['records'][0]['grade'] == 0
