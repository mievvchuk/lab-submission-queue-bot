"""Склад групи для студентів: імена, підгрупи та посади, без Telegram ID й оцінок."""
from queue_bot import config
from queue_bot.services import admins, users
from queue_bot.services.errors import PermissionDenied


def overview(conn, telegram_id):
    user = users.get_user(conn, telegram_id)
    if not user:
        raise PermissionDenied('Спочатку зареєструйтесь у боті.')
    roles = {row['telegram_id']: admins.ROLES.get(row['role']) for row in admins.list_admins(conn)}
    return {'name': config.STUDENT_GROUP, 'subgroup': user['subgroup'],
            'members': [{'name': row['full_name'], 'subgroup': row['subgroup'],
                         'role': roles.get(row['telegram_id']), 'is_me': row['id'] == user['id']}
                        for row in users.list_users(conn)]}
