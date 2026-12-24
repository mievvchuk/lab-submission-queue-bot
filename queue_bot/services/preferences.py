"""Особисті налаштування студента: необов'язкові сповіщення та згода на показ оцінок групі."""
from queue_bot.services import users
from queue_bot.services.errors import BotError, PermissionDenied

# Ключ збігається з назвою колонки в users, тому сторонні ключі до SQL не потрапляють.
PREFERENCES = {
    'notify_schedule': 'Розклад на завтра й залишок пар',
    'notify_swaps': 'Підказки про можливий обмін',
    'notify_labs': 'Нагадування про незакриті роботи щонеділі',
    'share_journal': 'Показувати мої оцінки в журналі групи',
}


def read(conn, telegram_id):
    user = users.get_user(conn, telegram_id)
    if not user:
        raise PermissionDenied('Спочатку зареєструйтесь у боті.')
    return {key: bool(user[key]) for key in PREFERENCES}


def update(conn, telegram_id, changes):
    if not isinstance(changes, dict) or not changes or any(
            key not in PREFERENCES or type(value) is not bool for key, value in changes.items()):
        raise BotError('Невідоме налаштування. Оновіть екран.')
    read(conn, telegram_id)
    columns = ', '.join(f'{key} = ?' for key in changes)
    conn.execute(f'UPDATE users SET {columns} WHERE telegram_id = ? AND deleted_at IS NULL',
                 (*changes.values(), telegram_id))
    return read(conn, telegram_id)
