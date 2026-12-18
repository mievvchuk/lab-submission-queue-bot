from unittest.mock import AsyncMock, MagicMock
import pytest

from queue_bot import application, config


@pytest.mark.asyncio
async def test_lifecycle_closes_resources_without_external_calls(monkeypatch):
    monkeypatch.setattr(config, 'validate_runtime', lambda: None)
    monkeypatch.setattr(config, 'get_bot_token', lambda: 'offline-token')
    runner = MagicMock(cleanup=AsyncMock())
    from queue_bot.mini_app.api import CONTEXT
    runner.app = {CONTEXT: {'ready': False}}
    conn = MagicMock()
    bot = MagicMock()
    bot.session.close = AsyncMock()
    async def drain_http():
        assert runner.app[CONTEXT]['ready'] is False
        assert not conn.close.called
        assert not bot.session.close.called
    runner.cleanup.side_effect = drain_http
    dp = MagicMock(start_polling=AsyncMock())
    monkeypatch.setattr(application, 'run_web_server', AsyncMock(return_value=runner))
    monkeypatch.setattr(application, 'connect', lambda target: conn)
    monkeypatch.setattr(application, 'init_admins', lambda *args: None)
    monkeypatch.setattr('queue_bot.services.catalog_settings.initialize', lambda conn: None)
    monkeypatch.setattr(application, 'load_subjects', lambda *args, **kwargs: [])
    monkeypatch.setattr(application, 'create_dispatcher', lambda *args: dp)
    monkeypatch.setattr(application, 'Bot', lambda *args, **kwargs: bot)
    from queue_bot.services import updates, schedule_notifier, polls
    monkeypatch.setattr(updates, 'check_and_broadcast_updates', AsyncMock())
    monkeypatch.setattr(schedule_notifier, 'start_schedule_notifier', AsyncMock())
    monkeypatch.setattr(polls, 'start_polls_watcher', AsyncMock())
    await application.main()
    dp.start_polling.assert_awaited_once_with(bot, close_bot_session=False)
    bot.session.close.assert_awaited_once()
    runner.cleanup.assert_awaited_once()
    conn.close.assert_called_once()


def test_catalog_settings_follow_database_and_clear_on_empty_database(conn, new_db_url):
    import json
    from queue_bot.services import catalog_settings, lab_catalog, recognition, subgroups

    data = {
        "labs": {"91": {"labs": [{"number": 1, "max_minutes": 20}]}},
        "teachers": {"sample": "Sample Instructor"},
        "subgroups": {"91": {"22": 2}},
    }
    session = {"subject_id": 91, "teacher_id": 22}
    conn.execute("INSERT INTO bot_state (key, value) VALUES (?, ?)",
                 ("catalog_settings_v1", json.dumps(data)))
    catalog_settings.initialize(conn)
    assert recognition.expand_teacher("Sample") == "Sample Instructor"
    assert subgroups.queue_subgroup(session) == 2
    assert lab_catalog.labs_for_session(session)[0]["max_minutes"] == 20
    assert not conn.execute("SELECT 1 FROM bot_state WHERE key = 'catalog_settings_v1'").fetchone()
    catalog_settings.initialize(conn)
    assert subgroups.queue_subgroup(session) == 2
    from queue_bot.storage.database import connect
    empty = connect(new_db_url())
    try:
        catalog_settings.initialize(empty)
    finally:
        empty.close()
    assert recognition.expand_teacher("Sample") == "Sample"
    assert subgroups.queue_subgroup(session) is None
    assert lab_catalog.labs_for_session(session) == ()


def test_startup_ignores_local_catalogs(tmp_path, monkeypatch, conn):
    from queue_bot.services import subjects, schedule
    monkeypatch.chdir(tmp_path)
    for name in ('subjects', 'lab_catalog', 'schedule', 'coursework_priority'):
        (tmp_path / (name + '.json')).write_text('invalid')
    assert subjects.load_subjects(conn) == []
    assert not any(schedule.load_schedule_data().values())
    catalog = []
    subjects.add_new_subject(conn, catalog, 'Sample', 'Instructor')
    subjects.rename_subject(conn, catalog, catalog[0]['id'], 'Renamed')
    assert subjects.load_subjects(conn)[0]['name'] == 'Renamed'
    assert (tmp_path / 'subjects.json').read_text() == 'invalid'


@pytest.mark.parametrize('key,value', [('OWNER_ID', 0), ('NOTIFICATION_TIME', '24:90'), ('TIMEZONE', 'Invalid/Zone'), ('RECOGNITION_PROVIDER', 'unknown')])
def test_invalid_runtime_config_fails_before_side_effects(monkeypatch, key, value):
    monkeypatch.setattr(config, 'DATABASE_URL', ':memory:')
    monkeypatch.setenv('BOT_TOKEN', 'offline-token')
    monkeypatch.setattr(config, 'OWNER_ID', 100)
    monkeypatch.setattr(config, key, value)
    with pytest.raises(RuntimeError):
        config.validate_runtime()


def test_blank_initial_admins_use_configured_owner(monkeypatch):
    monkeypatch.setattr(config, 'OWNER_ID', 123)
    monkeypatch.setenv('INITIAL_ADMIN_IDS', '')
    assert config.get_initial_admin_ids() == [123]
