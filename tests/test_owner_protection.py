"""Власник із OWNER_ID не може втратити доступ через дії інших або помилкові дані."""
import pytest

from queue_bot import config
from queue_bot.services import admins, restrictions, users
from queue_bot.services.errors import BotError, PermissionDenied


@pytest.fixture
def owner(monkeypatch, conn, make_user):
    monkeypatch.setattr(config, 'OWNER_ID', 500)
    make_user(500, 'Власник Бота')
    return 500


def test_owner_comes_only_from_server_configuration(conn, owner):
    # 100 — найстаріший адміністратор, але це не робить його власником.
    assert admins.is_owner(conn, 500)
    assert not admins.is_owner(conn, 100)
    with pytest.raises(PermissionDenied):
        admins.require_owner(conn, 100)


def test_startup_restores_owner_rights_and_access(conn, owner):
    conn.execute('UPDATE users SET is_blocked = TRUE WHERE telegram_id = 500')
    admins.ensure_owner(conn)
    admins.ensure_owner(conn)
    user = users.get_user(conn, 500)
    assert admins.is_admin(conn, 500)
    assert not user['is_blocked']
    assert conn.execute("SELECT COUNT(*) FROM admin_log WHERE action = 'restore_owner'").fetchone()[0] == 1


def test_blocked_flag_never_locks_the_owner_out(conn, owner):
    conn.execute('UPDATE users SET is_blocked = TRUE WHERE telegram_id = 500')
    assert restrictions.restriction_message(conn, 500) is None


def test_admin_cannot_block_delete_or_demote_the_owner(conn, owner):
    user = users.get_user(conn, 500)
    with pytest.raises(BotError):
        restrictions.set_restriction(conn, 100, user['id'])
    with pytest.raises(BotError):
        users.admin_delete_user(conn, 100, user['id'])
    admins.ensure_owner(conn)
    with pytest.raises(PermissionDenied):
        admins.remove_admin(conn, 100, 500)
    with pytest.raises(BotError, match='власника'):
        admins.remove_admin(conn, 500, 500)
    assert admins.is_admin(conn, 500)


def test_only_the_owner_manages_administrators(conn, owner):
    admins.ensure_owner(conn)
    with pytest.raises(PermissionDenied):
        admins.add_admin(conn, 100, 700)
    admins.add_admin(conn, 500, 700)
    admins.remove_admin(conn, 500, 100)
    assert not admins.is_admin(conn, 100)
