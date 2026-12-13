import pytest

from queue_bot.storage import database as db
from queue_bot.services import admins, users


@pytest.fixture
def db_path(tmp_path):
    return str(tmp_path / "test.db")


@pytest.fixture
def conn(db_path):
    connection = db.connect(db_path)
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
