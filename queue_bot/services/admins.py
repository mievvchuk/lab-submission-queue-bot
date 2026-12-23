from queue_bot.storage.database import Database, Row, transaction
from queue_bot.services.errors import BotError, PermissionDenied


def is_admin(conn: Database, telegram_id: int) -> bool:
    row = conn.execute("SELECT 1 FROM admins WHERE telegram_id = ?", (telegram_id,)).fetchone()
    return row is not None


def get_owner_ids(conn: Database | None = None) -> set[int]:
    """Власника визначає лише серверний OWNER_ID.

    Без нього (локальний запуск, тести) власником вважається перший адміністратор."""
    from queue_bot import config
    if config.OWNER_ID > 0 or conn is None:
        return {config.OWNER_ID}
    row = conn.execute("SELECT telegram_id FROM admins ORDER BY id ASC LIMIT 1").fetchone()
    return {row["telegram_id"]} if row else set()


def is_owner(conn: Database | None, telegram_id: int) -> bool:
    return telegram_id in get_owner_ids(conn)


def require_owner(conn: Database | None, telegram_id: int) -> None:
    if not is_owner(conn, telegram_id):
        raise PermissionDenied("Ця функція доступна лише головному адміністратору (власнику бота).")


def require_admin(conn: Database, telegram_id: int) -> None:
    """Серверна перевірка ролі: викликається в кожній адмін-операції."""
    if not is_admin(conn, telegram_id):
        raise PermissionDenied("У вас немає прав адміністратора.")


def log_action(conn: Database, admin_id: int, action: str, details: str = "") -> None:
    conn.execute(
        "INSERT INTO admin_log (admin_telegram_id, action, details) VALUES (?, ?, ?)",
        (admin_id, action, details),
    )


def list_admins(conn: Database) -> list[Row]:
    return conn.execute(
        """SELECT a.telegram_id, u.full_name FROM admins a
           LEFT JOIN users u ON u.telegram_id = a.telegram_id ORDER BY a.id"""
    ).fetchall()


def init_admins(conn: Database, initial_ids: list[int]) -> None:
    """Початкові адміни створюються лише якщо в базі немає жодного."""
    with transaction(conn):
        if conn.execute("SELECT COUNT(*) FROM admins").fetchone()[0] > 0:
            return
        for telegram_id in initial_ids:
            conn.execute("INSERT INTO admins (telegram_id) VALUES (?)", (telegram_id,))


def ensure_owner(conn: Database) -> None:
    """Під час запуску повертає власнику з OWNER_ID права та знімає помилкове блокування."""
    from queue_bot import config
    if config.OWNER_ID <= 0:
        return
    with transaction(conn):
        restored = conn.execute(
            "INSERT INTO admins (telegram_id) VALUES (?) ON CONFLICT (telegram_id) DO NOTHING",
            (config.OWNER_ID,),
        ).rowcount
        unblocked = conn.execute(
            "UPDATE users SET is_blocked = FALSE, banned_until = NULL WHERE telegram_id = ? AND is_blocked",
            (config.OWNER_ID,),
        ).rowcount
        if restored or unblocked:
            log_action(conn, config.OWNER_ID, "restore_owner", f"admin={restored}, unblocked={unblocked}")


def add_admin(conn: Database, actor_id: int, new_id: int) -> None:
    with transaction(conn):
        require_owner(conn, actor_id)
        if is_admin(conn, new_id):
            raise BotError("Цей користувач уже є адміністратором.")
        conn.execute(
            "INSERT INTO admins (telegram_id, added_by) VALUES (?, ?)", (new_id, actor_id)
        )
        log_action(conn, actor_id, "add_admin", str(new_id))


def remove_admin(conn: Database, actor_id: int, target_id: int) -> None:
    with transaction(conn):
        require_owner(conn, actor_id)
        if is_owner(conn, target_id):
            raise BotError("Не можна забрати права у власника бота.")
        if not is_admin(conn, target_id):
            raise BotError("Цей користувач не є адміністратором.")
        conn.execute("DELETE FROM admins WHERE telegram_id = ?", (target_id,))
        log_action(conn, actor_id, "remove_admin", str(target_id))
