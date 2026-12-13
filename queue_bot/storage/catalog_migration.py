"""One-time conversion of legacy bot_state records. Never read a catalog from disk."""
import json

from queue_bot.storage import catalog
from queue_bot.storage.database import transaction, PGConnectionWrapper


def _settings(conn, data):
    batch = catalog.batch
    mappings = [(kind, key, value, i) for kind in catalog.MAPPINGS
                for i, (key, value) in enumerate(data.get(kind, {}).items())]
    mappings.extend(('extra', str(i), name, i) for i, name in enumerate(data.get('extra', [])))
    batch(conn, 'INSERT INTO catalog_mappings(kind,source,target,ordinal) VALUES (?,?,?,?)', mappings)
    batch(conn, 'INSERT INTO catalog_subgroups(subject_id,teacher_id,subgroup) VALUES (?,?,?)',
          ((int(sid), int(tid), n) for sid, teachers in data.get('subgroups', {}).items()
           for tid, n in teachers.items()))
    if 'coursework' in data:
        conn.execute('INSERT INTO catalog_coursework(label,parent_label) VALUES (?,?)',
                     (data['coursework'], data['parent']))
    layouts = data.get('structure', {})
    batch(conn, """INSERT INTO catalog_layouts(label,first_count,optional_part,tests,first_tests,title)
          VALUES (?,?,?,?,?,?)""",
          ((label, item['first'], int(item['optional']) if 'optional' in item else None,
            item.get('tests'), item.get('first_tests'), item.get('title'))
           for label, item in layouts.items()))
    batch(conn, 'INSERT INTO catalog_parts(label,number,parts) VALUES (?,?,?)',
          ((label, i, count) for label, item in layouts.items()
           for i, count in enumerate(item['parts'], 1)))
    if 'priority' in data:
        priority = data['priority']
        conn.execute('INSERT INTO catalog_priority_window(id,starts,ends) VALUES (1,?,?)',
                     (priority['from'], priority['to']))
        batch(conn, 'INSERT INTO catalog_priority_exclusions(ordinal,subject_id) VALUES (?,?)',
              enumerate(priority.get('skip_subject_ids', [])))
        supervisors = priority['supervisors']
        batch(conn, 'INSERT INTO catalog_supervisors(ordinal,teacher_id,teacher) VALUES (?,?,?)',
              ((i, s['teacher_id'], s.get('teacher')) for i, s in enumerate(supervisors)))
        batch(conn, 'INSERT INTO catalog_supervisees(supervisor,ordinal,student) VALUES (?,?,?)',
              ((i, j, name) for i, s in enumerate(supervisors) for j, name in enumerate(s['students'])))


def migrate(conn):
    from queue_bot.services.lab_catalog import validate_catalog
    from queue_bot.services.subjects import validate_subjects

    with transaction(conn):
        query = """SELECT key,value FROM bot_state WHERE key IN
                   ('subjects_data','catalog_settings_v1','subject_requests')
                   OR key LIKE 'lab_definition:%'"""
        if isinstance(conn, PGConnectionWrapper):
            query += ' FOR UPDATE'
        rows = {r['key']: json.loads(r['value']) for r in conn.execute(query)}
        if not rows:
            return
        if catalog.subjects(conn) or catalog.requests(conn) or catalog.read_settings(conn):
            raise ValueError('Legacy and relational catalog records coexist. Review before migrating.')
        if 'subjects_data' in rows:
            items = rows['subjects_data']
            validate_subjects(items)
            catalog.insert_subjects(conn, items)
            if catalog.subjects(conn) != items:
                raise ValueError('Catalog migration verification failed')
        if 'subject_requests' in rows:
            requests = rows['subject_requests']
            catalog.insert_requests(conn, requests.values())
            if catalog.requests(conn) != requests:
                raise ValueError('Request migration verification failed')

        data = rows.get('catalog_settings_v1', {})
        _settings(conn, data)
        # Lab labels duplicate the catalog. Only the stable subject ID drives lab selection.
        labs = data.get('labs', {})
        for item in labs.values():
            item.pop('name', None)
        for key, lab in rows.items():
            if key.startswith('lab_definition:'):
                _, sid, number = key.split(':')
                if int(number) != lab['number']:
                    raise ValueError('Inconsistent lab number')
                group = labs.setdefault(sid, {'labs': []})
                group['labs'] = [v for v in group['labs'] if v['number'] != lab['number']] + [lab]
        for item in labs.values():
            item['labs'].sort(key=lambda v: v['number'])
        validate_catalog(labs)
        catalog.save_labs(conn, ((sid, lab) for sid, group in labs.items() for lab in group['labs']))
        if labs:
            data['labs'] = labs
        expected = {k: v for k, v in data.items() if v != {} and v != []}
        if catalog.read_settings(conn) != expected:
            raise ValueError('Catalog settings verification failed')
        catalog.batch(conn, 'DELETE FROM bot_state WHERE key=?', ((key,) for key in rows))
