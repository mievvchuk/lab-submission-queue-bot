"""Стани черги: відкрита → призупинена або закрита → архів.

Пауза зупиняє запис і виклики, закриття — лише запис: ті, хто вже в черзі, здають далі.
Місця студентів жоден із цих переходів не змінює."""
from queue_bot.services import attendance, queues
from queue_bot.services.admins import log_action, require_admin
from queue_bot.services.errors import BotError
from queue_bot.storage.database import transaction

STATUS_LABELS = {'open': 'Запис відкрито', 'paused': 'Призупинено', 'closed': 'Запис закрито', 'archived': 'В архіві'}
NOTES = {
    'paused': '⏸ <b>Чергу призупинено.</b> Місця збережено, виклики продовжаться після відновлення.',
    'closed': '🔒 <b>Запис закрито.</b> Черга для записаних триває.',
}
# Дія → з яких станів дозволена, новий стан, повідомлення учасникам.
ACTIONS = {
    'pause': (('open', 'closed'), 'paused', '⏸ Чергу призупинено. Ваше місце збережено.'),
    'resume': (('paused', 'closed'), 'open', '▶️ Чергу відновлено. Запис і виклики знову працюють.'),
    'close': (('open', 'paused'), 'closed', '🔒 Запис у чергу закрито. Ваше місце збережено.'),
}
MAX_DESCRIPTION = 300


def change(conn, actor, session_id, action):
    """Виконує перехід. Повертає (чи змінився стан, telegram_id учасників для сповіщення).

    Повторне натискання — не помилка: стан уже такий, тож нічого не змінюємо й не сповіщаємо."""
    if action not in ACTIONS:
        raise BotError('Невідома дія з чергою.')
    allowed, target, _ = ACTIONS[action]
    now = attendance.now_seconds()
    with transaction(conn):
        require_admin(conn, actor)
        session = queues._require_session(conn, session_id)
        if session['status'] == target:
            return False, []
        if session['status'] not in allowed:
            raise BotError('Стан черги вже змінився. Оновіть екран.')
        if session['status'] == 'paused':
            _shift_timers(conn, session, now)
        conn.execute('UPDATE queue_sessions SET status = ?, paused_at = ? WHERE id = ?',
                     (target, now if target == 'paused' else None, session_id))
        log_action(conn, actor, f'{action}_session', str(session_id))
        return True, _participants(conn, session_id)


def archive(conn, actor, session_id):
    """Завершує чергу: записи лишаються в історії, нових викликів не буде."""
    with transaction(conn):
        require_admin(conn, actor)
        queues._require_session(conn, session_id)
        people = _participants(conn, session_id)
        queues._archive(conn, session_id)
        log_action(conn, actor, 'archive_session', str(session_id))
    return people


def update_settings(conn, actor, session_id, *, description, capacity):
    if not isinstance(description, str) or len(description.strip()) > MAX_DESCRIPTION:
        raise BotError(f'Опис має містити не більше {MAX_DESCRIPTION} символів.')
    if capacity is not None and (type(capacity) is not int or not 1 <= capacity <= queues.MAX_POSITION):
        raise BotError('Ліміт учасників — від 1 до 100.')
    with transaction(conn):
        require_admin(conn, actor)
        queues._require_session(conn, session_id)
        conn.execute('UPDATE queue_sessions SET description = ?, capacity = ? WHERE id = ?',
                     (description.strip(), capacity, session_id))
        log_action(conn, actor, 'update_session', f'{session_id}: capacity={capacity}')


def _participants(conn, session_id):
    return [row['telegram_id'] for row in queues.get_entries(conn, session_id)
            if row['telegram_id'] and row['telegram_id'] > 0]


def _shift_timers(conn, session, now):
    """Час паузи не забирає хвилин ні у викликаного студента, ні в того, хто здає."""
    run = attendance.active_run(conn, session['id'], now=now)
    if not run or session['paused_at'] is None:
        return
    delta = max(0, now - max(session['paused_at'], run['started_at']))
    conn.execute('''UPDATE lesson_attendance SET deadline = deadline + ?,
        turn_due = CASE WHEN turn_due > 0 THEN turn_due + ? ELSE turn_due END WHERE run_id = ?''',
                 (delta, delta, run['id']))
    conn.execute('UPDATE lesson_runs SET started_at = started_at + ? WHERE id = ?', (delta, run['id']))
