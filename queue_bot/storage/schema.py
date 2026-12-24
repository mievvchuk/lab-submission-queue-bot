"""Схема бази PostgreSQL (Supabase) — єдине джерело правди для таблиць бота.

SCHEMA створює таблиці, яких ще немає, і переносить старі оцінки журналу в сітку.
UPGRADES доводять до поточного вигляду бази, розгорнуті раніше: кожна інструкція
ідемпотентна (IF NOT EXISTS), тож обидві частини виконуються при кожному запуску.
"""

SCHEMA = """
CREATE TABLE IF NOT EXISTS browser_sessions (
    token_hash TEXT PRIMARY KEY,
    uid BIGINT NOT NULL,
    csrf TEXT NOT NULL,
    expires BIGINT NOT NULL
);
CREATE INDEX IF NOT EXISTS ix_browser_sessions_expires ON browser_sessions(expires);

CREATE TABLE IF NOT EXISTS working_saturdays (
    date TEXT PRIMARY KEY,
    replaces_day TEXT NOT NULL,
    week_type TEXT,
    description TEXT,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS replacements (
    id SERIAL PRIMARY KEY,
    date TEXT NOT NULL,
    group_name TEXT NOT NULL,
    lesson_number INTEGER NOT NULL,
    old_subject TEXT,
    new_subject TEXT NOT NULL,
    teacher TEXT,
    room TEXT,
    is_archived BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_replacements_unique
    ON replacements (date, group_name, lesson_number, new_subject);

CREATE TABLE IF NOT EXISTS bot_state (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS bot_updates (
    version TEXT PRIMARY KEY,
    description TEXT NOT NULL,
    sent_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS users (
    id SERIAL PRIMARY KEY,
    telegram_id BIGINT NOT NULL UNIQUE,
    full_name TEXT NOT NULL,
    is_blocked BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS admins (
    id SERIAL PRIMARY KEY,
    telegram_id BIGINT NOT NULL UNIQUE,
    added_by BIGINT,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS queue_sessions (
    id SERIAL PRIMARY KEY,
    subject_id INTEGER NOT NULL,
    teacher_id INTEGER NOT NULL,
    lesson_title TEXT NOT NULL DEFAULT '',
    queue_type TEXT NOT NULL DEFAULT 'lesson',
    status TEXT NOT NULL DEFAULT 'open'
        CHECK (status IN ('open', 'paused', 'closed', 'archived')),
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    closed_at TIMESTAMP WITH TIME ZONE
);

CREATE TABLE IF NOT EXISTS queue_entries (
    id SERIAL PRIMARY KEY,
    session_id INTEGER NOT NULL REFERENCES queue_sessions(id),
    user_id INTEGER REFERENCES users(id),
    position INTEGER,
    status TEXT NOT NULL DEFAULT 'active'
        CHECK (status IN ('active', 'completed', 'left', 'removed', 'transferred')),
    ready_to_swap BOOLEAN NOT NULL DEFAULT FALSE,
    swap_wish TEXT DEFAULT NULL,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    completed_at TIMESTAMP WITH TIME ZONE
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_active_user_in_session
    ON queue_entries (session_id, user_id)
    WHERE status = 'active' AND user_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS ux_active_position
    ON queue_entries (session_id, position)
    WHERE status = 'active';

CREATE TABLE IF NOT EXISTS admin_log (
    id SERIAL PRIMARY KEY,
    admin_telegram_id BIGINT NOT NULL,
    action TEXT NOT NULL,
    details TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS polls (
    id SERIAL PRIMARY KEY,
    question TEXT NOT NULL,
    options_json TEXT NOT NULL,
    is_anonymous BOOLEAN NOT NULL DEFAULT TRUE,
    allows_multiple BOOLEAN NOT NULL DEFAULT FALSE,
    target TEXT NOT NULL DEFAULT 'private',
    status TEXT NOT NULL DEFAULT 'active',
    created_by BIGINT NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    closes_at TEXT DEFAULT NULL,
    closed_at TIMESTAMP WITH TIME ZONE DEFAULT NULL
);
CREATE TABLE IF NOT EXISTS poll_instances (
    id SERIAL PRIMARY KEY,
    poll_id INTEGER NOT NULL REFERENCES polls(id),
    chat_id BIGINT NOT NULL,
    message_id BIGINT NOT NULL,
    tg_poll_id TEXT NOT NULL,
    options_counts_json TEXT DEFAULT NULL
);
CREATE TABLE IF NOT EXISTS poll_votes (
    id SERIAL PRIMARY KEY,
    poll_id INTEGER NOT NULL REFERENCES polls(id),
    voter_telegram_id BIGINT NOT NULL,
    voter_name TEXT NOT NULL DEFAULT '',
    option_index INTEGER NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS bug_reports (
    id SERIAL PRIMARY KEY,
    user_telegram_id BIGINT NOT NULL,
    user_name TEXT NOT NULL DEFAULT '',
    username TEXT DEFAULT NULL,
    text TEXT NOT NULL,
    photo_file_id TEXT DEFAULT NULL,
    status TEXT NOT NULL DEFAULT 'open',
    admin_reply TEXT DEFAULT NULL,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS swap_requests (
    id SERIAL PRIMARY KEY,
    token TEXT NOT NULL UNIQUE,
    session_id INTEGER NOT NULL REFERENCES queue_sessions(id),
    sender_entry_id INTEGER NOT NULL REFERENCES queue_entries(id) ON DELETE CASCADE,
    target_entry_id INTEGER NOT NULL REFERENCES queue_entries(id) ON DELETE CASCADE,
    sender_user_id INTEGER NOT NULL REFERENCES users(id),
    target_user_id INTEGER NOT NULL REFERENCES users(id),
    sender_revision INTEGER NOT NULL,
    target_revision INTEGER NOT NULL,
    sender_position INTEGER NOT NULL,
    target_position INTEGER NOT NULL,
    pair_left INTEGER NOT NULL,
    pair_right INTEGER NOT NULL,
    expires_at TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'accepted', 'declined', 'expired', 'cancelled'))
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_pending_swap_pair ON swap_requests(session_id, pair_left, pair_right)
    WHERE status = 'pending';


CREATE TABLE IF NOT EXISTS lesson_runs (
    id SERIAL PRIMARY KEY,
    session_id INTEGER NOT NULL REFERENCES queue_sessions(id),
    active INTEGER NOT NULL DEFAULT 1,
    started_at BIGINT NOT NULL,
    ends_at BIGINT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_active_lesson_run ON lesson_runs(session_id) WHERE active = 1;
CREATE TABLE IF NOT EXISTS lesson_attendance (
    id SERIAL PRIMARY KEY,
    run_id INTEGER NOT NULL REFERENCES lesson_runs(id),
    entry_id INTEGER NOT NULL REFERENCES queue_entries(id) ON DELETE CASCADE,
    user_id INTEGER NOT NULL REFERENCES users(id),
    state TEXT NOT NULL DEFAULT 'pending',
    token TEXT NOT NULL UNIQUE,
    revision INTEGER NOT NULL DEFAULT 0,
    deadline BIGINT,
    warned INTEGER NOT NULL DEFAULT 0,
    UNIQUE(run_id, entry_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_one_lesson_turn ON lesson_attendance(run_id)
    WHERE state IN ('called', 'serving');
CREATE TABLE IF NOT EXISTS lesson_messages (
    id SERIAL PRIMARY KEY,
    attendance_id INTEGER NOT NULL REFERENCES lesson_attendance(id) ON DELETE CASCADE,
    revision INTEGER NOT NULL,
    kind TEXT NOT NULL,
    sent INTEGER NOT NULL DEFAULT 0,
    retry_at BIGINT NOT NULL DEFAULT 0,
    attempts INTEGER NOT NULL DEFAULT 0,
    UNIQUE(attendance_id, revision, kind)
);

CREATE TABLE IF NOT EXISTS journal_records (
    id SERIAL PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES users(id),
    period TEXT NOT NULL,
    subject_key TEXT NOT NULL,
    subject_name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK(kind IN ('lab', 'attestation')),
    number INTEGER NOT NULL CHECK(number BETWEEN 1 AND 100),
    grade DOUBLE PRECISION NOT NULL CHECK(grade BETWEEN 0 AND 5),
    note TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending', 'approved', 'rejected')),
    review_note TEXT NOT NULL DEFAULT '',
    reviewed_by BIGINT,
    revision INTEGER NOT NULL DEFAULT 0,
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(user_id, period, subject_key, kind, number)
);
CREATE INDEX IF NOT EXISTS ix_journal_period ON journal_records(period, user_id, status);
CREATE TABLE IF NOT EXISTS journal_events (
    id SERIAL PRIMARY KEY,
    record_id INTEGER NOT NULL REFERENCES journal_records(id),
    actor_id BIGINT NOT NULL,
    action TEXT NOT NULL,
    snapshot TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS journal_dates (
    id SERIAL PRIMARY KEY,
    period TEXT NOT NULL,
    subject_key TEXT NOT NULL,
    number INTEGER NOT NULL CHECK(number BETWEEN 1 AND 100),
    due_date TEXT,
    updated_by BIGINT NOT NULL,
    UNIQUE(period, subject_key, number)
);

CREATE TABLE IF NOT EXISTS journal_cells (
    id TEXT PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES users(id),
    period TEXT NOT NULL,
    subject_key TEXT NOT NULL,
    subject_name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK(kind IN ('lab', 'attestation')),
    number INTEGER NOT NULL CHECK(number BETWEEN 1 AND 100),
    part INTEGER NOT NULL DEFAULT 1 CHECK(part BETWEEN 1 AND 5),
    grade DOUBLE PRECISION NOT NULL CHECK(grade BETWEEN 0 AND 5),
    note TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending', 'approved', 'rejected')),
    review_note TEXT NOT NULL DEFAULT '',
    reviewed_by BIGINT,
    revision INTEGER NOT NULL DEFAULT 0,
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at TEXT,
    UNIQUE(user_id, period, subject_key, kind, number, part)
);
CREATE INDEX IF NOT EXISTS ix_journal_cells_period ON journal_cells(period, user_id, status);
CREATE TABLE IF NOT EXISTS journal_controls (
    period TEXT NOT NULL,
    subject_key TEXT NOT NULL,
    control TEXT NOT NULL CHECK (control IN ('exam', 'credit')),
    updated_by BIGINT NOT NULL,
    PRIMARY KEY (period, subject_key)
);
CREATE TABLE IF NOT EXISTS journal_cell_events (
    id TEXT PRIMARY KEY,
    record_id TEXT NOT NULL REFERENCES journal_cells(id),
    actor_id BIGINT NOT NULL,
    action TEXT NOT NULL,
    snapshot TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
ALTER TABLE journal_cells ADD COLUMN IF NOT EXISTS deleted_at TEXT;

INSERT INTO journal_cells(id, user_id, period, subject_key, subject_name, kind, number, part,
    grade, note, status, review_note, reviewed_by, revision, updated_at)
SELECT 'legacy:' || CAST(id AS TEXT), user_id, period, subject_key, subject_name, kind, number, 1,
    grade, note, status, review_note, reviewed_by, revision, updated_at FROM journal_records
WHERE 1 = 1 ON CONFLICT DO NOTHING;
INSERT INTO journal_cell_events(id, record_id, actor_id, action, snapshot, created_at)
SELECT 'legacy:' || CAST(id AS TEXT), 'legacy:' || CAST(record_id AS TEXT), actor_id,
    action, snapshot, created_at FROM journal_events
WHERE EXISTS (SELECT 1 FROM journal_cells c WHERE c.id = 'legacy:' || CAST(journal_events.record_id AS TEXT))
ON CONFLICT DO NOTHING;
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
CREATE TABLE IF NOT EXISTS schedule_lessons (
    id SERIAL PRIMARY KEY,
    day_key TEXT NOT NULL,
    week_type TEXT NOT NULL CHECK (week_type IN ('numerator', 'denominator')),
    pair INTEGER NOT NULL CHECK (pair > 0),
    position INTEGER NOT NULL,
    subject TEXT NOT NULL,
    teacher TEXT NOT NULL,
    room TEXT NOT NULL,
    lessons TEXT NOT NULL,
    start_time TEXT NOT NULL,
    end_time TEXT NOT NULL,
    note TEXT NOT NULL,
    UNIQUE (day_key, week_type, pair, position)
);
CREATE TABLE IF NOT EXISTS subject_pair_plans (
    subject_key TEXT PRIMARY KEY,
    subject_name TEXT NOT NULL,
    base_count INTEGER NOT NULL CHECK (base_count >= 0),
    end_date TEXT NOT NULL,
    saved_at BIGINT NOT NULL,
    completed_at BIGINT
);
CREATE TABLE IF NOT EXISTS schedule_teachers (
    lesson_id INTEGER NOT NULL REFERENCES schedule_lessons(id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    name TEXT NOT NULL,
    room TEXT,
    PRIMARY KEY (lesson_id, position)
);
"""

UPGRADES = [
    'ALTER TABLE subject_pair_plans ADD COLUMN IF NOT EXISTS completed_at BIGINT;',
    'ALTER TABLE lesson_attendance ADD COLUMN IF NOT EXISTS turn_due BIGINT;',
    'ALTER TABLE users ADD COLUMN IF NOT EXISTS deleted_at TEXT;',
    'ALTER TABLE working_saturdays ADD COLUMN IF NOT EXISTS pairs_count INTEGER;',
    'ALTER TABLE users ADD COLUMN IF NOT EXISTS subgroup INTEGER CHECK (subgroup IN (1, 2));',
    'ALTER TABLE users ADD COLUMN IF NOT EXISTS subgroup_prompted INTEGER NOT NULL DEFAULT 0;',
    'ALTER TABLE users ADD COLUMN IF NOT EXISTS is_blocked BOOLEAN NOT NULL DEFAULT FALSE;',
    'ALTER TABLE users ADD COLUMN IF NOT EXISTS banned_until TEXT DEFAULT NULL;',
    'ALTER TABLE queue_entries ADD COLUMN IF NOT EXISTS lab_count INTEGER DEFAULT NULL CHECK (lab_count IS NULL OR lab_count BETWEEN 1 AND 20);',
    'ALTER TABLE queue_entries ADD COLUMN IF NOT EXISTS planned_minutes INTEGER DEFAULT NULL CHECK (planned_minutes IS NULL OR planned_minutes >= 5);',
    'ALTER TABLE queue_entries ADD COLUMN IF NOT EXISTS labs_passed INTEGER NOT NULL DEFAULT 0 CHECK (labs_passed >= 0);',
    'ALTER TABLE queue_entries ADD COLUMN IF NOT EXISTS selected_labs TEXT DEFAULT NULL;',
    "ALTER TABLE queue_entries ADD COLUMN IF NOT EXISTS passed_labs TEXT NOT NULL DEFAULT '[]';",
    'ALTER TABLE queue_entries ADD COLUMN IF NOT EXISTS entry_revision INTEGER NOT NULL DEFAULT 0;',
    'ALTER TABLE queue_entries ADD COLUMN IF NOT EXISTS coursework_priority BOOLEAN NOT NULL DEFAULT FALSE;',
    "ALTER TABLE queue_sessions ADD COLUMN IF NOT EXISTS queue_type TEXT NOT NULL DEFAULT 'lesson';",
    'ALTER TABLE queue_entries ADD COLUMN IF NOT EXISTS ready_to_swap BOOLEAN NOT NULL DEFAULT FALSE;',
    'ALTER TABLE queue_entries ADD COLUMN IF NOT EXISTS swap_wish TEXT DEFAULT NULL;',
    'ALTER TABLE replacements ADD COLUMN IF NOT EXISTS is_archived BOOLEAN NOT NULL DEFAULT FALSE;',
    'ALTER TABLE replacements ADD COLUMN IF NOT EXISTS source_note TEXT;',
    'ALTER TABLE replacements ADD COLUMN IF NOT EXISTS exam_time TEXT;',
    # Посада адміністратора в групі; на права не впливає.
    'ALTER TABLE admins ADD COLUMN IF NOT EXISTS role TEXT;',
    # Налаштування студента. share_journal і таблиці journal_* лишилися від вилученого журналу: дані зберігаємо.
    'ALTER TABLE users ADD COLUMN IF NOT EXISTS notify_schedule BOOLEAN NOT NULL DEFAULT TRUE;',
    'ALTER TABLE users ADD COLUMN IF NOT EXISTS notify_swaps BOOLEAN NOT NULL DEFAULT TRUE;',
    'ALTER TABLE users ADD COLUMN IF NOT EXISTS notify_labs BOOLEAN NOT NULL DEFAULT FALSE;',
    'ALTER TABLE users ADD COLUMN IF NOT EXISTS share_journal BOOLEAN NOT NULL DEFAULT TRUE;',
    # Фактичні результати (семестр, екзамен, залік) зберігаються поруч з оцінками за роботи.
    """DO $$ BEGIN
        IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid = 'journal_cells'::regclass
                       AND conname = 'journal_cells_kind_check'
                       AND pg_get_constraintdef(oid) LIKE '%semester%') THEN
            ALTER TABLE journal_cells DROP CONSTRAINT IF EXISTS journal_cells_kind_check;
            ALTER TABLE journal_cells ADD CONSTRAINT journal_cells_kind_check
                CHECK (kind IN ('lab', 'attestation', 'semester', 'exam', 'credit'));
        END IF;
    END $$;""",
    'ALTER TABLE queue_sessions ADD COLUMN IF NOT EXISTS paused_at BIGINT;',
    "ALTER TABLE queue_sessions ADD COLUMN IF NOT EXISTS description TEXT NOT NULL DEFAULT '';",
    'ALTER TABLE queue_sessions ADD COLUMN IF NOT EXISTS capacity INTEGER CHECK (capacity BETWEEN 1 AND 100);',
    # Досі «closed» не обмежував запис, тому наявні такі черги один раз стають відкритими.
    """DO $$ BEGIN
        IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid = 'queue_sessions'::regclass
                       AND conname = 'queue_sessions_status_check'
                       AND pg_get_constraintdef(oid) LIKE '%paused%') THEN
            ALTER TABLE queue_sessions DROP CONSTRAINT IF EXISTS queue_sessions_status_check;
            UPDATE queue_sessions SET status = 'open' WHERE status = 'closed';
            ALTER TABLE queue_sessions ADD CONSTRAINT queue_sessions_status_check
                CHECK (status IN ('open', 'paused', 'closed', 'archived'));
        END IF;
    END $$;""",
    # Стара версія індексу не враховувала тип черги та призупинені черги. Перебудовуємо лише її, а не на кожному старті.
    """DO $$ BEGIN
        IF NOT EXISTS (SELECT 1 FROM pg_indexes WHERE indexname = 'ux_one_unfinished_session'
                       AND indexdef LIKE '%queue_type%' AND indexdef LIKE '%archived%') THEN
            DROP INDEX IF EXISTS ux_one_unfinished_session;
            CREATE UNIQUE INDEX ux_one_unfinished_session ON queue_sessions (subject_id, teacher_id, queue_type)
                WHERE status <> 'archived';
        END IF;
    END $$;""",
]
