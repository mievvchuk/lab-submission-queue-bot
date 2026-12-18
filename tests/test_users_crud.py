import pytest

from queue_bot.services import admins, users
from queue_bot.services.errors import BotError

ADMIN_ID = 100
NON_ADMIN_ID = 999


def test_edit_user_full_name(conn):
    user = users.admin_create_placeholder(conn, ADMIN_ID, "Данилюк Ігор")
    user_id = user["id"]
    original_tg_id = user["telegram_id"]

    updated = users.admin_update_full_name(conn, ADMIN_ID, user_id, "Данилюк Богдан")
    assert updated["full_name"] == "Данилюк Богдан"
    assert updated["telegram_id"] == original_tg_id

    users.admin_create_placeholder(conn, ADMIN_ID, "Кравчук Сергій")
    with pytest.raises(BotError) as exc:
        users.admin_update_full_name(conn, ADMIN_ID, user_id, "Кравчук Сергій")
    assert "уже існує" in str(exc.value)


def test_delete_admin_prohibited(conn):
    user = users.register_user(conn, 222333, "Адміненко Петро")
    admins.add_admin(conn, ADMIN_ID, 222333)

    with pytest.raises(BotError) as exc:
        users.admin_delete_user(conn, ADMIN_ID, user["id"])
    assert "адміністратора" in str(exc.value)
