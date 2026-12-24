-- База попередньої версії бота: схема й кілька вигаданих рядків. Міграції мають зберегти їх без змін.
CREATE TABLE public.admin_log (
    id integer NOT NULL,
    admin_telegram_id bigint NOT NULL,
    action text NOT NULL,
    details text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);
CREATE SEQUENCE public.admin_log_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;
ALTER SEQUENCE public.admin_log_id_seq OWNED BY public.admin_log.id;
CREATE TABLE public.admins (
    id integer NOT NULL,
    telegram_id bigint NOT NULL,
    added_by bigint,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    role text
);
CREATE SEQUENCE public.admins_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;
ALTER SEQUENCE public.admins_id_seq OWNED BY public.admins.id;
CREATE TABLE public.bot_state (
    key text NOT NULL,
    value text NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE public.bot_updates (
    version text NOT NULL,
    description text NOT NULL,
    sent_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE public.browser_sessions (
    token_hash text NOT NULL,
    uid bigint NOT NULL,
    csrf text NOT NULL,
    expires bigint NOT NULL
);
CREATE TABLE public.bug_reports (
    id integer NOT NULL,
    user_telegram_id bigint NOT NULL,
    user_name text DEFAULT ''::text NOT NULL,
    username text,
    text text NOT NULL,
    photo_file_id text,
    status text DEFAULT 'open'::text NOT NULL,
    admin_reply text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);
CREATE SEQUENCE public.bug_reports_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;
ALTER SEQUENCE public.bug_reports_id_seq OWNED BY public.bug_reports.id;
CREATE TABLE public.catalog_assignments (
    subject_id integer NOT NULL,
    teacher_id integer NOT NULL,
    ordinal integer NOT NULL
);
CREATE TABLE public.catalog_coursework (
    label text NOT NULL,
    parent_label text NOT NULL
);
CREATE TABLE public.catalog_labs (
    subject_id integer NOT NULL,
    number integer NOT NULL,
    title text,
    min_minutes integer,
    max_minutes integer NOT NULL
);
CREATE TABLE public.catalog_layouts (
    label text NOT NULL,
    first_count integer NOT NULL,
    optional_part integer,
    tests integer,
    first_tests integer,
    title text
);
CREATE TABLE public.catalog_mappings (
    kind text NOT NULL,
    source text NOT NULL,
    target text NOT NULL,
    ordinal integer NOT NULL
);
CREATE TABLE public.catalog_parts (
    label text NOT NULL,
    number integer NOT NULL,
    parts integer NOT NULL
);
CREATE TABLE public.catalog_priority_exclusions (
    ordinal integer NOT NULL,
    subject_id integer NOT NULL
);
CREATE TABLE public.catalog_priority_window (
    id integer NOT NULL,
    starts text NOT NULL,
    ends text NOT NULL,
    CONSTRAINT catalog_priority_window_id_check CHECK ((id = 1))
);
CREATE TABLE public.catalog_requests (
    id text NOT NULL,
    user_telegram_id bigint NOT NULL,
    user_name text NOT NULL,
    type text NOT NULL,
    subject_id integer,
    subject_name text NOT NULL,
    teacher_name text NOT NULL,
    status text NOT NULL
);
CREATE TABLE public.catalog_subgroups (
    subject_id integer NOT NULL,
    teacher_id integer NOT NULL,
    subgroup integer NOT NULL,
    CONSTRAINT catalog_subgroups_subgroup_check CHECK ((subgroup = ANY (ARRAY[1, 2])))
);
CREATE TABLE public.catalog_subjects (
    id integer NOT NULL,
    name text NOT NULL,
    ordinal integer NOT NULL
);
CREATE TABLE public.catalog_supervisees (
    supervisor integer NOT NULL,
    ordinal integer NOT NULL,
    student text NOT NULL
);
CREATE TABLE public.catalog_supervisors (
    ordinal integer NOT NULL,
    teacher_id integer NOT NULL,
    teacher text
);
CREATE TABLE public.catalog_teachers (
    id integer NOT NULL,
    name text NOT NULL
);
CREATE TABLE public.journal_cell_events (
    id text NOT NULL,
    record_id text NOT NULL,
    actor_id bigint NOT NULL,
    action text NOT NULL,
    snapshot text NOT NULL,
    created_at text DEFAULT CURRENT_TIMESTAMP NOT NULL
);
CREATE TABLE public.journal_cells (
    id text NOT NULL,
    user_id integer NOT NULL,
    period text NOT NULL,
    subject_key text NOT NULL,
    subject_name text NOT NULL,
    kind text NOT NULL,
    number integer NOT NULL,
    part integer DEFAULT 1 NOT NULL,
    grade double precision NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    review_note text DEFAULT ''::text NOT NULL,
    reviewed_by bigint,
    revision integer DEFAULT 0 NOT NULL,
    updated_at text DEFAULT CURRENT_TIMESTAMP NOT NULL,
    deleted_at text,
    CONSTRAINT journal_cells_grade_check CHECK (((grade >= (0)::double precision) AND (grade <= (5)::double precision))),
    CONSTRAINT journal_cells_kind_check CHECK ((kind = ANY (ARRAY['lab'::text, 'attestation'::text, 'semester'::text, 'exam'::text, 'credit'::text]))),
    CONSTRAINT journal_cells_number_check CHECK (((number >= 1) AND (number <= 100))),
    CONSTRAINT journal_cells_part_check CHECK (((part >= 1) AND (part <= 5))),
    CONSTRAINT journal_cells_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'approved'::text, 'rejected'::text])))
);
CREATE TABLE public.journal_controls (
    period text NOT NULL,
    subject_key text NOT NULL,
    control text NOT NULL,
    updated_by bigint NOT NULL,
    CONSTRAINT journal_controls_control_check CHECK ((control = ANY (ARRAY['exam'::text, 'credit'::text])))
);
CREATE TABLE public.journal_dates (
    id integer NOT NULL,
    period text NOT NULL,
    subject_key text NOT NULL,
    number integer NOT NULL,
    due_date text,
    updated_by bigint NOT NULL,
    CONSTRAINT journal_dates_number_check CHECK (((number >= 1) AND (number <= 100)))
);
CREATE SEQUENCE public.journal_dates_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;
ALTER SEQUENCE public.journal_dates_id_seq OWNED BY public.journal_dates.id;
CREATE TABLE public.journal_events (
    id integer NOT NULL,
    record_id integer NOT NULL,
    actor_id bigint NOT NULL,
    action text NOT NULL,
    snapshot text NOT NULL,
    created_at text DEFAULT CURRENT_TIMESTAMP NOT NULL
);
CREATE SEQUENCE public.journal_events_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;
ALTER SEQUENCE public.journal_events_id_seq OWNED BY public.journal_events.id;
CREATE TABLE public.journal_records (
    id integer NOT NULL,
    user_id integer NOT NULL,
    period text NOT NULL,
    subject_key text NOT NULL,
    subject_name text NOT NULL,
    kind text NOT NULL,
    number integer NOT NULL,
    grade double precision NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    review_note text DEFAULT ''::text NOT NULL,
    reviewed_by bigint,
    revision integer DEFAULT 0 NOT NULL,
    updated_at text DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT journal_records_grade_check CHECK (((grade >= (0)::double precision) AND (grade <= (5)::double precision))),
    CONSTRAINT journal_records_kind_check CHECK ((kind = ANY (ARRAY['lab'::text, 'attestation'::text]))),
    CONSTRAINT journal_records_number_check CHECK (((number >= 1) AND (number <= 100))),
    CONSTRAINT journal_records_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'approved'::text, 'rejected'::text])))
);
CREATE SEQUENCE public.journal_records_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;
ALTER SEQUENCE public.journal_records_id_seq OWNED BY public.journal_records.id;
CREATE TABLE public.lesson_attendance (
    id integer NOT NULL,
    run_id integer NOT NULL,
    entry_id integer NOT NULL,
    user_id integer NOT NULL,
    state text DEFAULT 'pending'::text NOT NULL,
    token text NOT NULL,
    revision integer DEFAULT 0 NOT NULL,
    deadline bigint,
    warned integer DEFAULT 0 NOT NULL,
    turn_due bigint
);
CREATE SEQUENCE public.lesson_attendance_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;
ALTER SEQUENCE public.lesson_attendance_id_seq OWNED BY public.lesson_attendance.id;
CREATE TABLE public.lesson_messages (
    id integer NOT NULL,
    attendance_id integer NOT NULL,
    revision integer NOT NULL,
    kind text NOT NULL,
    sent integer DEFAULT 0 NOT NULL,
    retry_at bigint DEFAULT 0 NOT NULL,
    attempts integer DEFAULT 0 NOT NULL
);
CREATE SEQUENCE public.lesson_messages_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;
ALTER SEQUENCE public.lesson_messages_id_seq OWNED BY public.lesson_messages.id;
CREATE TABLE public.lesson_runs (
    id integer NOT NULL,
    session_id integer NOT NULL,
    active integer DEFAULT 1 NOT NULL,
    started_at bigint NOT NULL,
    ends_at bigint NOT NULL
);
CREATE SEQUENCE public.lesson_runs_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;
ALTER SEQUENCE public.lesson_runs_id_seq OWNED BY public.lesson_runs.id;
CREATE TABLE public.poll_instances (
    id integer NOT NULL,
    poll_id integer NOT NULL,
    chat_id bigint NOT NULL,
    message_id bigint NOT NULL,
    tg_poll_id text NOT NULL,
    options_counts_json text
);
CREATE SEQUENCE public.poll_instances_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;
ALTER SEQUENCE public.poll_instances_id_seq OWNED BY public.poll_instances.id;
CREATE TABLE public.poll_votes (
    id integer NOT NULL,
    poll_id integer NOT NULL,
    voter_telegram_id bigint NOT NULL,
    voter_name text DEFAULT ''::text NOT NULL,
    option_index integer NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);
CREATE SEQUENCE public.poll_votes_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;
ALTER SEQUENCE public.poll_votes_id_seq OWNED BY public.poll_votes.id;
CREATE TABLE public.polls (
    id integer NOT NULL,
    question text NOT NULL,
    options_json text NOT NULL,
    is_anonymous boolean DEFAULT true NOT NULL,
    allows_multiple boolean DEFAULT false NOT NULL,
    target text DEFAULT 'private'::text NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    created_by bigint NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    closes_at text,
    closed_at timestamp with time zone
);
CREATE SEQUENCE public.polls_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;
ALTER SEQUENCE public.polls_id_seq OWNED BY public.polls.id;
CREATE TABLE public.queue_entries (
    id integer NOT NULL,
    session_id integer NOT NULL,
    user_id integer,
    "position" integer,
    status text DEFAULT 'active'::text NOT NULL,
    ready_to_swap boolean DEFAULT false NOT NULL,
    swap_wish text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    completed_at timestamp with time zone,
    lab_count integer,
    planned_minutes integer,
    labs_passed integer DEFAULT 0 NOT NULL,
    selected_labs text,
    passed_labs text DEFAULT '[]'::text NOT NULL,
    entry_revision integer DEFAULT 0 NOT NULL,
    coursework_priority boolean DEFAULT false NOT NULL,
    CONSTRAINT queue_entries_lab_count_check CHECK (((lab_count IS NULL) OR ((lab_count >= 1) AND (lab_count <= 20)))),
    CONSTRAINT queue_entries_labs_passed_check CHECK ((labs_passed >= 0)),
    CONSTRAINT queue_entries_planned_minutes_check CHECK (((planned_minutes IS NULL) OR (planned_minutes >= 5))),
    CONSTRAINT queue_entries_status_check CHECK ((status = ANY (ARRAY['active'::text, 'completed'::text, 'left'::text, 'removed'::text, 'transferred'::text])))
);
CREATE SEQUENCE public.queue_entries_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;
ALTER SEQUENCE public.queue_entries_id_seq OWNED BY public.queue_entries.id;
CREATE TABLE public.queue_sessions (
    id integer NOT NULL,
    subject_id integer NOT NULL,
    teacher_id integer NOT NULL,
    lesson_title text DEFAULT ''::text NOT NULL,
    queue_type text DEFAULT 'lesson'::text NOT NULL,
    status text DEFAULT 'open'::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    closed_at timestamp with time zone,
    paused_at bigint,
    description text DEFAULT ''::text NOT NULL,
    capacity integer,
    CONSTRAINT queue_sessions_capacity_check CHECK (((capacity >= 1) AND (capacity <= 100))),
    CONSTRAINT queue_sessions_status_check CHECK ((status = ANY (ARRAY['open'::text, 'paused'::text, 'closed'::text, 'archived'::text])))
);
CREATE SEQUENCE public.queue_sessions_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;
ALTER SEQUENCE public.queue_sessions_id_seq OWNED BY public.queue_sessions.id;
CREATE TABLE public.replacements (
    id integer NOT NULL,
    date text NOT NULL,
    group_name text NOT NULL,
    lesson_number integer NOT NULL,
    old_subject text,
    new_subject text NOT NULL,
    teacher text,
    room text,
    is_archived boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    source_note text,
    exam_time text
);
CREATE SEQUENCE public.replacements_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;
ALTER SEQUENCE public.replacements_id_seq OWNED BY public.replacements.id;
CREATE TABLE public.schedule_lessons (
    id integer NOT NULL,
    day_key text NOT NULL,
    week_type text NOT NULL,
    pair integer NOT NULL,
    "position" integer NOT NULL,
    subject text NOT NULL,
    teacher text NOT NULL,
    room text NOT NULL,
    lessons text NOT NULL,
    start_time text NOT NULL,
    end_time text NOT NULL,
    note text NOT NULL,
    CONSTRAINT schedule_lessons_pair_check CHECK ((pair > 0)),
    CONSTRAINT schedule_lessons_week_type_check CHECK ((week_type = ANY (ARRAY['numerator'::text, 'denominator'::text])))
);
CREATE SEQUENCE public.schedule_lessons_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;
ALTER SEQUENCE public.schedule_lessons_id_seq OWNED BY public.schedule_lessons.id;
CREATE TABLE public.schedule_teachers (
    lesson_id integer NOT NULL,
    "position" integer NOT NULL,
    name text NOT NULL,
    room text
);
CREATE TABLE public.subject_pair_plans (
    subject_key text NOT NULL,
    subject_name text NOT NULL,
    base_count integer NOT NULL,
    end_date text NOT NULL,
    saved_at bigint NOT NULL,
    completed_at bigint,
    CONSTRAINT subject_pair_plans_base_count_check CHECK ((base_count >= 0))
);
CREATE TABLE public.swap_requests (
    id integer NOT NULL,
    token text NOT NULL,
    session_id integer NOT NULL,
    sender_entry_id integer NOT NULL,
    target_entry_id integer NOT NULL,
    sender_user_id integer NOT NULL,
    target_user_id integer NOT NULL,
    sender_revision integer NOT NULL,
    target_revision integer NOT NULL,
    sender_position integer NOT NULL,
    target_position integer NOT NULL,
    pair_left integer NOT NULL,
    pair_right integer NOT NULL,
    expires_at text NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    CONSTRAINT swap_requests_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'accepted'::text, 'declined'::text, 'expired'::text, 'cancelled'::text])))
);
CREATE SEQUENCE public.swap_requests_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;
ALTER SEQUENCE public.swap_requests_id_seq OWNED BY public.swap_requests.id;
CREATE TABLE public.users (
    id integer NOT NULL,
    telegram_id bigint NOT NULL,
    full_name text NOT NULL,
    is_blocked boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    deleted_at text,
    subgroup integer,
    subgroup_prompted integer DEFAULT 0 NOT NULL,
    banned_until text,
    notify_schedule boolean DEFAULT true NOT NULL,
    notify_swaps boolean DEFAULT true NOT NULL,
    notify_labs boolean DEFAULT false NOT NULL,
    share_journal boolean DEFAULT true NOT NULL,
    CONSTRAINT users_subgroup_check CHECK ((subgroup = ANY (ARRAY[1, 2])))
);
CREATE SEQUENCE public.users_id_seq
    AS integer
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;
ALTER SEQUENCE public.users_id_seq OWNED BY public.users.id;
CREATE TABLE public.working_saturdays (
    date text NOT NULL,
    replaces_day text NOT NULL,
    week_type text,
    description text,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP,
    pairs_count integer
);
ALTER TABLE ONLY public.admin_log ALTER COLUMN id SET DEFAULT nextval('public.admin_log_id_seq'::regclass);
ALTER TABLE ONLY public.admins ALTER COLUMN id SET DEFAULT nextval('public.admins_id_seq'::regclass);
ALTER TABLE ONLY public.bug_reports ALTER COLUMN id SET DEFAULT nextval('public.bug_reports_id_seq'::regclass);
ALTER TABLE ONLY public.journal_dates ALTER COLUMN id SET DEFAULT nextval('public.journal_dates_id_seq'::regclass);
ALTER TABLE ONLY public.journal_events ALTER COLUMN id SET DEFAULT nextval('public.journal_events_id_seq'::regclass);
ALTER TABLE ONLY public.journal_records ALTER COLUMN id SET DEFAULT nextval('public.journal_records_id_seq'::regclass);
ALTER TABLE ONLY public.lesson_attendance ALTER COLUMN id SET DEFAULT nextval('public.lesson_attendance_id_seq'::regclass);
ALTER TABLE ONLY public.lesson_messages ALTER COLUMN id SET DEFAULT nextval('public.lesson_messages_id_seq'::regclass);
ALTER TABLE ONLY public.lesson_runs ALTER COLUMN id SET DEFAULT nextval('public.lesson_runs_id_seq'::regclass);
ALTER TABLE ONLY public.poll_instances ALTER COLUMN id SET DEFAULT nextval('public.poll_instances_id_seq'::regclass);
ALTER TABLE ONLY public.poll_votes ALTER COLUMN id SET DEFAULT nextval('public.poll_votes_id_seq'::regclass);
ALTER TABLE ONLY public.polls ALTER COLUMN id SET DEFAULT nextval('public.polls_id_seq'::regclass);
ALTER TABLE ONLY public.queue_entries ALTER COLUMN id SET DEFAULT nextval('public.queue_entries_id_seq'::regclass);
ALTER TABLE ONLY public.queue_sessions ALTER COLUMN id SET DEFAULT nextval('public.queue_sessions_id_seq'::regclass);
ALTER TABLE ONLY public.replacements ALTER COLUMN id SET DEFAULT nextval('public.replacements_id_seq'::regclass);
ALTER TABLE ONLY public.schedule_lessons ALTER COLUMN id SET DEFAULT nextval('public.schedule_lessons_id_seq'::regclass);
ALTER TABLE ONLY public.swap_requests ALTER COLUMN id SET DEFAULT nextval('public.swap_requests_id_seq'::regclass);
ALTER TABLE ONLY public.users ALTER COLUMN id SET DEFAULT nextval('public.users_id_seq'::regclass);
INSERT INTO public.admins VALUES (1, 100, NULL, '2026-12-24 19:35:08.496339+00', NULL);
INSERT INTO public.catalog_assignments VALUES (1, 1, 0);
INSERT INTO public.catalog_assignments VALUES (1, 4, 1);
INSERT INTO public.catalog_assignments VALUES (2, 2, 0);
INSERT INTO public.catalog_assignments VALUES (2, 3, 1);
INSERT INTO public.catalog_assignments VALUES (3, 4, 0);
INSERT INTO public.catalog_assignments VALUES (4, 5, 0);
INSERT INTO public.catalog_assignments VALUES (5, 3, 0);
INSERT INTO public.catalog_assignments VALUES (5, 2, 1);
INSERT INTO public.catalog_assignments VALUES (6, 6, 0);
INSERT INTO public.catalog_assignments VALUES (7, 6, 0);
INSERT INTO public.catalog_assignments VALUES (7, 1, 1);
INSERT INTO public.catalog_assignments VALUES (7, 2, 2);
INSERT INTO public.catalog_assignments VALUES (7, 3, 3);
INSERT INTO public.catalog_assignments VALUES (7, 7, 4);
INSERT INTO public.catalog_subjects VALUES (1, 'Тестовий модуль Альфа', 0);
INSERT INTO public.catalog_subjects VALUES (2, 'Тестовий модуль Бета', 1);
INSERT INTO public.catalog_subjects VALUES (3, 'Тестовий модуль Гама', 2);
INSERT INTO public.catalog_subjects VALUES (4, 'Тестовий модуль Дельта', 3);
INSERT INTO public.catalog_subjects VALUES (5, 'Тестовий модуль Епсилон', 4);
INSERT INTO public.catalog_subjects VALUES (6, 'Тестовий модуль Дзета ПС', 5);
INSERT INTO public.catalog_subjects VALUES (7, 'Курсова робота з ТЕХ', 6);
INSERT INTO public.catalog_teachers VALUES (1, 'Макетний В.С.');
INSERT INTO public.catalog_teachers VALUES (4, 'Зразковий Д.С.');
INSERT INTO public.catalog_teachers VALUES (2, 'Умовний Є.С.');
INSERT INTO public.catalog_teachers VALUES (3, 'Тестовий С.В.');
INSERT INTO public.catalog_teachers VALUES (5, 'Демонстраційний С.О.');
INSERT INTO public.catalog_teachers VALUES (6, 'Навчальний В.О.');
INSERT INTO public.catalog_teachers VALUES (7, 'Вигаданий Д.В.');
INSERT INTO public.journal_cells VALUES ('legacy:1', 1, '2026-2027:1', 'x', 'X', 'lab', 1, 1, 4.5, '', 'pending', '', NULL, 0, '2026-12-24 19:35:11.049112+00', NULL);
INSERT INTO public.queue_entries VALUES (1, 1, NULL, 1, 'active', false, NULL, '2026-12-24 19:35:11.030396+00', NULL, NULL, NULL, 0, NULL, '[]', 0, false);
INSERT INTO public.queue_entries VALUES (2, 1, NULL, 2, 'active', false, NULL, '2026-12-24 19:35:11.030396+00', NULL, NULL, NULL, 0, NULL, '[]', 0, false);
INSERT INTO public.queue_entries VALUES (3, 1, 2, 3, 'active', false, NULL, '2026-12-24 19:35:11.030396+00', NULL, 2, 20, 0, NULL, '[]', 1, false);
INSERT INTO public.queue_entries VALUES (5, 1, 3, NULL, 'left', false, NULL, '2026-12-24 19:35:11.044066+00', '2026-12-24 19:35:11.044066+00', 1, 10, 0, NULL, '[]', 0, false);
INSERT INTO public.queue_entries VALUES (4, 1, NULL, 4, 'active', false, NULL, '2026-12-24 19:35:11.038955+00', NULL, NULL, NULL, 0, NULL, '[]', 2, false);
INSERT INTO public.queue_sessions VALUES (1, 1, 1, '', 'lesson', 'open', '2026-12-24 19:35:08.509347+00', NULL, NULL, '', NULL);
INSERT INTO public.users VALUES (1, 100, 'Староста Олена', false, '2026-12-24 19:35:08.505463+00', NULL, NULL, 0, NULL, true, true, false, true);
INSERT INTO public.users VALUES (2, 101, 'Тестовий Андрій', false, '2026-12-24 19:35:08.507265+00', NULL, NULL, 0, NULL, true, true, false, true);
INSERT INTO public.users VALUES (3, 102, 'Тестова Ірина', false, '2026-12-24 19:35:08.508652+00', NULL, NULL, 0, NULL, true, true, false, true);
SELECT pg_catalog.setval('public.admin_log_id_seq', 1, false);
SELECT pg_catalog.setval('public.admins_id_seq', 1, true);
SELECT pg_catalog.setval('public.bug_reports_id_seq', 1, false);
SELECT pg_catalog.setval('public.journal_dates_id_seq', 1, false);
SELECT pg_catalog.setval('public.journal_events_id_seq', 1, false);
SELECT pg_catalog.setval('public.journal_records_id_seq', 1, false);
SELECT pg_catalog.setval('public.lesson_attendance_id_seq', 1, false);
SELECT pg_catalog.setval('public.lesson_messages_id_seq', 1, false);
SELECT pg_catalog.setval('public.lesson_runs_id_seq', 1, false);
SELECT pg_catalog.setval('public.poll_instances_id_seq', 1, false);
SELECT pg_catalog.setval('public.poll_votes_id_seq', 1, false);
SELECT pg_catalog.setval('public.polls_id_seq', 1, false);
SELECT pg_catalog.setval('public.queue_entries_id_seq', 5, true);
SELECT pg_catalog.setval('public.queue_sessions_id_seq', 1, true);
SELECT pg_catalog.setval('public.replacements_id_seq', 1, false);
SELECT pg_catalog.setval('public.schedule_lessons_id_seq', 1, false);
SELECT pg_catalog.setval('public.swap_requests_id_seq', 1, false);
SELECT pg_catalog.setval('public.users_id_seq', 3, true);
ALTER TABLE ONLY public.admin_log
    ADD CONSTRAINT admin_log_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.admins
    ADD CONSTRAINT admins_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.admins
    ADD CONSTRAINT admins_telegram_id_key UNIQUE (telegram_id);
ALTER TABLE ONLY public.bot_state
    ADD CONSTRAINT bot_state_pkey PRIMARY KEY (key);
ALTER TABLE ONLY public.bot_updates
    ADD CONSTRAINT bot_updates_pkey PRIMARY KEY (version);
ALTER TABLE ONLY public.browser_sessions
    ADD CONSTRAINT browser_sessions_pkey PRIMARY KEY (token_hash);
ALTER TABLE ONLY public.bug_reports
    ADD CONSTRAINT bug_reports_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.catalog_assignments
    ADD CONSTRAINT catalog_assignments_pkey PRIMARY KEY (subject_id, teacher_id);
ALTER TABLE ONLY public.catalog_coursework
    ADD CONSTRAINT catalog_coursework_pkey PRIMARY KEY (label);
ALTER TABLE ONLY public.catalog_labs
    ADD CONSTRAINT catalog_labs_pkey PRIMARY KEY (subject_id, number);
ALTER TABLE ONLY public.catalog_layouts
    ADD CONSTRAINT catalog_layouts_pkey PRIMARY KEY (label);
ALTER TABLE ONLY public.catalog_mappings
    ADD CONSTRAINT catalog_mappings_pkey PRIMARY KEY (kind, source);
ALTER TABLE ONLY public.catalog_parts
    ADD CONSTRAINT catalog_parts_pkey PRIMARY KEY (label, number);
ALTER TABLE ONLY public.catalog_priority_exclusions
    ADD CONSTRAINT catalog_priority_exclusions_pkey PRIMARY KEY (ordinal);
ALTER TABLE ONLY public.catalog_priority_window
    ADD CONSTRAINT catalog_priority_window_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.catalog_requests
    ADD CONSTRAINT catalog_requests_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.catalog_subgroups
    ADD CONSTRAINT catalog_subgroups_pkey PRIMARY KEY (subject_id, teacher_id);
ALTER TABLE ONLY public.catalog_subjects
    ADD CONSTRAINT catalog_subjects_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.catalog_supervisees
    ADD CONSTRAINT catalog_supervisees_pkey PRIMARY KEY (supervisor, ordinal);
ALTER TABLE ONLY public.catalog_supervisors
    ADD CONSTRAINT catalog_supervisors_pkey PRIMARY KEY (ordinal);
ALTER TABLE ONLY public.catalog_teachers
    ADD CONSTRAINT catalog_teachers_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.journal_cell_events
    ADD CONSTRAINT journal_cell_events_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.journal_cells
    ADD CONSTRAINT journal_cells_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.journal_cells
    ADD CONSTRAINT journal_cells_user_id_period_subject_key_kind_number_part_key UNIQUE (user_id, period, subject_key, kind, number, part);
ALTER TABLE ONLY public.journal_controls
    ADD CONSTRAINT journal_controls_pkey PRIMARY KEY (period, subject_key);
ALTER TABLE ONLY public.journal_dates
    ADD CONSTRAINT journal_dates_period_subject_key_number_key UNIQUE (period, subject_key, number);
ALTER TABLE ONLY public.journal_dates
    ADD CONSTRAINT journal_dates_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.journal_events
    ADD CONSTRAINT journal_events_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.journal_records
    ADD CONSTRAINT journal_records_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.journal_records
    ADD CONSTRAINT journal_records_user_id_period_subject_key_kind_number_key UNIQUE (user_id, period, subject_key, kind, number);
ALTER TABLE ONLY public.lesson_attendance
    ADD CONSTRAINT lesson_attendance_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.lesson_attendance
    ADD CONSTRAINT lesson_attendance_run_id_entry_id_key UNIQUE (run_id, entry_id);
ALTER TABLE ONLY public.lesson_attendance
    ADD CONSTRAINT lesson_attendance_token_key UNIQUE (token);
ALTER TABLE ONLY public.lesson_messages
    ADD CONSTRAINT lesson_messages_attendance_id_revision_kind_key UNIQUE (attendance_id, revision, kind);
ALTER TABLE ONLY public.lesson_messages
    ADD CONSTRAINT lesson_messages_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.lesson_runs
    ADD CONSTRAINT lesson_runs_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.poll_instances
    ADD CONSTRAINT poll_instances_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.poll_votes
    ADD CONSTRAINT poll_votes_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.polls
    ADD CONSTRAINT polls_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.queue_entries
    ADD CONSTRAINT queue_entries_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.queue_sessions
    ADD CONSTRAINT queue_sessions_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.replacements
    ADD CONSTRAINT replacements_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.schedule_lessons
    ADD CONSTRAINT schedule_lessons_day_key_week_type_pair_position_key UNIQUE (day_key, week_type, pair, "position");
ALTER TABLE ONLY public.schedule_lessons
    ADD CONSTRAINT schedule_lessons_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.schedule_teachers
    ADD CONSTRAINT schedule_teachers_pkey PRIMARY KEY (lesson_id, "position");
ALTER TABLE ONLY public.subject_pair_plans
    ADD CONSTRAINT subject_pair_plans_pkey PRIMARY KEY (subject_key);
ALTER TABLE ONLY public.swap_requests
    ADD CONSTRAINT swap_requests_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.swap_requests
    ADD CONSTRAINT swap_requests_token_key UNIQUE (token);
ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_telegram_id_key UNIQUE (telegram_id);
ALTER TABLE ONLY public.working_saturdays
    ADD CONSTRAINT working_saturdays_pkey PRIMARY KEY (date);
CREATE INDEX ix_browser_sessions_expires ON public.browser_sessions USING btree (expires);
CREATE INDEX ix_journal_cells_period ON public.journal_cells USING btree (period, user_id, status);
CREATE INDEX ix_journal_period ON public.journal_records USING btree (period, user_id, status);
CREATE UNIQUE INDEX ux_active_lesson_run ON public.lesson_runs USING btree (session_id) WHERE (active = 1);
CREATE UNIQUE INDEX ux_active_position ON public.queue_entries USING btree (session_id, "position") WHERE (status = 'active'::text);
CREATE UNIQUE INDEX ux_active_user_in_session ON public.queue_entries USING btree (session_id, user_id) WHERE ((status = 'active'::text) AND (user_id IS NOT NULL));
CREATE UNIQUE INDEX ux_one_lesson_turn ON public.lesson_attendance USING btree (run_id) WHERE (state = ANY (ARRAY['called'::text, 'serving'::text]));
CREATE UNIQUE INDEX ux_one_unfinished_session ON public.queue_sessions USING btree (subject_id, teacher_id, queue_type) WHERE (status <> 'archived'::text);
CREATE UNIQUE INDEX ux_pending_swap_pair ON public.swap_requests USING btree (session_id, pair_left, pair_right) WHERE (status = 'pending'::text);
CREATE UNIQUE INDEX ux_replacements_unique ON public.replacements USING btree (date, group_name, lesson_number, new_subject);
ALTER TABLE ONLY public.catalog_assignments
    ADD CONSTRAINT catalog_assignments_subject_id_fkey FOREIGN KEY (subject_id) REFERENCES public.catalog_subjects(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.catalog_assignments
    ADD CONSTRAINT catalog_assignments_teacher_id_fkey FOREIGN KEY (teacher_id) REFERENCES public.catalog_teachers(id);
ALTER TABLE ONLY public.catalog_parts
    ADD CONSTRAINT catalog_parts_label_fkey FOREIGN KEY (label) REFERENCES public.catalog_layouts(label) ON DELETE CASCADE;
ALTER TABLE ONLY public.catalog_supervisees
    ADD CONSTRAINT catalog_supervisees_supervisor_fkey FOREIGN KEY (supervisor) REFERENCES public.catalog_supervisors(ordinal) ON DELETE CASCADE;
ALTER TABLE ONLY public.journal_cell_events
    ADD CONSTRAINT journal_cell_events_record_id_fkey FOREIGN KEY (record_id) REFERENCES public.journal_cells(id);
ALTER TABLE ONLY public.journal_cells
    ADD CONSTRAINT journal_cells_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id);
ALTER TABLE ONLY public.journal_events
    ADD CONSTRAINT journal_events_record_id_fkey FOREIGN KEY (record_id) REFERENCES public.journal_records(id);
ALTER TABLE ONLY public.journal_records
    ADD CONSTRAINT journal_records_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id);
ALTER TABLE ONLY public.lesson_attendance
    ADD CONSTRAINT lesson_attendance_entry_id_fkey FOREIGN KEY (entry_id) REFERENCES public.queue_entries(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.lesson_attendance
    ADD CONSTRAINT lesson_attendance_run_id_fkey FOREIGN KEY (run_id) REFERENCES public.lesson_runs(id);
ALTER TABLE ONLY public.lesson_attendance
    ADD CONSTRAINT lesson_attendance_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id);
ALTER TABLE ONLY public.lesson_messages
    ADD CONSTRAINT lesson_messages_attendance_id_fkey FOREIGN KEY (attendance_id) REFERENCES public.lesson_attendance(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.lesson_runs
    ADD CONSTRAINT lesson_runs_session_id_fkey FOREIGN KEY (session_id) REFERENCES public.queue_sessions(id);
ALTER TABLE ONLY public.poll_instances
    ADD CONSTRAINT poll_instances_poll_id_fkey FOREIGN KEY (poll_id) REFERENCES public.polls(id);
ALTER TABLE ONLY public.poll_votes
    ADD CONSTRAINT poll_votes_poll_id_fkey FOREIGN KEY (poll_id) REFERENCES public.polls(id);
ALTER TABLE ONLY public.queue_entries
    ADD CONSTRAINT queue_entries_session_id_fkey FOREIGN KEY (session_id) REFERENCES public.queue_sessions(id);
ALTER TABLE ONLY public.queue_entries
    ADD CONSTRAINT queue_entries_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id);
ALTER TABLE ONLY public.schedule_teachers
    ADD CONSTRAINT schedule_teachers_lesson_id_fkey FOREIGN KEY (lesson_id) REFERENCES public.schedule_lessons(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.swap_requests
    ADD CONSTRAINT swap_requests_sender_entry_id_fkey FOREIGN KEY (sender_entry_id) REFERENCES public.queue_entries(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.swap_requests
    ADD CONSTRAINT swap_requests_sender_user_id_fkey FOREIGN KEY (sender_user_id) REFERENCES public.users(id);
ALTER TABLE ONLY public.swap_requests
    ADD CONSTRAINT swap_requests_session_id_fkey FOREIGN KEY (session_id) REFERENCES public.queue_sessions(id);
ALTER TABLE ONLY public.swap_requests
    ADD CONSTRAINT swap_requests_target_entry_id_fkey FOREIGN KEY (target_entry_id) REFERENCES public.queue_entries(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.swap_requests
    ADD CONSTRAINT swap_requests_target_user_id_fkey FOREIGN KEY (target_user_id) REFERENCES public.users(id);
