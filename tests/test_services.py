import threading

import pytest

from queue_bot.storage import database as db
from queue_bot.services import admins, queues, users
from queue_bot.services.errors import BotError

ADMIN = 100


def names(conn, session_id):
    return [row["full_name"] for row in queues.get_entries(conn, session_id)]


def positions(conn, session_id):
    return [row["position"] for row in queues.get_entries(conn, session_id)]


@pytest.fixture
def session(conn):
    return queues.create_session(conn, ADMIN, 3, 4, "Лаб 1")


@pytest.fixture
def filled(conn, make_user, session):
    """Черга з 5 студентів: Петренко, Коваль, Шевченко, Бондар, Мельник."""
    for number, name in enumerate(
        ["Петренко Іван", "Коваль Андрій", "Шевченко Максим", "Бондар Дмитро", "Мельник Олег"], 1
    ):
        make_user(number, name)
        queues.join_queue(conn, number, session)
    return session


def entry_id(conn, session_id, position):
    return queues.get_entries(conn, session_id)[position - 1]["id"]


# 1. Реєстрація
def test_register_user(conn):
    user = users.register_user(conn, 1, "петренко іван")
    assert user["full_name"] == "Петренко Іван"
    assert users.get_user(conn, 1) is not None
    with pytest.raises(BotError):
        users.register_user(conn, 1, "Петренко Іван")


def test_register_rejects_bad_names(conn):
    for bad in ["Іван", "Іван123 Петренко", "А Б", "Один Два Три"]:
        with pytest.raises(BotError):
            users.register_user(conn, 1, bad)


# 2-3. Запис, захист від дубля


def test_duplicate_join_rejected(conn, make_user, session):
    make_user(1, "Петренко Іван")
    queues.join_queue(conn, 1, session)
    with pytest.raises(BotError):
        queues.join_queue(conn, 1, session)
    assert len(queues.get_entries(conn, session)) == 1


# 4. Закрита черга


# 5-7. Переміщення


def test_move_down(conn, filled):
    queues.move_down(conn, ADMIN, entry_id(conn, filled, 3))
    assert names(conn, filled)[3] == "Шевченко Максим"
    assert positions(conn, filled) == [1, 2, 3, 4, 5]


# 8. Видалення


# 9. Здача


# 10-12. Завершення заняття


# 13-15. Адміни


def test_initial_admins_only_when_empty(conn):
    admins.init_admins(conn, [555])
    assert not admins.is_admin(conn, 555)


# 16. Повторні й одночасні запити
def test_concurrent_joins_get_unique_positions(db_url, conn, make_user, session):
    for number in range(1, 9):
        make_user(number, f"Студент{'абвгдежз'[number - 1]} Тест")
    results, errors = [], []

    def join(telegram_id):
        own = None
        try:
            own = db.connect(db_url, init_schema=False)
            results.append(queues.join_queue(own, telegram_id, session)[0])
        except Exception as error:  # noqa: BLE001
            errors.append(error)
        finally:
            if own:
                own.close()

    threads = [threading.Thread(target=join, args=(n,)) for n in range(1, 9)]
    [t.start() for t in threads]
    [t.join() for t in threads]
    assert errors == []
    assert sorted(results) == list(range(1, 9))


def test_concurrent_double_click_joins_once(db_url, conn, make_user, session):
    make_user(1, "Петренко Іван")
    outcomes = []

    def join():
        own = db.connect(db_url)
        try:
            queues.join_queue(own, 1, session)
            outcomes.append("ok")
        except BotError:
            outcomes.append("rejected")
        finally:
            own.close()

    threads = [threading.Thread(target=join) for _ in range(5)]
    [t.start() for t in threads]
    [t.join() for t in threads]
    assert outcomes.count("ok") == 1
    assert len(queues.get_entries(conn, session)) == 1
