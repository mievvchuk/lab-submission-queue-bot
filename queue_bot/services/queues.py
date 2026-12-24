import json

import psycopg

from queue_bot.storage.database import Database, Row, transaction
from queue_bot.services.admins import log_action, require_admin
from queue_bot.services.errors import BotError, Conflict, NotFound
from queue_bot.services.restrictions import require_available
from queue_bot.services.lab_estimates import validate_lab_count, validate_planned_minutes
from queue_bot.services import coursework_priority, lab_catalog

MAX_POSITION = 100
JOIN_CLOSED = {
    "paused": "Чергу призупинено. Записатися можна буде після відновлення.",
    "closed": "Запис у цю чергу закрито.",
}
UNFINISHED = ("open", "paused", "closed")


# ---------- Читання ----------

def get_session(conn: Database, session_id: int):
    return conn.execute("SELECT * FROM queue_sessions WHERE id = ?", (session_id,)).fetchone()


def is_paused(conn: Database, session_id: int) -> bool:
    session = get_session(conn, session_id)
    return session is not None and session['status'] == 'paused'


def list_sessions(conn: Database, statuses: tuple[str, ...]) -> list[Row]:
    marks = ",".join("?" * len(statuses))
    return conn.execute(
        f"SELECT * FROM queue_sessions WHERE status IN ({marks}) ORDER BY id DESC", statuses
    ).fetchall()


def get_entry(conn: Database, entry_id: int):
    return conn.execute("SELECT * FROM queue_entries WHERE id = ?", (entry_id,)).fetchone()


def list_student_sessions(conn, telegram_id, *, mine=False):
    from queue_bot.services.subgroups import filter_sessions
    sessions = list_user_sessions(conn, telegram_id) if mine else list_sessions(conn, UNFINISHED)
    return filter_sessions(conn, telegram_id, sessions)


HISTORY_LABELS = {'completed': 'Здано', 'left': 'Вихід із черги', 'removed': 'Прибрано адміністратором',
                  'transferred': 'Перенесено в іншу чергу'}
HISTORY_PAGE_SIZE = 20


def student_history(conn, telegram_id, page=1):
    """Завершені записи самого студента, новіші перші. Повертає (записи, чи є ще)."""
    rows = conn.execute(
        """SELECT e.id, e.status, e.created_at, e.completed_at, e.passed_labs,
                  s.subject_id, s.teacher_id, s.queue_type, s.status AS session_status
           FROM queue_entries e JOIN queue_sessions s ON s.id = e.session_id
           JOIN users u ON u.id = e.user_id
           WHERE u.telegram_id = ? AND u.deleted_at IS NULL AND e.status <> 'active'
           ORDER BY COALESCE(e.completed_at, e.created_at) DESC, e.id DESC LIMIT ? OFFSET ?""",
        (telegram_id, HISTORY_PAGE_SIZE + 1, (page - 1) * HISTORY_PAGE_SIZE),
    ).fetchall()
    items = [{**row, 'status_text': HISTORY_LABELS[row['status']],
              'passed_labs': lab_catalog.read_numbers(row['passed_labs']) or []} for row in rows[:HISTORY_PAGE_SIZE]]
    return items, len(rows) > HISTORY_PAGE_SIZE


def entries_by_session(conn, session_ids):
    """Load active rows once, preserving queue order including vacant slots."""
    grouped = {sid: [] for sid in session_ids}
    if not grouped:
        return grouped
    marks = ','.join('?' for _ in grouped)
    rows = conn.execute(
        f"""SELECT e.id, e.session_id, e.user_id, e.position, e.ready_to_swap, e.swap_wish,
                   e.lab_count, e.planned_minutes, e.labs_passed, e.selected_labs, e.passed_labs,
                   e.entry_revision, e.coursework_priority, s.subject_id, s.queue_type,
                   u.full_name, u.telegram_id, u.is_blocked
            FROM queue_entries e LEFT JOIN users u ON u.id = e.user_id
            JOIN queue_sessions s ON s.id = e.session_id
            WHERE e.session_id IN ({marks}) AND e.status = 'active'
            ORDER BY e.session_id, e.position""", tuple(grouped),
    ).fetchall()
    for row in rows:
        grouped[row['session_id']].append(row)
    return grouped


def get_entries(conn: Database, session_id: int) -> list[Row]:
    return entries_by_session(conn, [session_id])[session_id]


def queue_totals(conn, sessions, uid=None):
    """Map session ids to occupied count and the viewer's position."""
    ids = [s['id'] for s in sessions]
    totals = dict.fromkeys(ids, (0, None))
    if ids:
        marks = ','.join('?' for _ in ids)
        rows = conn.execute(
            f"""SELECT e.session_id, COUNT(e.user_id) AS occupied,
                       MAX(CASE WHEN u.telegram_id = ? THEN e.position END) AS my_position
                FROM queue_entries e LEFT JOIN users u ON u.id = e.user_id
                WHERE e.status = 'active' AND e.session_id IN ({marks}) GROUP BY e.session_id""",
            (uid, *ids),
        ).fetchall()
        for row in rows:
            totals[row['session_id']] = (row['occupied'], row['my_position'])
    return totals


def get_user_position(conn: Database, telegram_id: int, session_id: int) -> int | None:
    row = conn.execute(
        """SELECT e.position FROM queue_entries e JOIN users u ON u.id = e.user_id
           WHERE e.session_id = ? AND u.telegram_id = ? AND e.status = 'active'""",
        (session_id, telegram_id),
    ).fetchone()
    return row["position"] if row else None


def list_user_sessions(conn: Database, telegram_id: int) -> list[Row]:
    return conn.execute(
        """SELECT s.* FROM queue_sessions s
           JOIN queue_entries e ON e.session_id = s.id AND e.status = 'active'
           JOIN users u ON u.id = e.user_id
           WHERE u.telegram_id = ? AND s.status <> 'archived' ORDER BY s.id""",
        (telegram_id,),
    ).fetchall()


# ---------- Внутрішні помічники (без власних транзакцій) ----------

def _require_session(conn, session_id: int, statuses=UNFINISHED):
    session = conn.execute('SELECT * FROM queue_sessions WHERE id = ? FOR UPDATE', (session_id,)).fetchone()
    if session is None:
        raise NotFound("Чергу не знайдено.")
    if session["status"] not in statuses:
        raise BotError("Ця черга вже недоступна для цієї дії.")
    return session


def _require_active_entry(conn, entry_id: int):
    entry = get_entry(conn, entry_id)
    if entry is None or entry["status"] != "active":
        raise NotFound("Запис не знайдено або він уже неактивний.")
    _require_session(conn, entry["session_id"])
    entry = get_entry(conn, entry_id)
    if entry is None or entry['status'] != 'active':
        raise Conflict('Запис уже змінився. Оновіть чергу.')
    return entry


def _set_order(conn, session_id: int, entry_ids: list[int]) -> None:
    """Єдине місце, де розставляються позиції: 1..N без пропусків.
    Спочатку знімаємо позиції, щоб не порушити унікальний індекс."""
    conn.execute(
        "UPDATE queue_entries SET position = NULL WHERE session_id = ? AND status = 'active'",
        (session_id,),
    )
    for position, entry_id in enumerate(entry_ids, start=1):
        conn.execute("UPDATE queue_entries SET position = ? WHERE id = ?", (position, entry_id))


def _ordered_ids(conn, session_id: int) -> list[int]:
    return [row["id"] for row in get_entries(conn, session_id)]


def _close_entry(conn, entry, new_status: str) -> None:
    """Прибирає запис з активної черги, зберігаючи його в історії."""
    conn.execute(
        "UPDATE queue_entries SET status = ?, position = NULL, ready_to_swap = FALSE, swap_wish = NULL, completed_at = CURRENT_TIMESTAMP "
        "WHERE id = ?",
        (new_status, entry["id"]),
    )
    from queue_bot.services.attendance import end_turn
    end_turn(conn, entry)
    if new_status == 'removed':
        conn.execute('INSERT INTO queue_entries(session_id, user_id, position) VALUES (?, NULL, ?)',
                     (entry['session_id'], entry['position']))
    else:
        _set_order(conn, entry["session_id"], _ordered_ids(conn, entry["session_id"]))


# ---------- Дії студента ----------

def join_queue(conn: Database, telegram_id: int, session_id: int,
               position: int | None = None, *, lab_count: int | None = None,
               planned_minutes: int | None = None, lab_numbers: list[int] | None = None) -> tuple[int, int]:
    """Повертає (місце студента, усього в черзі).
    position=None — у кінець; інакше студент вставляється на вибраний номер."""
    validate_lab_count(lab_count)
    validate_planned_minutes(planned_minutes)
    require_available(conn, telegram_id)
    with transaction(conn):
        from queue_bot.services.maintenance import get_maintenance_end_time, is_maintenance_active
        if is_maintenance_active(conn):
            end_t = get_maintenance_end_time(conn)
            raise BotError(f"🛠 Зараз тривають технічні роботи (орієнтовно до {end_t}). Запис до черги закрито.")

        session = _require_session(conn, session_id)
        if session["status"] != "open":
            raise BotError(JOIN_CLOSED[session["status"]])
        from queue_bot.services.subgroups import require_queue_access
        require_queue_access(conn, telegram_id, session)
        if lab_numbers is not None:
            lab_numbers = lab_catalog.validate_numbers(session, lab_numbers, conn=conn)
            lab_catalog.validate_selection_time(session, lab_numbers, planned_minutes, conn=conn)
            lab_count = len(lab_numbers)
        user = conn.execute("SELECT id, is_blocked FROM users WHERE telegram_id = ?", (telegram_id,)).fetchone()
        if user is None:
            raise BotError("Спочатку зареєструйтесь: /start")
        if bool(user["is_blocked"]):
            raise BotError("Вас заблоковано адміністратором.")
        if get_user_position(conn, telegram_id, session_id) is not None:
            raise BotError("Ви вже записані в цю чергу.")

        if session["capacity"] is not None and _occupied(conn, session_id) >= session["capacity"]:
            raise BotError(f"У черзі вже {session['capacity']} учасників — це її ліміт.")

        if position is None and coursework_priority.applies(conn, session, user["id"]):
            _place_coursework_first(conn, session_id, user["id"])
        elif position is None:
            _place_user(conn, session_id, user["id"])
        else:
            _place_user_at(conn, session_id, user["id"], position)
        conn.execute(
            "UPDATE queue_entries SET lab_count = ?, planned_minutes = ?, selected_labs = ?, "
            "passed_labs = '[]', labs_passed = 0, entry_revision = entry_revision + 1 "
            "WHERE session_id = ? AND user_id = ? AND status = 'active'",
            (lab_count, planned_minutes, json.dumps(lab_numbers) if lab_numbers is not None else None, session_id, user['id']),
        )
    place = get_user_position(conn, telegram_id, session_id)
    return place, len(get_entries(conn, session_id))


def _occupied(conn, session_id: int) -> int:
    return conn.execute(
        "SELECT COUNT(*) FROM queue_entries WHERE session_id = ? AND status = 'active' AND user_id IS NOT NULL",
        (session_id,)).fetchone()[0]


def _require_roster_user(conn, user_id):
    if not conn.execute('SELECT id FROM users WHERE id = ? AND deleted_at IS NULL FOR UPDATE', (user_id,)).fetchone():
        raise BotError('Користувача немає у списку групи. Зареєструйтесь знову через /start.')


def _place_user(conn, session_id: int, user_id: int) -> None:
    _require_roster_user(conn, user_id)
    # Завжди додаємо студента в кінець черги (навіть якщо всередині є вільні місця)
    last = conn.execute(
        "SELECT COALESCE(MAX(position), 0) FROM queue_entries "
        "WHERE session_id = ? AND status = 'active'",
        (session_id,),
    ).fetchone()[0]
    if last >= MAX_POSITION:
        raise BotError("У кінці черги немає місця. Оберіть вільний номер від 1 до 100.")
    conn.execute(
        "INSERT INTO queue_entries (session_id, user_id, position) VALUES (?, ?, ?)",
        (session_id, user_id, last + 1),
    )


def _place_coursework_first(conn, session_id: int, user_id: int) -> None:
    """Ставить студента з курсовою після тих, хто вже біля викладача, і після інших курсовиків."""
    _require_roster_user(conn, user_id)
    entries = get_entries(conn, session_id)
    if len(entries) >= MAX_POSITION:
        raise BotError("У кінці черги немає місця. Оберіть вільний номер від 1 до 100.")
    at_teacher = _at_teacher_ids(conn)
    index = 0
    for i, e in enumerate(entries):
        if e["id"] in at_teacher or e["coursework_priority"]:
            index = i + 1
        else:
            break
    new_id = conn.execute(
        "INSERT INTO queue_entries (session_id, user_id, position, coursework_priority) VALUES (?, ?, NULL, TRUE) RETURNING id",
        (session_id, user_id),
    ).fetchone()['id']
    ids = [e["id"] for e in entries]
    ids.insert(index, new_id)
    _set_order(conn, session_id, ids)


def _at_teacher_ids(conn) -> set[int]:
    return {row["entry_id"] for row in conn.execute(
        "SELECT entry_id FROM lesson_attendance WHERE state IN ('called', 'serving') "
        "AND run_id IN (SELECT id FROM lesson_runs WHERE active = 1)").fetchall()}


def promote_coursework(conn, session_id: int, is_coursework) -> bool:
    """Курсовиків, які вже стоять у черзі, позначає й ставить наперед — після тих, хто біля викладача.
    Між собою й серед решти порядок не змінюється. Повертає True, якщо черга змінилась."""
    with transaction(conn):
        entries = get_entries(conn, session_id)
        at_teacher = _at_teacher_ids(conn)
        head = [e for e in entries if e["id"] in at_teacher]
        coursework = [e for e in entries if e["id"] not in at_teacher and e["user_id"] is not None
                      and (e["coursework_priority"] or is_coursework(e["user_id"]))]
        moved = {e["id"] for e in head + coursework}
        order = [e["id"] for e in head + coursework] + [e["id"] for e in entries if e["id"] not in moved]
        new_flags = [e["id"] for e in coursework if not e["coursework_priority"]]
        if order == [e["id"] for e in entries] and not new_flags:
            return False
        for entry_id in new_flags:
            conn.execute("UPDATE queue_entries SET coursework_priority = TRUE WHERE id = ?", (entry_id,))
        _set_order(conn, session_id, order)
        return True


def _take_slot(conn, entry_id: int, user_id: int) -> None:
    conn.execute(
        "UPDATE queue_entries SET user_id = ?, lab_count = NULL, planned_minutes = NULL, labs_passed = 0, "
        "selected_labs = NULL, passed_labs = '[]', entry_revision = entry_revision + 1, "
        "ready_to_swap = FALSE, swap_wish = NULL, created_at = CURRENT_TIMESTAMP WHERE id = ?",
        (user_id, entry_id),
    )


def _place_user_at(conn, session_id: int, user_id: int, position: int, allow_shift: bool = False) -> None:
    """Students may take any free position from 1 to 100; only admins may shift."""
    _require_roster_user(conn, user_id)
    if type(position) is not int or not 1 <= position <= MAX_POSITION:
        raise BotError('Оберіть вільний номер від 1 до 100.')

    entries = get_entries(conn, session_id)
    # Якщо вибране місце вже існує і воно пусте (зарезервоване / вільне)
    if position <= len(entries) and entries[position - 1]["user_id"] is None:
        _take_slot(conn, entries[position - 1]["id"], user_id)
        return

    # Якщо вибране місце вже зайняте студентом
    if position <= len(entries):
        if not allow_shift:
            raise BotError(f"Місце №{position} уже зайняте. Оберіть інший вільний номер.")
        if len(entries) >= MAX_POSITION:
            raise BotError("Зсув перевищить 100 місць. Оберіть вільний номер.")
        ids = [e["id"] for e in entries]
        new_id = conn.execute(
            "INSERT INTO queue_entries (session_id, user_id, position) VALUES (?, ?, NULL) RETURNING id",
            (session_id, user_id),
        ).fetchone()['id']
        ids.insert(position - 1, new_id)
        _set_order(conn, session_id, ids)
        return

    # Якщо вибрали номер більший, ніж зараз є в черзі
    # Доповнюємо чергу пустими слотами до потрібного номера
    for p in range(len(entries) + 1, position):
        conn.execute(
            "INSERT INTO queue_entries (session_id, user_id, position) VALUES (?, NULL, ?)",
            (session_id, p),
        )
    # Вставляємо користувача на бажану позицію
    conn.execute(
        "INSERT INTO queue_entries (session_id, user_id, position) VALUES (?, ?, ?)",
        (session_id, user_id, position),
    )



def _own_active_entry(conn, telegram_id: int, session_id: int):
    """Студент працює лише з власним записом (шукаємо за його Telegram ID)."""
    _require_session(conn, session_id)
    require_available(conn, telegram_id)
    entry = conn.execute(
        """SELECT e.* FROM queue_entries e JOIN users u ON u.id = e.user_id
           WHERE e.session_id = ? AND u.telegram_id = ? AND e.status = 'active'""",
        (session_id, telegram_id),
    ).fetchone()
    if entry is None:
        raise BotError("Ви не записані в цю чергу.")
    return entry


def set_own_planned_minutes(conn, telegram_id: int, session_id: int, minutes: int,
                            *, expected_entry_id=None, expected_revision=None) -> None:
    validate_planned_minutes(minutes, allow_unknown=False)
    with transaction(conn):
        session = _require_session(conn, session_id)
        entry = _own_active_entry(conn, telegram_id, session_id)
        _check_revision(entry, expected_entry_id, expected_revision)
        numbers = lab_catalog.read_numbers(entry['selected_labs'])
        if numbers:
            lab_catalog.validate_selection_time(session, numbers, minutes, conn=conn)
        conn.execute('UPDATE queue_entries SET planned_minutes = ?, entry_revision = entry_revision + 1 WHERE id = ?', (minutes, entry['id']))


def _check_revision(entry, expected_entry_id, expected_revision):
    if ((expected_entry_id is not None and entry['id'] != expected_entry_id) or
            (expected_revision is not None and entry['entry_revision'] != expected_revision)):
        raise Conflict('Запис уже змінився. Відкрийте дію ще раз.')


def set_own_lab_selection(conn, telegram_id, session_id, numbers, *, planned_minutes=None,
                          expected_entry_id=None, expected_revision=None):
    with transaction(conn):
        session = _require_session(conn, session_id)
        entry = _own_active_entry(conn, telegram_id, session_id)
        _check_revision(entry, expected_entry_id, expected_revision)
        numbers = lab_catalog.validate_numbers(session, numbers, conn=conn)
        if set(numbers) & set(lab_catalog.read_numbers(entry['passed_labs']) or []):
            raise BotError('Ці лабораторні вже здані в цьому записі.')
        minutes = planned_minutes if planned_minutes is not None else entry['planned_minutes']
        lab_catalog.validate_selection_time(session, numbers, minutes, conn=conn)
        conn.execute('UPDATE queue_entries SET selected_labs = ?, lab_count = ?, planned_minutes = ?, '
                     'entry_revision = entry_revision + 1 WHERE id = ?',
                     (json.dumps(numbers), len(numbers), minutes, entry['id']))


def record_own_passed_lab_numbers(conn, telegram_id, session_id, numbers, *, entry_id, expected_revision):
    with transaction(conn):
        session = _require_session(conn, session_id)
        entry = _own_active_entry(conn, telegram_id, session_id)
        _check_revision(entry, entry_id, expected_revision)
        from queue_bot.services.attendance import require_completion
        require_completion(conn, entry)
        pending = lab_catalog.read_numbers(entry['selected_labs'])
        numbers = lab_catalog.validate_numbers(session, numbers, conn=conn)
        if not pending or not set(numbers).issubset(pending):
            raise BotError('Оберіть лише лабораторні з вашого поточного запису.')
        remaining = sorted(set(pending) - set(numbers))
        passed = sorted(set(lab_catalog.read_numbers(entry['passed_labs']) or []) | set(numbers))
        minutes = entry['planned_minutes']
        if remaining and minutes is not None:
            minutes = min(minutes, lab_catalog.selection_limit(session, remaining, conn=conn))
        conn.execute('UPDATE queue_entries SET selected_labs = ?, passed_labs = ?, lab_count = ?, '
                     'labs_passed = labs_passed + ?, planned_minutes = ?, entry_revision = entry_revision + 1 WHERE id = ?',
                     (json.dumps(remaining), json.dumps(passed), len(remaining) or None, len(numbers), minutes, entry['id']))
        if not remaining:
            _close_entry(conn, entry, 'completed')
        return remaining


def leave_queue(conn: Database, telegram_id: int, session_id: int) -> None:
    """Leave an empty numbered slot, including when the last student leaves."""
    with transaction(conn):
        entry = _own_active_entry(conn, telegram_id, session_id)
        entry_session_id = entry["session_id"]

        # Фіксуємо вихід в історії
        conn.execute(
            """INSERT INTO queue_entries (session_id, user_id, position, status, completed_at, lab_count, planned_minutes, labs_passed,
                                          selected_labs, passed_labs)
               VALUES (?, ?, NULL, 'left', CURRENT_TIMESTAMP, ?, ?, ?, ?, ?)""",
            (entry_session_id, entry["user_id"], entry['lab_count'], entry['planned_minutes'], entry['labs_passed'],
             entry['selected_labs'], entry['passed_labs']),
        )

        from queue_bot.services.attendance import end_turn
        end_turn(conn, entry)
        conn.execute(
            """UPDATE queue_entries
               SET user_id = NULL, lab_count = NULL, planned_minutes = NULL, labs_passed = 0,
                   selected_labs = NULL, passed_labs = '[]', entry_revision = entry_revision + 1,
                   ready_to_swap = FALSE, swap_wish = NULL, coursework_priority = FALSE
               WHERE id = ?""", (entry['id'],))


def create_queue(conn: Database, telegram_id: int, subject_id: int,
                 teacher_id: int, lesson_title: str = "", queue_type: str = "lesson") -> int:
    """Будь-який зареєстрований студент може відкрити чергу."""
    require_available(conn, telegram_id)
    with transaction(conn):
        from queue_bot.services.maintenance import get_maintenance_end_time, is_maintenance_active
        if is_maintenance_active(conn):
            end_t = get_maintenance_end_time(conn)
            raise BotError(f"🛠 Зараз тривають технічні роботи (орієнтовно до {end_t}). Відкриття нових черг тимчасово заблоковано.")

        if conn.execute("SELECT 1 FROM users WHERE telegram_id = ? AND deleted_at IS NULL", (telegram_id,)).fetchone() is None:
            raise BotError("Спочатку зареєструйтесь: /start")
        from queue_bot.services.subgroups import require_queue_access
        from queue_bot.services.admins import is_admin
        if not is_admin(conn, telegram_id):
            require_queue_access(conn, telegram_id, {'subject_id': subject_id, 'teacher_id': teacher_id})
        return _insert_session(conn, subject_id, teacher_id, lesson_title.strip(), queue_type=queue_type)


def finish_own_entry(conn: Database, telegram_id: int, session_id: int,
                     passed: bool) -> int | None:
    """«Здав» — запис стає completed і зникає з черги.
    «Не здав» — студент переходить в кінець черги (повертає нове місце)."""
    with transaction(conn):
        entry = _own_active_entry(conn, telegram_id, session_id)
        _require_session(conn, session_id)
        from queue_bot.services.attendance import require_completion, end_turn
        require_completion(conn, entry)
        if passed:
            _close_entry(conn, entry, "completed")
            return None
        end_turn(conn, entry)
        conn.execute('UPDATE queue_entries SET entry_revision = entry_revision + 1 WHERE id = ?', (entry['id'],))
        ids = _ordered_ids(conn, session_id)
        ids.remove(entry["id"])
        ids.append(entry["id"])
        _set_order(conn, session_id, ids)
        conn.execute("UPDATE queue_entries SET ready_to_swap = FALSE, swap_wish = NULL, coursework_priority = FALSE WHERE id = ?", (entry["id"],))
        return len(ids)


def _swap_entries_in_transaction(conn, entry_id_1, entry_id_2):
    entry_1 = _require_active_entry(conn, entry_id_1)
    entry_2 = _require_active_entry(conn, entry_id_2)

    if entry_1["session_id"] != entry_2["session_id"]:
        raise BotError("Студенти знаходяться в різних чергах.")
    if entry_1["id"] == entry_2["id"]:
        raise BotError("Неможливо обмінятися з самим собою.")

    pos_1, pos_2 = entry_1["position"], entry_2["position"]

    # Тимчасово знімаємо позицію для уникнення порушення унікального індексу
    conn.execute("UPDATE queue_entries SET position = NULL WHERE id IN (?, ?)", (entry_1["id"], entry_2["id"]))
    conn.execute("UPDATE queue_entries SET position = ? WHERE id = ?", (pos_2, entry_1["id"]))
    conn.execute("UPDATE queue_entries SET position = ? WHERE id = ?", (pos_1, entry_2["id"]))
    conn.execute("UPDATE queue_entries SET ready_to_swap = FALSE, swap_wish = NULL WHERE id IN (?, ?)", (entry_1["id"], entry_2["id"]))

    return pos_2, pos_1


def apply_swap_wish(conn, telegram_id, session_id, wish, *, remove_only=None) -> bool:
    """Apply an explicit choice without undoing a newer wish on a stale click."""
    with transaction(conn):
        entry = _own_active_entry(conn, telegram_id, session_id)
        current = entry["swap_wish"]
        if (remove_only and current != remove_only) or current == wish:
            return False
        conn.execute(
            "UPDATE queue_entries SET swap_wish = ?, ready_to_swap = ? WHERE id = ?",
            (wish, bool(wish), entry["id"]),
        )
        return True


def get_swap_wish(conn: Database, telegram_id: int, session_id: int) -> str | None:
    """Повертає поточне бажання обміну студента ('higher', 'lower' або None)."""
    row = conn.execute(
        """SELECT e.swap_wish FROM queue_entries e JOIN users u ON u.id = e.user_id
           WHERE e.session_id = ? AND u.telegram_id = ? AND e.status = 'active'""",
        (session_id, telegram_id),
    ).fetchone()
    if not row:
        return None
    return row["swap_wish"]


def toggle_ready_to_swap(conn: Database, telegram_id: int, session_id: int) -> bool:
    """Перемикає статус готовності студента до обміну місцями.
    Повертає новий статус (True, якщо готовий)."""
    with transaction(conn):
        entry = _own_active_entry(conn, telegram_id, session_id)
        current = bool(entry["ready_to_swap"]) if "ready_to_swap" in entry.keys() and entry["ready_to_swap"] is not None else False
        new_val = not current
        wish_val = entry["swap_wish"] if "swap_wish" in entry.keys() else None
        conn.execute(
            "UPDATE queue_entries SET ready_to_swap = ?, swap_wish = ? WHERE id = ?",
            (new_val, None if not new_val else wish_val, entry["id"]),
        )
        return new_val


def is_ready_to_swap(conn: Database, telegram_id: int, session_id: int) -> bool:
    """Перевіряє, чи активний статус готовності до обміну в користувача."""
    wish = get_swap_wish(conn, telegram_id, session_id)
    if wish:
        return True
    row = conn.execute(
        """SELECT e.ready_to_swap FROM queue_entries e JOIN users u ON u.id = e.user_id
           WHERE e.session_id = ? AND u.telegram_id = ? AND e.status = 'active'""",
        (session_id, telegram_id),
    ).fetchone()
    if not row:
        return False
    return bool(row["ready_to_swap"]) if row["ready_to_swap"] is not None else False


# ---------- Адмін: керування чергами ----------

def create_session(conn, actor_id: int, subject_id: int, teacher_id: int, lesson_title: str = "", queue_type: str = "lesson"):
    with transaction(conn):
        require_admin(conn, actor_id)
        session_id = _insert_session(conn, subject_id, teacher_id, lesson_title.strip(), queue_type=queue_type)
        log_action(conn, actor_id, "create_session", str(session_id))
    return session_id


def add_student_by_admin(conn, actor_id: int, session_id: int, user_id: int, position: int | None = None) -> int:
    """Додає студента в чергу від імені старости."""
    with transaction(conn):
        require_admin(conn, actor_id)
        _require_session(conn, session_id)
        user = conn.execute("SELECT telegram_id FROM users WHERE id = ?", (user_id,)).fetchone()
        if user:
            require_available(conn, user['telegram_id'])
        # Перевіряємо чи студент уже є в черзі
        exists = conn.execute(
            "SELECT 1 FROM queue_entries WHERE session_id = ? AND user_id = ? AND status = 'active'",
            (session_id, user_id),
        ).fetchone()
        if exists:
            raise BotError("Цей студент уже є в цій черзі.")

        if position is None:
            _place_user(conn, session_id, user_id)
        else:
            _place_user_at(conn, session_id, user_id, position, allow_shift=True)
        log_action(conn, actor_id, "admin_add_student", f"user={user_id} session={session_id}")
    
    row = conn.execute(
        "SELECT position FROM queue_entries WHERE session_id = ? AND user_id = ? AND status = 'active'",
        (session_id, user_id)
    ).fetchone()
    return row["position"] if row else len(get_entries(conn, session_id))



def add_students_by_admin(conn, actor_id: int, session_id: int, names: list[str]) -> int:
    """Add a validated batch atomically, including newly created placeholders."""
    from queue_bot.services import users
    if not isinstance(names, list) or not 1 <= len(names) <= 100 or any(not isinstance(name, str) for name in names):
        raise BotError('Вкажіть від 1 до 100 імен.')
    clean = [users.validate_full_name(name) for name in names]
    if len({name.casefold() for name in clean}) != len(clean):
        raise BotError('Імена не повинні повторюватися.')
    with transaction(conn):
        require_admin(conn, actor_id)
        _require_session(conn, session_id)
        for name in clean:
            user = users.get_or_create_user_by_name(conn, name)
            require_available(conn, user['telegram_id'])
            if conn.execute("SELECT 1 FROM queue_entries WHERE session_id = ? AND user_id = ? AND status = 'active'", (session_id, user['id'])).fetchone():
                raise BotError(f'{name} вже в цій черзі.')
            _place_user(conn, session_id, user['id'])
            log_action(conn, actor_id, 'admin_add_student', f"user={user['id']} session={session_id}")
    return len(clean)


def find_active_session_by_subject_teacher(conn, subject_id: int, teacher_id: int, queue_type: str | None = None):
    """Повертає активну сесію черги (не архівну) для вказаного предмета, викладача і типу або None."""
    if queue_type is not None:
        return conn.execute(
            "SELECT * FROM queue_sessions WHERE subject_id = ? AND teacher_id = ? AND queue_type = ? AND status <> 'archived'",
            (subject_id, teacher_id, queue_type),
        ).fetchone()
    return conn.execute(
        "SELECT * FROM queue_sessions WHERE subject_id = ? AND teacher_id = ? AND status <> 'archived'",
        (subject_id, teacher_id),
    ).fetchone()


def _insert_session(conn, subject_id: int, teacher_id: int, lesson_title: str, queue_type: str = "lesson") -> int:
    existing = find_active_session_by_subject_teacher(conn, subject_id, teacher_id, queue_type)
    if existing:
        type_label = "на консультацію" if queue_type == "consultation" else "на пару"
        status_text = {"open": "відкрита для запису", "paused": "призупинена"}.get(existing["status"], "закрита для запису")
        raise BotError(
            f"⚠️ Черга {type_label} для цього предмета й викладача вже створена ({status_text})!\n"
            "Ви можете переглянути її або записатися в меню «📋 Електронна черга» → «Усі»."
        )

    try:
        return conn.execute(
            "INSERT INTO queue_sessions (subject_id, teacher_id, lesson_title, queue_type) VALUES (?, ?, ?, ?) RETURNING id",
            (subject_id, teacher_id, lesson_title, queue_type),
        ).fetchone()['id']
    except psycopg.errors.UniqueViolation:
        # Паралельний запис уже створив таку саму чергу між перевіркою й вставкою.
        type_label = "на консультацію" if queue_type == "consultation" else "на пару"
        raise BotError(
            f"⚠️ Черга {type_label} для цього предмета й викладача вже створена!\n"
            "Ви можете знайти її в меню «📋 Електронна черга» → «Усі»."
        )


# Legacy storage compatibility for archived-data imports and historical fixtures.
# Live Telegram/HTTP routes leave signup open until an administrator removes the queue.
# ---------- Адмін: зміна порядку ----------

def move_entry(conn, actor_id: int, entry_id: int, new_position: int) -> None:
    with transaction(conn):
        require_admin(conn, actor_id)
        entry = _require_active_entry(conn, entry_id)
        session_id = entry["session_id"]
        if not 1 <= new_position <= MAX_POSITION:
            raise BotError("Позиція має бути від 1 до 100.")
        
        entries = get_entries(conn, session_id)
        # Якщо нова позиція більша за поточну довжину черги, доповнюємо пустими слотами
        if new_position > len(entries):
            # +1: сам запис зараз вийде зі свого місця, тож потрібно на один слот більше
            for p in range(len(entries) + 1, new_position + 1):
                conn.execute(
                    "INSERT INTO queue_entries (session_id, user_id, position) VALUES (?, NULL, ?)",
                    (session_id, p),
                )
            ids = _ordered_ids(conn, session_id)
            ids.remove(entry_id)
            ids.append(entry_id)
        else:
            ids = _ordered_ids(conn, session_id)
            ids.remove(entry_id)
            ids.insert(new_position - 1, entry_id)

        _set_order(conn, session_id, ids)
        log_action(conn, actor_id, "move_entry", f"{entry_id} -> {new_position}")



def move_to_end(conn, actor_id: int, entry_id: int) -> None:
    entry = _current_entry(conn, entry_id)
    move_entry(conn, actor_id, entry_id, len(get_entries(conn, entry["session_id"])))


def move_up(conn, actor_id: int, entry_id: int) -> None:
    entry = _current_entry(conn, entry_id)
    move_entry(conn, actor_id, entry_id, max(1, entry["position"] - 1))


def move_down(conn, actor_id: int, entry_id: int) -> None:
    entry = _current_entry(conn, entry_id)
    total = len(get_entries(conn, entry["session_id"]))
    move_entry(conn, actor_id, entry_id, min(total, entry["position"] + 1))


def _current_entry(conn, entry_id: int):
    entry = get_entry(conn, entry_id)
    if entry is None or entry["status"] != "active":
        raise NotFound("Запис не знайдено або він уже неактивний.")
    return entry


def mark_done(conn, actor_id: int, entry_id: int) -> None:
    with transaction(conn):
        require_admin(conn, actor_id)
        entry = _require_active_entry(conn, entry_id)
        if entry["user_id"] is None:
            raise BotError("Це вільне місце, а не студент.")
        # Адміністратор підтверджує всі обрані роботи, тож вони мають потрапити в прогрес студента.
        selected = lab_catalog.read_numbers(entry['selected_labs']) or []
        passed = sorted(set(lab_catalog.read_numbers(entry['passed_labs']) or []) | set(selected))
        conn.execute('UPDATE queue_entries SET passed_labs = ?, labs_passed = labs_passed + ? WHERE id = ?',
                     (json.dumps(passed), len(selected), entry['id']))
        _close_entry(conn, entry, "completed")
        log_action(conn, actor_id, "mark_done", str(entry_id))


def remove_entry(conn, actor_id: int, entry_id: int) -> None:
    with transaction(conn):
        require_admin(conn, actor_id)
        entry = _require_active_entry(conn, entry_id)
        _close_entry(conn, entry, "removed")
        log_action(conn, actor_id, "remove_entry", str(entry_id))


# ---------- Адмін: завершення заняття ----------

def delete_session(conn, actor_id: int, session_id: int) -> None:
    """Permanently remove one queue and its dependent attendance and swaps."""
    from queue_bot.services.attendance import _lock
    with transaction(conn):
        require_admin(conn, actor_id)
        _lock(conn, session_id)
        session = _require_session(conn, session_id, (*UNFINISHED, "archived"))
        conn.execute("DELETE FROM swap_requests WHERE session_id = ?", (session_id,))
        conn.execute("DELETE FROM lesson_attendance WHERE run_id IN "
                     "(SELECT id FROM lesson_runs WHERE session_id = ?)", (session_id,))
        conn.execute("DELETE FROM lesson_runs WHERE session_id = ?", (session_id,))
        conn.execute("DELETE FROM queue_entries WHERE session_id = ?", (session_id,))
        conn.execute("DELETE FROM queue_sessions WHERE id = ?", (session_id,))
        conn.execute("DELETE FROM bot_state WHERE key = ?", (f'consultation_start:{session_id}',))
        conn.execute("DELETE FROM bot_state WHERE key LIKE ? OR key LIKE ?",
                     (f"lesson_schedule:{session_id}:%", f"queue_navigation:%:{session_id}"))
        # The session is the penultimate segment; other IDs may equal it too.
        message_keys = conn.execute("SELECT key FROM bot_state WHERE key LIKE ?", ("queue_message:%",)).fetchall()
        for row in message_keys:
            parts = row['key'].split(':')
            if len(parts) == 6 and parts[-2] == str(session_id):
                conn.execute("DELETE FROM bot_state WHERE key = ?", (row['key'],))
        log_action(conn, actor_id, "delete_session",
                   f"{session_id}: subject={session['subject_id']}, teacher={session['teacher_id']}")


def finish_session(conn, actor_id: int, session_id: int, create_new: bool = False,
                   carry: dict[int, int] | None = None) -> int | None:
    """Архівує чергу. Усе в одній транзакції: або все виконається, або нічого.

    carry: {entry_id: позиція в новій черзі}. Перенесені студенти ставляться
    саме на ці позиції, проміжні місця резервуються для нових студентів.
    Повертає id нової черги (або None, якщо створювати її не треба)."""
    carry = carry or {}
    with transaction(conn):
        require_admin(conn, actor_id)
        session = _require_session(conn, session_id)
        if carry and not create_new:
            raise BotError("Перенесення можливе лише разом зі створенням нової черги.")
        entries = _validate_carry(conn, session_id, carry)
        _archive(conn, session_id)
        new_id = None
        if create_new:
            new_id = _insert_session(
                conn, session["subject_id"], session["teacher_id"], session["lesson_title"],
                queue_type=session['queue_type'],
            )
            _fill_new_queue(conn, new_id, entries, carry)
        log_action(conn, actor_id, "finish_session", f"{session_id} -> {new_id}")
    return new_id


def _validate_carry(conn, session_id: int, carry: dict[int, int]) -> dict[int, Row]:
    entries = {}
    for entry_id in carry:
        entry = get_entry(conn, entry_id)
        if (entry is None or entry["session_id"] != session_id
                or entry["status"] != "active" or entry["user_id"] is None):
            raise BotError("Некоректний студент для перенесення.")
        entries[entry_id] = entry
    positions = list(carry.values())
    if len(set(positions)) != len(positions) or any(type(p) is not int or not 1 <= p <= MAX_POSITION for p in positions):
        raise BotError("Позиції мають бути унікальними числами від 1 до 100.")
    return entries


def _archive(conn, session_id: int) -> None:
    conn.execute("UPDATE lesson_runs SET active = 0 WHERE session_id = ? AND active = 1", (session_id,))
    conn.execute("UPDATE swap_requests SET status = 'cancelled' WHERE session_id = ? AND status = 'pending'",
                 (session_id,))
    # Невиконані записи лишаються в історії зі статусом removed
    conn.execute(
        "UPDATE queue_entries SET status = 'removed', position = NULL, "
        "completed_at = CURRENT_TIMESTAMP WHERE session_id = ? AND status = 'active'",
        (session_id,),
    )
    conn.execute(
        "UPDATE queue_sessions SET status = 'archived', closed_at = CURRENT_TIMESTAMP "
        "WHERE id = ?",
        (session_id,),
    )


def _fill_new_queue(conn, new_id: int, entries: dict, carry: dict[int, int]) -> None:
    by_position = {position: entries[entry_id] for entry_id, position in carry.items()}
    for position in range(1, max(by_position, default=0) + 1):
        old = by_position.get(position)
        conn.execute(
            "INSERT INTO queue_entries (session_id, user_id, position, lab_count, planned_minutes, selected_labs) VALUES (?, ?, ?, ?, ?, ?)",
            (new_id, old["user_id"] if old else None, position, old['lab_count'] if old else None,
             old['planned_minutes'] if old else None, old['selected_labs'] if old else None),
        )
    # Старі записи залишаємо в історії як перенесені
    for entry_id in carry:
        conn.execute(
            "UPDATE queue_entries SET status = 'transferred' WHERE id = ?", (entry_id,)
        )
