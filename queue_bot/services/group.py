"""Склад групи для студентів: лише імена та підгрупи, без Telegram ID й оцінок."""
from queue_bot import config
from queue_bot.services import users
from queue_bot.services.errors import PermissionDenied


def overview(conn, telegram_id):
    user = users.get_user(conn, telegram_id)
    if not user:
        raise PermissionDenied('Спочатку зареєструйтесь у боті.')
    return {'name': config.STUDENT_GROUP, 'subgroup': user['subgroup'],
            'members': [{'name': row['full_name'], 'subgroup': row['subgroup'], 'is_me': row['id'] == user['id']}
                        for row in users.list_users(conn)]}
