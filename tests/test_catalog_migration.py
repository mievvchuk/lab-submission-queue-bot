import json
from copy import deepcopy

import pytest

from queue_bot.services import subjects, lab_catalog
from queue_bot.storage import catalog, catalog_migration
from tests.sample_catalog import SETTINGS, sample_catalog
from tests.test_postgres import pg_conn


def migrate_example(conn):
    original = sample_catalog()
    settings = deepcopy(SETTINGS)
    settings['priority']['supervisors'] = [
        {'teacher_id': 1, 'teacher': 'Example', 'students': ['Student B', 'Student A']}
    ]
    settings['priority']['skip_subject_ids'] = [3]
    request = dict(id='abc', user_telegram_id=5000000000, user_name='Test', type='add_subject',
                   subject_name='Example', subject_id=None, teacher_name='Test', status='pending')
    override = {'number': 1, 'title': 'Override', 'max_minutes': 25}
    for key, value in [('subjects_data', original), ('catalog_settings_v1', settings),
                       ('subject_requests', {'abc': request}), ('lab_definition:1:1', override),
                       ('unrelated', True)]:
        conn.execute('INSERT INTO bot_state(key,value) VALUES (?,?)', (key, json.dumps(value)))
    catalog_migration.migrate(conn)
    catalog_migration.migrate(conn)
    assert subjects.load_subjects(conn) == original
    assert subjects.get_subject_request(conn, 'abc') == request
    assert subjects.update_subject_request_status(conn, 'abc', 'approved')['status'] == 'approved'
    assert catalog.read_settings(conn)['priority'] == settings['priority']
    assert lab_catalog.labs_for_session({'subject_id': 1}, conn=conn)[0] == override
    for key in ('subjects_data', 'catalog_settings_v1', 'subject_requests', 'lab_definition:1:1'):
        assert not conn.execute('SELECT 1 FROM bot_state WHERE key=?', (key,)).fetchone()
    assert conn.execute("SELECT 1 FROM bot_state WHERE key='unrelated'").fetchone()
    subjects.rename_subject(conn, original, 1, 'Updated')
    assert subjects.load_subjects(conn) == original


def test_catalog_tables_round_trip(conn):
    migrate_example(conn)


def test_postgres_catalog(pg_conn):
    migrate_example(pg_conn)


def test_migration_rolls_back_on_incomplete_conversion(conn):
    conn.execute("INSERT INTO bot_state(key,value) VALUES ('subjects_data',?)",
                 (json.dumps(sample_catalog()),))
    conn.execute("INSERT INTO bot_state(key,value) VALUES ('catalog_settings_v1',?)",
                 (json.dumps({'unknown_field': 'unexpected'}),))
    with pytest.raises(ValueError, match='verification failed'):
        catalog_migration.migrate(conn)
    assert not catalog.subjects(conn)
    assert conn.execute("SELECT COUNT(*) FROM bot_state WHERE key IN ('subjects_data','catalog_settings_v1')").fetchone()[0] == 2


def test_failed_save_preserves_memory_and_database(conn, monkeypatch):
    items = sample_catalog()
    catalog.insert_subjects(conn, items)
    def fail(*args):
        raise RuntimeError('offline')
    monkeypatch.setattr(catalog, 'save_changes', fail)
    with pytest.raises(RuntimeError, match='offline'):
        subjects.rename_subject(conn, items, 1, 'Changed')
    assert subjects.load_subjects(conn) == items == sample_catalog()
