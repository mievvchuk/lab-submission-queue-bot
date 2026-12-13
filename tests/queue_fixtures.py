"""Database observations and setup for scenarios without public bot actions."""
import sqlite3

from queue_bot.services import queues
from queue_bot.storage.database import transaction


def get_history(conn: sqlite3.Connection, session_id: int) -> list[sqlite3.Row]:
    return conn.execute(
        """SELECT e.status, e.completed_at, e.lab_count, e.planned_minutes, e.labs_passed,
                  e.selected_labs, e.passed_labs, u.full_name FROM queue_entries e
           JOIN users u ON u.id = e.user_id
           WHERE e.session_id = ? AND e.status != 'active' ORDER BY e.id""",
        (session_id,),
    ).fetchall()


def close_signup(conn, session_id):
    conn.execute("UPDATE queue_sessions SET status = 'closed' WHERE id = ?", (session_id,))


def swap_entries(conn, first, second):
    with transaction(conn):
        return queues._swap_entries_in_transaction(conn, first, second)
