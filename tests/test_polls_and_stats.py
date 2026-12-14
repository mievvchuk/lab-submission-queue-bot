from datetime import datetime, timedelta
from unittest.mock import AsyncMock, MagicMock
from zoneinfo import ZoneInfo

import pytest

from queue_bot import config
from queue_bot.handlers.common import (
    get_admin_polls_menu,
    get_admin_reply_menu,
    get_reply_menu,
)
from queue_bot.services import polls
from queue_bot.services.errors import BotError

UK_TZ = ZoneInfo(config.TIMEZONE)


def test_create_poll_validation(conn):
    with pytest.raises(BotError, match="Запитання опитування не може бути порожнім"):
        polls.create_poll(conn, actor_id=100, question="   ", options=["Так", "Ні"])

    with pytest.raises(BotError, match="щонайменше 2 варіанти"):
        polls.create_poll(conn, actor_id=100, question="Чи буде пара?", options=["Так"])

    with pytest.raises(BotError, match="Максимальна кількість варіантів"):
        polls.create_poll(
            conn,
            actor_id=100,
            question="Оберіть варіант",
            options=[f"Варіант {i}" for i in range(11)],
        )


def test_public_poll_voting_and_results(conn, make_user):
    make_user(101, "Іванов Іван")
    make_user(102, "Петренко Петро")

    closes_at = (datetime.now(UK_TZ) + timedelta(minutes=60)).isoformat()
    poll_id = polls.create_poll(
        conn,
        actor_id=100,
        question="Чи переносимо консультацію на п'ятницю?",
        options=["✅ Так", "❌ Ні", "🤔 Утримаюсь"],
        is_anonymous=False,
        allows_multiple=False,
        target="private",
        closes_at=closes_at,
    )

    polls.register_poll_instance(conn, poll_id, chat_id=101, message_id=5001, tg_poll_id="tg_poll_101")
    polls.register_poll_instance(conn, poll_id, chat_id=102, message_id=5002, tg_poll_id="tg_poll_102")

    # User 101 votes for option 0
    found_id = polls.record_poll_answer(conn, "tg_poll_101", 101, "Іван", [0])
    assert found_id == poll_id

    # User 102 votes for option 1
    polls.record_poll_answer(conn, "tg_poll_102", 102, "Петро", [1])

    results = polls.get_poll_results(conn, poll_id)
    assert results["total_voters"] == 2
    assert results["options"][0]["count"] == 1
    assert results["options"][0]["percent"] == 50
    assert "Іванов Іван" in results["options"][0]["voters"]
    assert results["options"][1]["count"] == 1
    assert "Петренко Петро" in results["options"][1]["voters"]

    # User 102 changes vote to option 0
    polls.record_poll_answer(conn, "tg_poll_102", 102, "Петро", [0])
    results2 = polls.get_poll_results(conn, poll_id)
    assert results2["total_voters"] == 2
    assert results2["options"][0]["count"] == 2
    assert results2["options"][0]["percent"] == 100
    assert results2["options"][1]["count"] == 0

    text = polls.format_poll_results(conn, poll_id)
    assert "Чи переносимо консультацію на" in text
    assert "Іванов Іван" in text
    assert "Петренко Петро" in text
    assert "👀 Публічне" in text


def test_anonymous_poll_state_aggregation(conn):
    poll_id = polls.create_poll(
        conn,
        actor_id=100,
        question="Анонімне опитування щодо формату здачі",
        options=["Онлайн", "Офлайн"],
        is_anonymous=True,
        allows_multiple=False,
        target="private",
    )

    polls.register_poll_instance(conn, poll_id, chat_id=101, message_id=6001, tg_poll_id="anon_poll_1")
    polls.register_poll_instance(conn, poll_id, chat_id=102, message_id=6002, tg_poll_id="anon_poll_2")
    polls.register_poll_instance(conn, poll_id, chat_id=103, message_id=6003, tg_poll_id="anon_poll_3")

    # Simulate Telegram Poll update on 3 private chat instances
    polls.record_poll_state_update(conn, "anon_poll_1", [1, 0])
    polls.record_poll_state_update(conn, "anon_poll_2", [1, 0])
    polls.record_poll_state_update(conn, "anon_poll_3", [0, 1])

    results = polls.get_poll_results(conn, poll_id)
    assert results["total_voters"] == 3
    assert results["options"][0]["count"] == 2
    assert results["options"][1]["count"] == 1


@pytest.mark.asyncio
async def test_expired_poll_auto_closes(conn, make_user):
    make_user(101, "Іванов Іван")
    past_str = (datetime.now(UK_TZ) - timedelta(minutes=5)).isoformat()
    poll_id = polls.create_poll(
        conn,
        actor_id=100,
        question="Швидке опитування з таймером",
        options=["Варіант А", "Варіант Б"],
        is_anonymous=False,
        target="private",
        closes_at=past_str,
    )

    bot = MagicMock()
    bot.stop_poll = AsyncMock(return_value=None)
    bot.send_message = AsyncMock()

    closed_count = await polls.check_expired_polls(bot, conn)
    assert closed_count == 1

    poll = polls.get_poll(conn, poll_id)
    assert poll["status"] == "closed"
    assert bot.send_message.called


def test_new_grouped_keyboards(conn):
    student_kb = get_reply_menu(conn, 999)
    student_texts = [btn.text for row in student_kb.keyboard for btn in row]
    assert student_texts == ['👥 Черги', '📅 Розклад', '📖 Електронний журнал', '➕ Ще']
    from queue_bot.handlers.common import get_student_more_menu
    more_texts = [b.text for r in get_student_more_menu().keyboard for b in r]
    assert more_texts == ['👥 Моя підгрупа', '❓ Допомога', '🐞 Повідомити про баг', '🏠 Головне меню']
    assert '⚡ Адмін-панель' in [b.text for r in get_reply_menu(conn, 100).keyboard for b in r]
    # Адмінські функції (опитування, заміни) не повинні бути в меню студента:
    assert "🗳 Опитування" not in student_texts
    assert "🔄 Заміни" not in student_texts

    admin_kb = get_admin_reply_menu()
    admin_rows = [[btn.text for btn in row] for row in admin_kb.keyboard]
    assert admin_rows == [
        ['📋 Черги', '📅 Розклад і заміни'],
        ['📖 Електронний журнал', '👥 Список групи'],
        ['🗳 Опитування', '⚙️ Налаштування'],
        ['🏠 Головне меню'],
    ]
    non_owner_rows = [[btn.text for btn in row] for row in get_admin_reply_menu(is_owner=False).keyboard]
    assert non_owner_rows == admin_rows[:2] + [['🗳 Опитування', '🏠 Головне меню']]

    polls_kb = get_admin_polls_menu()
    polls_texts = [btn.text for row in polls_kb.keyboard for btn in row]
    assert "➕ Створити опитування" in polls_texts
    assert "📡 Активні опитування" in polls_texts
    assert "📦 Історія опитувань" in polls_texts

    assert all('📊 Звіти та статистика' not in row for row in admin_rows)


@pytest.mark.asyncio
async def test_bug_reports_flow(conn, make_user):
    from queue_bot.services import bugs

    make_user(301, "Сидоренко Ілля")
    rep_id = bugs.create_bug_report(
        conn,
        telegram_id=301,
        text="Не відкривається черга на МН після натискання кнопки",
        username="illya_s",
    )
    assert rep_id > 0

    open_list = bugs.list_bug_reports(conn, status="open")
    assert len(open_list) == 1
    assert open_list[0]["user_name"] == "Сидоренко Ілля"

    bot = MagicMock()
    bot.send_message = AsyncMock()
    await bugs.notify_admins_new_bug(bot, conn, rep_id)
    assert bot.send_message.called

    bugs.resolve_bug_report(conn, rep_id, admin_reply="Виправлено, спробуйте ще раз!")
    resolved = bugs.get_bug_report(conn, rep_id)
    assert resolved["status"] == "resolved"
    assert resolved["admin_reply"] == "Виправлено, спробуйте ще раз!"


def test_poll_results_chart_produces_valid_png(conn):
    pytest.importorskip("PIL")
    from queue_bot.services import charts

    poll_id = polls.create_poll(conn, 100, "Тестове опитування для графіка?", ["Так", "Ні"], is_anonymous=False)
    poll_data = polls.get_poll_results(conn, poll_id)
    png_poll = charts.generate_poll_results_chart_png(poll_data)
    assert png_poll.startswith(b"\x89PNG")
