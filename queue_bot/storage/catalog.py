"""Catalog tables shared by SQLite and PostgreSQL. Values are always bound parameters."""

SCHEMA = """
CREATE TABLE IF NOT EXISTS catalog_subjects (
    id INTEGER PRIMARY KEY, name TEXT NOT NULL, ordinal INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS catalog_teachers (
    id INTEGER PRIMARY KEY, name TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS catalog_assignments (
    subject_id INTEGER NOT NULL REFERENCES catalog_subjects(id) ON DELETE CASCADE,
    teacher_id INTEGER NOT NULL REFERENCES catalog_teachers(id),
    ordinal INTEGER NOT NULL, PRIMARY KEY (subject_id, teacher_id)
);
CREATE TABLE IF NOT EXISTS catalog_requests (
    id TEXT PRIMARY KEY, user_telegram_id BIGINT NOT NULL, user_name TEXT NOT NULL,
    type TEXT NOT NULL, subject_id INTEGER, subject_name TEXT NOT NULL,
    teacher_name TEXT NOT NULL, status TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS catalog_labs (
    subject_id INTEGER NOT NULL, number INTEGER NOT NULL, title TEXT,
    min_minutes INTEGER, max_minutes INTEGER NOT NULL,
    PRIMARY KEY (subject_id, number)
);
CREATE TABLE IF NOT EXISTS catalog_mappings (
    kind TEXT NOT NULL, source TEXT NOT NULL, target TEXT NOT NULL, ordinal INTEGER NOT NULL,
    PRIMARY KEY (kind, source)
);
CREATE TABLE IF NOT EXISTS catalog_subgroups (
    subject_id INTEGER NOT NULL, teacher_id INTEGER NOT NULL,
    subgroup INTEGER NOT NULL CHECK (subgroup IN (1,2)), PRIMARY KEY (subject_id, teacher_id)
);
CREATE TABLE IF NOT EXISTS catalog_layouts (
    label TEXT PRIMARY KEY, first_count INTEGER NOT NULL, optional_part INTEGER,
    tests INTEGER, first_tests INTEGER, title TEXT
);
CREATE TABLE IF NOT EXISTS catalog_parts (
    label TEXT NOT NULL REFERENCES catalog_layouts(label) ON DELETE CASCADE,
    number INTEGER NOT NULL, parts INTEGER NOT NULL, PRIMARY KEY (label, number)
);
CREATE TABLE IF NOT EXISTS catalog_coursework (
    label TEXT PRIMARY KEY, parent_label TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS catalog_priority_window (
    id INTEGER PRIMARY KEY CHECK (id=1), starts TEXT NOT NULL, ends TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS catalog_priority_exclusions (
    ordinal INTEGER PRIMARY KEY, subject_id INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS catalog_supervisors (
    ordinal INTEGER PRIMARY KEY, teacher_id INTEGER NOT NULL, teacher TEXT
);
CREATE TABLE IF NOT EXISTS catalog_supervisees (
    supervisor INTEGER NOT NULL REFERENCES catalog_supervisors(ordinal) ON DELETE CASCADE,
    ordinal INTEGER NOT NULL, student TEXT NOT NULL, PRIMARY KEY (supervisor, ordinal)
);
"""

MAPPINGS = ('subjects', 'teachers', 'aliases', 'short', 'charts', 'shortcuts')
REQUEST_FIELDS = ('id', 'user_telegram_id', 'user_name', 'type', 'subject_id',
                  'subject_name', 'teacher_name', 'status')


def batch(conn, sql, rows):
    values = list(rows)
    if not values:
        return
    if hasattr(conn, 'raw'):
        with conn.raw.cursor() as cursor:
            cursor.executemany(sql.replace('?', '%s'), values)
    else:
        conn.executemany(sql, values)


def subjects(conn):
    result = {}
    for row in conn.execute("""
        SELECT s.id, s.name, t.id AS teacher_id, t.name AS teacher
        FROM catalog_subjects s JOIN catalog_assignments a ON a.subject_id=s.id
        JOIN catalog_teachers t ON t.id=a.teacher_id ORDER BY s.ordinal, a.ordinal
    """):
        item = result.setdefault(row['id'], dict(id=row['id'], name=row['name'], teachers=[]))
        item['teachers'].append(dict(id=row['teacher_id'], name=row['teacher']))
    return list(result.values())


def insert_subjects(conn, items):
    save_changes(conn, [], items)


def _rows(items):
    names = {s['id']: (s['name'], i) for i, s in enumerate(items)}
    teachers = {t['id']: t['name'] for s in items for t in s['teachers']}
    assignments = {(s['id'], t['id']): i for s in items for i, t in enumerate(s['teachers'])}
    return names, teachers, assignments


def save_changes(conn, previous, items):
    """Preserve unrelated rows and identifiers when changing a single assignment."""
    old_names, old_teachers, old_links = _rows(previous)
    names, teachers, links = _rows(items)
    batch(conn, 'DELETE FROM catalog_assignments WHERE subject_id=? AND teacher_id=?',
          old_links.keys() - links.keys())
    batch(conn, 'DELETE FROM catalog_subjects WHERE id=?', ((i,) for i in old_names.keys() - names.keys()))
    batch(conn, 'DELETE FROM catalog_teachers WHERE id=?', ((i,) for i in old_teachers.keys() - teachers.keys()))
    batch(conn, """INSERT INTO catalog_subjects(id,name,ordinal) VALUES (?,?,?)
          ON CONFLICT(id) DO UPDATE SET name=excluded.name, ordinal=excluded.ordinal""",
          ((i, *row) for i, row in names.items() if old_names.get(i) != row))
    batch(conn, """INSERT INTO catalog_teachers(id,name) VALUES (?,?)
          ON CONFLICT(id) DO UPDATE SET name=excluded.name""",
          ((i, name) for i, name in teachers.items() if old_teachers.get(i) != name))
    batch(conn, """INSERT INTO catalog_assignments(subject_id,teacher_id,ordinal) VALUES (?,?,?)
          ON CONFLICT(subject_id,teacher_id) DO UPDATE SET ordinal=excluded.ordinal""",
          ((*pair, n) for pair, n in links.items() if old_links.get(pair) != n))


def requests(conn):
    return {row['id']: dict(row) for row in conn.execute('SELECT * FROM catalog_requests')}


def insert_requests(conn, items):
    batch(conn, """INSERT INTO catalog_requests
        (id,user_telegram_id,user_name,type,subject_id,subject_name,teacher_name,status)
        VALUES (?,?,?,?,?,?,?,?)""", (tuple(item[k] for k in REQUEST_FIELDS) for item in items))


def save_labs(conn, items):
    batch(conn, """INSERT INTO catalog_labs(subject_id,number,title,min_minutes,max_minutes)
        VALUES (?,?,?,?,?) ON CONFLICT(subject_id,number) DO UPDATE SET
        title=excluded.title, min_minutes=excluded.min_minutes, max_minutes=excluded.max_minutes""",
        ((int(sid), lab['number'], lab.get('title'), lab.get('min_minutes'), lab['max_minutes'])
         for sid, lab in items))


def labs(conn, subject_id=None):
    sql = 'SELECT * FROM catalog_labs'
    params = ()
    if subject_id is not None:
        sql += ' WHERE subject_id=?'
        params = (subject_id,)
    for row in conn.execute(sql+' ORDER BY subject_id,number', params):
        yield str(row['subject_id']), {k: v for k, v in dict(row).items()
                                       if k != 'subject_id' and v is not None}


def read_settings(conn):
    data = {}
    for row in conn.execute('SELECT * FROM catalog_mappings ORDER BY ordinal'):
        kind = row['kind']
        if kind == 'extra':
            data.setdefault('extra', []).append(row['target'])
        else:
            data.setdefault(kind, {})[row['source']] = row['target']
    for row in conn.execute('SELECT * FROM catalog_subgroups'):
        group = data.setdefault('subgroups', {}).setdefault(str(row['subject_id']), {})
        group[str(row['teacher_id'])] = row['subgroup']
    for row in conn.execute('SELECT * FROM catalog_coursework'):
        data.update(coursework=row['label'], parent=row['parent_label'])
    for row in conn.execute('SELECT * FROM catalog_layouts'):
        layout = dict(first=row['first_count'], parts=[])
        for k in ('tests', 'first_tests', 'title'):
            if row[k] is not None:
                layout[k] = row[k]
        if row['optional_part'] is not None:
            layout['optional'] = bool(row['optional_part'])
        data.setdefault('structure', {})[row['label']] = layout
    for row in conn.execute('SELECT * FROM catalog_parts ORDER BY number'):
        data['structure'][row['label']]['parts'].append(row['parts'])
    for sid, lab in labs(conn):
        data.setdefault('labs', {}).setdefault(sid, {'labs': []})['labs'].append(lab)
    window = conn.execute('SELECT * FROM catalog_priority_window WHERE id=1').fetchone()
    if window:
        priority = {'from': window['starts'], 'to': window['ends'], 'supervisors': [],
                    'skip_subject_ids': [r['subject_id'] for r in conn.execute(
                        'SELECT subject_id FROM catalog_priority_exclusions ORDER BY ordinal')]}
        for row in conn.execute('SELECT * FROM catalog_supervisors ORDER BY ordinal'):
            item = dict(teacher_id=row['teacher_id'], students=[])
            if row['teacher'] is not None:
                item['teacher'] = row['teacher']
            priority['supervisors'].append(item)
        for row in conn.execute('SELECT * FROM catalog_supervisees ORDER BY supervisor,ordinal'):
            priority['supervisors'][row['supervisor']]['students'].append(row['student'])
        data['priority'] = priority
    return data
