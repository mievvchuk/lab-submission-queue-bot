"""Розділи «Мої лабораторні» та «Моя група». Маршрути реєструє navigation."""
import html
from zlib import crc32

from queue_bot.handlers import ui
from queue_bot.handlers.common import make_keyboard, show
from queue_bot.services import admins, group, lab_progress

# Самі оцінки в чаті не показуємо, лише стан роботи.
STATUSES = {'graded': ('✅', 'здано'), 'passed': ('✅', 'здано'), 'partial': ('🔸', 'здано частково'), 'missing': ('▫️', 'не здано')}


def _token(key):
    # Назва предмета не вміщається в callback_data, тому передаємо її контрольну суму.
    return f'{crc32(key.encode()):08x}'


def labs_content(conn, telegram_id, subjects, token=None):
    data = lab_progress.view(conn, telegram_id, subjects)
    subject = next((item for item in data['subjects'] if _token(item['key']) == token), None)
    if subject:
        lines = [f"🧪 <b>{html.escape(subject['name'])}</b>", f"Здано {subject['done']} з {subject['total']}", '']
        for work in subject['works']:
            icon, label = STATUSES[work['status']]
            lines.append(f"{icon} {html.escape(work['title'])} — {label}")
        return '\n'.join(lines), make_keyboard([[(ui.BACK, 'labs:list')]])
    if not data['subjects']:
        return ('🧪 <b>Мої лабораторні</b>\n\nПерелік робіт ще не налаштовано. Його додає староста.', None)
    rows = [[(f"{item['done']}/{item['total']} · {item['name']}", f"labs:{_token(item['key'])}")] for item in data['subjects']]
    return (f"🧪 <b>Мої лабораторні</b>\nЦього семестру здано {data['done']} з {data['total']}.\n\n"
            'Оберіть предмет, щоб побачити кожну роботу.', make_keyboard(rows))


def group_content(conn, telegram_id):
    data = group.overview(conn, telegram_id)
    lines = [f"👥 <b>{html.escape(data['name'])}</b> · {len(data['members'])}"]
    titles = {1: '1 підгрупа', 2: '2 підгрупа', None: 'Підгрупу не обрано'}
    for subgroup, title in titles.items():
        members = [member for member in data['members'] if member['subgroup'] == subgroup]
        if members:
            lines.extend(['', f'<b>{title}</b>' + (' — ваша' if subgroup and subgroup == data['subgroup'] else '')])
            lines.extend(f"{number}. {html.escape(member['name'])}" + (f" — {member['role'].lower()}" if member['role'] else '') + (' — це ви' if member['is_me'] else '')
                         for number, member in enumerate(members, 1))
    markup = make_keyboard([[('🛡 Керувати чергами', 'aqlist:1')]]) if admins.is_admin(conn, telegram_id) else None
    return '\n'.join(lines), markup


async def open_labs(message, state, conn, subjects):
    await state.clear()
    text, markup = labs_content(conn, message.from_user.id, subjects)
    await message.answer(text, reply_markup=markup)


async def labs_callback(callback, conn, subjects):
    await callback.answer()
    await show(callback, *labs_content(conn, callback.from_user.id, subjects, callback.data.split(':', 1)[1]))


async def open_group(message, state, conn):
    await state.clear()
    text, markup = group_content(conn, message.from_user.id)
    await message.answer(text, reply_markup=markup)
