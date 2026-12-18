import uuid
from copy import deepcopy
from functools import wraps

from queue_bot.services.errors import BotError
from queue_bot.storage import catalog
from queue_bot.storage.database import transaction


def load_subjects(conn) -> list[dict]:
    items = catalog.subjects(conn)
    validate_subjects(items)
    return items


def _persist(change):
    """Publish changes to the shared in-memory list only after a successful commit."""
    @wraps(change)
    def apply(conn, subjects, *args, **kwargs):
        updated = deepcopy(subjects)
        result = change(conn, updated, *args, **kwargs)
        validate_subjects(updated)
        with transaction(conn):
            conn.execute("LOCK TABLE catalog_subjects IN SHARE ROW EXCLUSIVE MODE")
            current = catalog.subjects(conn)
            if current and current != subjects:
                raise BotError("Каталог змінився. Оновіть дані перед редагуванням.")
            catalog.save_changes(conn, current, updated)
        subjects[:] = updated
        return result
    return apply


def validate_subjects(subjects: list[dict]) -> None:
    if not isinstance(subjects, list):
        raise ValueError("Invalid subject catalog")
    subject_ids = set()
    teacher_names = {}  # id викладача -> ім'я (один id = одна людина)
    for subject in subjects:
        if subject["id"] in subject_ids:
            raise ValueError(f"Duplicate subject id {subject['id']}")
        subject_ids.add(subject["id"])
        if not subject["teachers"]:
            raise ValueError(f"Subject {subject['name']} has no teachers")
        for teacher in subject["teachers"]:
            known = teacher_names.setdefault(teacher["id"], teacher["name"])
            if known != teacher["name"]:
                raise ValueError(f"Teacher id {teacher['id']} has two names")


def active_subjects(subjects: list[dict]) -> list[dict]:
    """Предмети поточного семестру: для архівних черги не створюються."""
    return [s for s in subjects if not s.get("archived")]


def find_subject(subjects: list[dict], subject_id: int) -> dict | None:
    return next((s for s in subjects if s["id"] == subject_id), None)


def find_teacher(subject: dict, teacher_id: int) -> dict | None:
    return next((t for t in subject["teachers"] if t["id"] == teacher_id), None)


def list_all_teachers(subjects: list[dict]) -> list[dict]:
    """Повертає список усіх унікальних викладачів групи."""
    seen = {}
    for s in subjects:
        for t in s.get("teachers", []):
            if t["id"] not in seen:
                seen[t["id"]] = {"id": t["id"], "name": t["name"]}
    return [seen[k] for k in sorted(seen.keys())]


def resolve_or_create_teacher(subjects: list[dict], teacher_name: str) -> dict:
    """Знаходить існуючого викладача за ПІБ (щоб зберегти єдиний ID) або створює новий ID."""
    clean = (teacher_name or "").strip()
    if len(clean) < 3 or len(clean) > 60:
        raise BotError("ПІБ викладача має містити від 3 до 60 символів.")
    for s in subjects:
        for t in s.get("teachers", []):
            if t["name"].lower() == clean.lower():
                return {"id": t["id"], "name": t["name"]}
    max_id = max((t["id"] for s in subjects for t in s.get("teachers", [])), default=0)
    return {"id": max_id + 1, "name": clean}


@_persist
def add_teacher_to_subject(
    conn,
    subjects: list[dict],
    subject_id: int,
    teacher_name: str,
) -> dict:
    """Прикріплює викладача до предмету (безпечно використовує існуючий ID або створює новий)."""
    sub = find_subject(subjects, subject_id)
    if not sub:
        raise BotError("Предмет не знайдено.")
    teacher = resolve_or_create_teacher(subjects, teacher_name)
    if any(t["id"] == teacher["id"] or t["name"].lower() == teacher["name"].lower() for t in sub["teachers"]):
        raise BotError(f"Викладач «{teacher['name']}» вже прикріплений до предмета «{sub['name']}».")
    sub["teachers"].append(teacher)
    return teacher


@_persist
def add_new_subject(
    conn,
    subjects: list[dict],
    subject_name: str,
    teacher_name: str,
) -> dict:
    """Додає новий предмет із першим викладачем."""
    clean_sub = (subject_name or "").strip()
    if len(clean_sub) < 2 or len(clean_sub) > 80:
        raise BotError("Назва предмета має містити від 2 до 80 символів.")
    if any(s["name"].lower() == clean_sub.lower() for s in subjects):
        raise BotError(f"Предмет «{clean_sub}» вже існує.")
    teacher = resolve_or_create_teacher(subjects, teacher_name)
    new_id = max((s["id"] for s in subjects), default=0) + 1
    new_sub = {"id": new_id, "name": clean_sub, "teachers": [teacher]}
    subjects.append(new_sub)
    return new_sub


@_persist
def rename_subject(
    conn,
    subjects: list[dict],
    subject_id: int,
    new_name: str,
) -> dict:
    """Перейменовує предмет (тільки для власника бота)."""
    clean_name = (new_name or "").strip()
    if len(clean_name) < 2 or len(clean_name) > 80:
        raise BotError("Назва предмета має містити від 2 до 80 символів.")
    sub = find_subject(subjects, subject_id)
    if not sub:
        raise BotError("Предмет не знайдено.")
    if any(s["id"] != subject_id and s["name"].lower() == clean_name.lower() for s in subjects):
        raise BotError(f"Предмет з назвою «{clean_name}» вже існує.")
    sub["name"] = clean_name
    return sub


@_persist
def remove_teacher_from_subject(
    conn,
    subjects: list[dict],
    subject_id: int,
    teacher_id: int,
) -> dict:
    """Відкріплює викладача від предмету (тільки для власника бота)."""
    sub = find_subject(subjects, subject_id)
    if not sub:
        raise BotError("Предмет не знайдено.")
    if len(sub["teachers"]) <= 1:
        raise BotError("У предмета має залишитися щонайменше один викладач. Спочатку додайте іншого або видаліть увесь предмет.")
    teacher = find_teacher(sub, teacher_id)
    if not teacher:
        raise BotError("Викладача не знайдено у цьому предметі.")
    sub["teachers"] = [t for t in sub["teachers"] if t["id"] != teacher_id]
    return teacher


@_persist
def delete_subject(
    conn,
    subjects: list[dict],
    subject_id: int,
) -> dict:
    """Видаляє предмет зі списку (тільки для власника бота)."""
    if len(subjects) <= 1:
        raise BotError("Не можна видалити останній предмет у боті.")
    sub = find_subject(subjects, subject_id)
    if not sub:
        raise BotError("Предмет не знайдено.")
    subjects.remove(sub)
    return sub


@_persist
def _set_archived(conn, subjects: list[dict], subject_id: int, archived: bool) -> dict:
    sub = find_subject(subjects, subject_id)
    if not sub:
        raise BotError("Предмет не знайдено.")
    if bool(sub.get("archived")) == archived:
        raise BotError(f"Предмет «{sub['name']}» уже {'в архіві' if archived else 'активний'}.")
    if archived:
        sub["archived"] = True
    else:
        sub.pop("archived", None)
    return sub


def set_subject_archived(conn, actor_id: int, subjects: list[dict], subject_id: int, archived: bool) -> int:
    """Переносить предмет в архів або повертає з нього.

    Під час архівації відкриті черги предмета закриваються й ідуть в історію.
    Повертає кількість закритих черг."""
    from queue_bot.services import queues
    from queue_bot.services.admins import log_action, require_admin
    with transaction(conn):
        require_admin(conn, actor_id)
        closed = 0
        if archived:
            rows = conn.execute(
                "SELECT id FROM queue_sessions WHERE subject_id = ? AND status IN ('open', 'closed') FOR UPDATE",
                (subject_id,),
            ).fetchall()
            for row in rows:
                queues._archive(conn, row["id"])
            closed = len(rows)
        # Каталог змінюємо останнім: якщо збереження впаде, закриття черг теж відкотиться.
        _set_archived(conn, subjects, subject_id, archived)
        log_action(conn, actor_id, "archive_subject" if archived else "restore_subject", str(subject_id))
    return closed


def _load_requests(conn) -> dict:
    return catalog.requests(conn)


def create_subject_request(
    conn,
    user_telegram_id: int,
    user_name: str,
    req_type: str,
    subject_id: int | None,
    subject_name: str,
    teacher_name: str,
) -> dict:
    """Створює заявку від студента на додавання викладача або предмета."""
    req_id = str(uuid.uuid4())[:8]
    item = {
        "id": req_id,
        "user_telegram_id": user_telegram_id,
        "user_name": user_name,
        "type": req_type,  # 'add_teacher' або 'add_subject'
        "subject_id": subject_id,
        "subject_name": subject_name.strip(),
        "teacher_name": teacher_name.strip(),
        "status": "pending",
    }
    catalog.insert_requests(conn, [item])
    return item


def get_subject_request(conn, req_id: str) -> dict | None:
    row = conn.execute("SELECT * FROM catalog_requests WHERE id=?", (req_id,)).fetchone()
    return dict(row) if row else None


def update_subject_request_status(conn, req_id: str, status: str) -> dict | None:
    row = conn.execute("UPDATE catalog_requests SET status=? WHERE id=? RETURNING *",
                       (status, req_id)).fetchone()
    return dict(row) if row else None
