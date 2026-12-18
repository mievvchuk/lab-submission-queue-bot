"""Тести працюють на тій самій базі, що й продакшн, — PostgreSQL.

TEST_DATABASE_URL має вказувати на окрему тестову базу з правом CREATE DATABASE.
Схема створюється один раз у шаблонній базі, а кожен тест отримує її свіжу копію.
"""
import os
import uuid

import psycopg
import pytest
from psycopg import sql
from psycopg.conninfo import make_conninfo

from queue_bot.storage import database as db
from queue_bot.services import admins, users

TEST_DATABASE_URL = os.getenv('TEST_DATABASE_URL', '')


def database_url(name: str) -> str:
    return make_conninfo(TEST_DATABASE_URL, dbname=name)


@pytest.fixture(scope='session')
def pg_admin():
    if not TEST_DATABASE_URL:
        pytest.fail('Set TEST_DATABASE_URL to a disposable PostgreSQL database, '
                    'e.g. postgresql://queue_test:local_ci_only@localhost:5432/queue_test')
    admin = psycopg.connect(TEST_DATABASE_URL, autocommit=True)
    yield admin
    admin.close()


@pytest.fixture(scope='session')
def pg_template(pg_admin):
    name = 'pi231_template_' + uuid.uuid4().hex[:12]
    pg_admin.execute(sql.SQL('CREATE DATABASE {}').format(sql.Identifier(name)))
    db.connect(database_url(name)).close()
    yield name
    pg_admin.execute(sql.SQL('DROP DATABASE {} WITH (FORCE)').format(sql.Identifier(name)))


@pytest.fixture
def new_db_url(pg_admin, pg_template):
    """Фабрика окремих баз (копій шаблону); усі видаляються після тесту."""
    created = []

    def make():
        name = 'pi231_test_' + uuid.uuid4().hex[:12]
        pg_admin.execute(sql.SQL('CREATE DATABASE {} TEMPLATE {}').format(sql.Identifier(name), sql.Identifier(pg_template)))
        created.append(name)
        return database_url(name)

    yield make
    for name in created:
        pg_admin.execute(sql.SQL('DROP DATABASE {} WITH (FORCE)').format(sql.Identifier(name)))


@pytest.fixture
def db_url(new_db_url):
    """Окрема база для одного тесту: копія шаблону зі створеною схемою."""
    return new_db_url()


def fail_admin_log(conn, action: str, message: str) -> None:
    """Імітує збій запису аудиту: вставка в admin_log з цією дією падає з повідомленням."""
    conn.execute(f"""CREATE FUNCTION fail_admin_log() RETURNS trigger LANGUAGE plpgsql AS $$
        BEGIN RAISE EXCEPTION '{message}'; END $$""")
    conn.execute(f"""CREATE TRIGGER fail_admin_log BEFORE INSERT ON admin_log
        FOR EACH ROW WHEN (NEW.action = '{action}') EXECUTE FUNCTION fail_admin_log()""")


@pytest.fixture
def conn(db_url):
    connection = db.connect(db_url)
    admins.init_admins(connection, [100])
    yield connection
    connection.close()


@pytest.fixture
def make_user(conn):
    def _make(telegram_id: int, name: str):
        users.register_user(conn, telegram_id, name)
        users.set_subgroup(conn, telegram_id, 1)
    return _make


@pytest.fixture(autouse=True)
def synthetic_settings(monkeypatch):
    from tests.sample_catalog import SETTINGS
    from queue_bot.services.catalog_settings import settings
    from copy import deepcopy
    for key, value in deepcopy(SETTINGS).items():
        monkeypatch.setitem(settings, key, value)
