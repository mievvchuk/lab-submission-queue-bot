from unittest.mock import AsyncMock, MagicMock

import pytest

from tests import queue_fixtures
from queue_bot.services import queues, users
from queue_bot.services.errors import BotError
from tests.test_services import ADMIN, entry_id, filled, names, positions, session  # noqa: F401


def test_swap_pages_keep_matching_wishes_first_and_exclude_self(monkeypatch):
    from queue_bot.handlers import queue_card, student

    entries = [dict(id=i, user_id=i, telegram_id=i, position=i, ready_to_swap=False, swap_wish=None,
                    full_name=f"Student {i}") for i in range(1, 12)]
    entries[9]["swap_wish"] = "higher"
    entries[0]["swap_wish"] = "lower"
    monkeypatch.setattr(queues, "get_entries", lambda conn, session: entries)
    _, candidates = student.swap_candidates(None, 1, 5)
    keys = []
    for page in (1, 2):
        markup, visible, actual = queue_card.swap_list_keyboard(1, candidates, page)
        assert actual == page and visible
        keys.extend(int(b.text.split(".")[0]) for row in markup.inline_keyboard for b in row
                    if b.callback_data.startswith("queue:1:swapto:"))
    assert keys == [1, 10, 2, 3, 4, 6, 7, 8, 9, 11]


@pytest.mark.asyncio
@pytest.mark.parametrize('new_subject', [True, False])
async def test_subject_request_keeps_type_and_plain_confirmation(conn, monkeypatch, new_subject):
    from queue_bot.handlers import student

    message = MagicMock(text="Test Teacher", from_user=MagicMock(id=77, full_name="Student", username=None))
    message.bot.send_message = AsyncMock()
    message.answer = AsyncMock()
    state = AsyncMock()
    state.get_data.return_value = {'suggest_sub_id': 42, 'suggest_sub_name': 'Existing', 'suggest_new_sub_name': 'New'}
    create = MagicMock(return_value={'id': 1})
    monkeypatch.setattr(student.subjects_module, 'create_subject_request', create)
    await student._submit_subject_request(message, state, conn, new_subject=new_subject)
    assert create.call_args.kwargs['req_type'] == ('add_subject' if new_subject else 'add_teacher')
    assert create.call_args.kwargs['subject_id'] == (None if new_subject else 42)
    reply = message.answer.await_args.args[0]
    assert ('New' if new_subject else 'Existing') in reply
    assert reply.split("\n", 1)[1].startswith("Предмет" if new_subject else "Викладача")
    message.bot.send_message.assert_awaited_once()


@pytest.mark.asyncio
@pytest.mark.parametrize("direction,current,expected,notified", [
    ("higher", None, "higher", True),
    ("lower", None, "lower", True),
    ("lower", "higher", "lower", True),
    ("higher", "higher", None, False),
    ("lower", "lower", None, False),
])
async def test_wish_buttons_toggle(conn, filled, monkeypatch, direction, current, expected, notified):
    from queue_bot.handlers import student

    queues.apply_swap_wish(conn, 2, filled, current)
    monkeypatch.setattr(student, "notify_swap_wishes", AsyncMock(return_value=[]))
    note = await student.toggle_swap_wish(AsyncMock(), conn, [], 2, filled, direction)
    assert queues.get_swap_wish(conn, 2, filled) == expected
    assert student.notify_swap_wishes.await_count == int(notified)
    assert ("знято" in note) is (expected is None)


def test_join_at_occupied_position_is_forbidden(conn, make_user, filled):
    make_user(10, "Новий Студент")
    with pytest.raises(BotError) as exc_info:
        queues.join_queue(conn, 10, filled, position=2)
    assert "зайняте" in str(exc_info.value)


def test_join_at_end_position_and_invalid_position(conn, make_user, filled):
    make_user(10, "Новий Студент")
    with pytest.raises(BotError):
        queues.join_queue(conn, 10, filled, position=0)
    with pytest.raises(BotError):
        queues.join_queue(conn, 10, filled, position=101)
    assert queues.join_queue(conn, 10, filled, position=6) == (6, 6)


def test_join_at_reserved_slot_does_not_shift(conn, make_user, filled):
    new_id = queues.finish_session(conn, ADMIN, filled, create_new=True,
                                   carry={entry_id(conn, filled, 3): 2})
    make_user(10, "Новий Студент")
    assert queues.join_queue(conn, 10, new_id, position=1) == (1, 2)
    assert names(conn, new_id) == ["Новий Студент", "Шевченко Максим"]


def test_student_marks_passed(conn, filled):
    assert queues.finish_own_entry(conn, 2, filled, passed=True) is None
    assert queues.get_user_position(conn, 2, filled) is None
    assert positions(conn, filled) == [1, 2, 3, 4]
    assert queue_fixtures.get_history(conn, filled)[0]["status"] == "completed"


def test_student_marks_not_passed_moves_to_end(conn, filled):
    assert queues.finish_own_entry(conn, 1, filled, passed=False) == 5
    assert names(conn, filled)[-1] == "Петренко Іван"
    assert positions(conn, filled) == [1, 2, 3, 4, 5]


def test_student_can_finish_in_closed_queue_but_only_own_entry(conn, make_user, filled):
    queue_fixtures.close_signup(conn, filled)
    queues.finish_own_entry(conn, 3, filled, passed=True)
    make_user(10, "Сторонній Студент")
    with pytest.raises(BotError):
        queues.finish_own_entry(conn, 10, filled, passed=True)


def test_student_can_open_queue(conn, make_user):
    make_user(1, "Петренко Іван")
    session_id = queues.create_queue(conn, 1, 3, 4, "Лаб 2")
    assert queues.get_session(conn, session_id)["status"] == "open"
    with pytest.raises(BotError):  # друга незавершена черга для того ж викладача
        queues.create_queue(conn, 1, 3, 4)


def test_unregistered_user_cannot_open_queue(conn):
    with pytest.raises(BotError):
        queues.create_queue(conn, 999, 3, 4)


def test_empty_queue_stays_open_so_students_can_still_join(conn, make_user):
    make_user(1, "Петренко Іван")
    first = queues.create_queue(conn, 1, 3, 4)
    queues.join_queue(conn, 1, first)
    queues.finish_own_entry(conn, 1, first, passed=True)
    assert queues.get_session(conn, first)["status"] == "open"


def test_first_10_positions_and_overflow_flow(conn, make_user):
    # 1. Порожня черга
    make_user(1, "Тест Перший")
    s_id = queues.create_queue(conn, 1, 3, 4)
    assert sum(e["user_id"] is not None for e in queues.get_entries(conn, s_id)[:10]) < 10

    # 2. Запис під номером 3
    queues.join_queue(conn, 1, s_id, position=3)
    assert queues.get_user_position(conn, 1, s_id) == 3

    # 3. Запис під номером 1 (вільне зарезервоване)
    make_user(2, "Тест Другий")
    queues.join_queue(conn, 2, s_id, position=1)
    assert queues.get_user_position(conn, 2, s_id) == 1

    # 4. Спроба записатися під вже зайнятим номером 3 повинна видати помилку
    make_user(3, "Тест Третій")
    with pytest.raises(BotError) as exc_info:
        queues.join_queue(conn, 3, s_id, position=3)
    assert "зайняте" in str(exc_info.value)

    # 5. Заповнюємо решту місць до 10
    # Зараз зайняті 1 і 3. Потрібно заповнити 2, 4, 5, 6, 7, 8, 9, 10
    free_positions = [2, 4, 5, 6, 7, 8, 9, 10]
    names_list = ["Четвертий", "П'ятий", "Шостий", "Сьомий", "Восьмий", "Дев'ятий", "Десятий", "Одинадцятий"]
    for idx, pos in enumerate(free_positions):
        uid = 100 + idx
        make_user(uid, f"Тест {names_list[idx]}")
        queues.join_queue(conn, uid, s_id, position=pos)

    assert (sum(e["user_id"] is not None for e in queues.get_entries(conn, s_id)[:10]) == 10)

    # 6. Коли перші 10 зайняті, вказувати номер заборонено
    make_user(20, "Тест Двадцятий")
    with pytest.raises(BotError) as exc_info:
        queues.join_queue(conn, 20, s_id, position=5)
    assert "зайняте" in str(exc_info.value)

    # 7. Запис без вказання номера ставить у кінець (на 11-те місце)
    pos, total = queues.join_queue(conn, 20, s_id)
    assert pos == 11
    assert total == 11

    # Наступний стає на 12-те місце
    make_user(21, "Тест Двадцятьперший")
    pos, total = queues.join_queue(conn, 21, s_id)
    assert pos == 12
    assert total == 12


def test_create_duplicate_queue_validation(conn, make_user):
    make_user(1, "Тест Студент")
    s_id = queues.create_queue(conn, 1, 1, 1)
    assert s_id > 0

    existing = queues.find_active_session_by_subject_teacher(conn, 1, 1)
    assert existing is not None
    assert existing["id"] == s_id

    with pytest.raises(BotError) as exc_info:
        queues.create_queue(conn, 1, 1, 1)
    assert "вже створена" in str(exc_info.value)


def test_consultation_queue_support(conn, make_user):
    from queue_bot.handlers.common import queue_label
    from tests.sample_catalog import sample_catalog
    from queue_bot import config
    subjects = sample_catalog()
    make_user(100, "Адмін Тестовий")

    # Створюємо чергу на пару та чергу на консультацію для одного й того ж викладача
    s_lesson = queues.create_session(conn, 100, 1, 1, queue_type="lesson")
    s_consult = queues.create_session(conn, 100, 1, 1, queue_type="consultation")

    assert s_lesson != s_consult

    # Перевірка пошуку за типом
    lesson_session = queues.find_active_session_by_subject_teacher(conn, 1, 1, queue_type="lesson")
    consult_session = queues.find_active_session_by_subject_teacher(conn, 1, 1, queue_type="consultation")

    assert lesson_session["id"] == s_lesson
    assert consult_session["id"] == s_consult

    # Повторне створення такого ж типу викликає помилку
    with pytest.raises(BotError) as exc_info:
        queues.create_session(conn, 100, 1, 1, queue_type="consultation")
    assert "консультацію" in str(exc_info.value)

    # Перевірка міток черг
    lbl_lesson = queue_label(subjects, lesson_session)
    lbl_consult = queue_label(subjects, consult_session)

    assert "Консультація" not in lbl_lesson
    assert "Консультація" in lbl_consult


def test_ready_to_swap_toggle_and_format(conn, filled):
    from queue_bot.handlers.common import format_entry
    from queue_bot.handlers.queue_card import compact_entry

    assert not queues.is_ready_to_swap(conn, 1, filled)
    assert queues.toggle_ready_to_swap(conn, 1, filled) is True
    assert queues.is_ready_to_swap(conn, 1, filled) is True

    entries = queues.get_entries(conn, filled)
    e1 = next(e for e in entries if e["telegram_id"] == 1)
    assert bool(e1["ready_to_swap"]) is True
    assert "🔁 [готовий до обміну]" in format_entry(e1, my_telegram_id=2)
    assert compact_entry(e1, 2, []).endswith(" 🔁")

    assert queues.toggle_ready_to_swap(conn, 1, filled) is False
    assert queues.is_ready_to_swap(conn, 1, filled) is False


def test_swap_wish_higher_and_lower(conn, filled):
    from queue_bot.handlers.common import format_entry
    from queue_bot.handlers.queue_card import compact_entry, swap_keyboard

    def labels(wish):
        return [b.text for row in swap_keyboard(filled, wish).inline_keyboard for b in row]

    assert queues.get_swap_wish(conn, 2, filled) is None
    assert queues.apply_swap_wish(conn, 2, filled, "higher") is True
    assert queues.get_swap_wish(conn, 2, filled) == "higher"
    assert queues.is_ready_to_swap(conn, 2, filled) is True
    e2 = next(e for e in queues.get_entries(conn, filled) if e["telegram_id"] == 2)
    assert "⬆️ [хочу вище]" in format_entry(e2)
    assert compact_entry(e2, 1, []).endswith(" ⬆️")
    assert {"⏸ Зняти «хочу вище»", "⬇️ Хочу нижче"} <= set(labels("higher"))

    assert queues.apply_swap_wish(conn, 2, filled, "lower") is True
    e2 = next(e for e in queues.get_entries(conn, filled) if e["telegram_id"] == 2)
    assert "⬇️ [хочу нижче]" in format_entry(e2)
    assert {"⬆️ Хочу вище", "⏸ Зняти «хочу нижче»"} <= set(labels("lower"))

    assert not queues.apply_swap_wish(conn, 2, filled, "lower")
    assert queues.apply_swap_wish(conn, 2, filled, None, remove_only="lower")
    assert queues.get_swap_wish(conn, 2, filled) is None
    e2 = next(e for e in queues.get_entries(conn, filled) if e["telegram_id"] == 2)
    assert "хочу" not in format_entry(e2)


def test_ready_to_swap_cleared_on_swap_and_leave(conn, filled):
    # Вмикаємо статус для студента 1
    queues.apply_swap_wish(conn, 1, filled, "lower")
    assert queues.get_swap_wish(conn, 1, filled) == "lower"

    # Знаходимо entry_id для 1 та 2
    entries = queues.get_entries(conn, filled)
    e1 = next(e for e in entries if e["telegram_id"] == 1)
    e2 = next(e for e in entries if e["telegram_id"] == 2)

    # Обмін місцями скидає swap_wish
    queue_fixtures.swap_entries(conn, e1["id"], e2["id"])
    assert queues.get_swap_wish(conn, 1, filled) is None
    assert queues.get_swap_wish(conn, 2, filled) is None

    # Вмикаємо знову та перевіряємо скидання при виході
    queues.apply_swap_wish(conn, 1, filled, "higher")
    assert queues.get_swap_wish(conn, 1, filled) == "higher"
    queues.leave_queue(conn, 1, filled)
    assert queues.get_swap_wish(conn, 1, filled) is None


@pytest.mark.asyncio
async def test_notify_swap_wishes_and_smart_match(conn, filled):
    from unittest.mock import AsyncMock, MagicMock
    from queue_bot.handlers.common import _swap_wish_cooldowns, notify_swap_wishes

    sample_subjects = [{"id": "sub1", "name": "ТЕХ", "teachers": [{"id": "teach1", "name": "Умовний Є.С."}]}]
    _swap_wish_cooldowns.clear()
    bot = MagicMock()
    bot.send_message = AsyncMock()

    # Студент 2 (позиція 2) ставить "higher" -> студент 1 (позиція 1) отримує сповіщення
    queues.apply_swap_wish(conn, 2, filled, "higher")
    matches = await notify_swap_wishes(bot, conn, sample_subjects, filled, 2, "higher")
    assert matches == []
    assert bot.send_message.call_count == 1
    call_args = bot.send_message.call_args
    # Сповіщення надіслано студенту 1
    assert call_args[0][0] == 1
    assert "Студент за вами готовий піти здавати раніше" in call_args[0][1]
    # Перевіряємо наявність інлайн-кнопки sw_req
    kb = call_args[1]["reply_markup"]
    btn = kb.inline_keyboard[0][0]
    assert btn.callback_data.startswith("sw_req:")

    # Перевірка захисту від спаму (cooldown): повторний виклик не шле сповіщення знову
    bot.send_message.reset_mock()
    await notify_swap_wishes(bot, conn, sample_subjects, filled, 2, "higher")
    assert bot.send_message.call_count == 0

    # Тепер студент 1 (позиція 1) вмикає "lower"
    # Оскільки студент 2 вже має "higher", для студента 2 спрацьовує Smart Match!
    _swap_wish_cooldowns.clear()
    queues.apply_swap_wish(conn, 1, filled, "lower")
    matches2 = await notify_swap_wishes(bot, conn, sample_subjects, filled, 1, "lower")
    assert len(matches2) == 1
    assert matches2[0]["telegram_id"] == 2
    assert bot.send_message.call_count == 1
    call_args2 = bot.send_message.call_args
    assert call_args2[0][0] == 2
    assert "Знайдено можливість для обміну місцями" in call_args2[0][1]


@pytest.mark.asyncio
async def test_swap_request_from_notification_callback(conn, filled):
    from unittest.mock import AsyncMock, MagicMock
    from queue_bot.handlers.student import swap_request_from_notification

    sample_subjects = [{"id": "sub1", "name": "ТЕХ", "teachers": [{"id": "teach1", "name": "Умовний Є.С."}]}]

    entries = queues.get_entries(conn, filled)
    e1 = next(e for e in entries if e["telegram_id"] == 1)
    e2 = next(e for e in entries if e["telegram_id"] == 2)

    from aiogram.types import Message
    callback = MagicMock()
    callback.from_user.id = 1
    from queue_bot.services import swap_requests
    callback.data = swap_requests.notification_button(e1, e2)
    callback.bot.send_message = AsyncMock()
    callback.message = MagicMock(spec=Message)
    callback.message.edit_text = AsyncMock()

    await swap_request_from_notification(callback, conn, sample_subjects)

    # Перевіряємо, що студенту 2 надійшла пропозиція обміну
    assert callback.bot.send_message.call_count == 1
    sent_args = callback.bot.send_message.call_args
    assert sent_args[0][0] == 2
    assert "Пропозиція обміну місцями" in sent_args[0][1]
    # Клавіатура містить sw_yes та sw_no
    kb = sent_args[1]["reply_markup"]
    btn_yes = kb.inline_keyboard[0][0]
    btn_no = kb.inline_keyboard[0][1]
    request = conn.execute("SELECT * FROM swap_requests").fetchone()
    assert btn_yes.callback_data == f"sw_yes:{request['token']}"
    assert btn_no.callback_data == f"sw_no:{request['token']}"
    assert "10 хв" in sent_args[0][1]


def test_queue_card_is_short_and_shows_own_place(conn, filled):
    from queue_bot.handlers.queue_card import card_text
    from tests.sample_catalog import sample_catalog

    session = queues.get_session(conn, filled)
    text = card_text(conn, sample_catalog(), session, 2)
    assert "📍 Ви <b>№2</b> · перед вами 1" in text
    assert "👉 <b>2." in text
    assert "[хочу" not in text and "ліміт" not in text
    details = card_text(conn, sample_catalog(), session, 2, details=True)
    assert "хоче вище" in details
