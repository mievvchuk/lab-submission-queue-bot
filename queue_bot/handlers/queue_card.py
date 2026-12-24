"""Картка черги: одне повідомлення, короткий список і всі дії інлайн-кнопками.

Рівні клавіатури (callback ``queue:{sid}:{action}``):
основний → «🧪 Роботи і час» / «🔁 Обмін» / підтвердження виходу чи завершення.
Глибше одного підрівня картка не веде.
"""
import html

from aiogram.types import InlineKeyboardButton, InlineKeyboardMarkup

from queue_bot.handlers import ui
from queue_bot.handlers.common import format_queue, format_queue_pair_plan, session_names
from queue_bot.services import admins, attendance, lab_catalog, queue_lifecycle, queues, schedule

LEGEND = '⬆️ хоче вище · ⬇️ хоче нижче · 🔁 готовий до обміну · 📑 курсова (пріоритет)'
SWAP_PAGE_SIZE = 8


def _value(row, key, default=None):
    return row[key] if key in row.keys() and row[key] is not None else default


def is_consultation(session):
    # Предмет 7 у каталозі — консультаційний, навіть якщо чергу створили як пару.
    return session['queue_type'] == 'consultation' or session['subject_id'] == 7


def own_entry(conn, sid, uid, entries=None):
    rows = entries if entries is not None else queues.get_entries(conn, sid)
    return next((row for row in rows if _value(row, 'telegram_id') == uid), None)


def own_lab_details(row, definitions):
    """Короткий опис власних робіт: «ЛР №1, №2 · ≈15 хв із 80»."""
    numbers = lab_catalog.read_numbers(_value(row, 'selected_labs')) if definitions else None
    minutes = _value(row, 'planned_minutes')
    limits = {lab['number']: lab['max_minutes'] for lab in definitions or []}
    limit = sum(limits[n] for n in numbers) if numbers and all(n in limits for n in numbers) else None
    parts = []
    if numbers:
        parts.append('ЛР ' + lab_catalog.format_numbers(numbers))
    if minutes is not None:
        parts.append(f'≈{minutes} хв' + (f' із {limit}' if limit else ''))
    elif limit:
        parts.append(f'ліміт {limit} хв')
    return ' · '.join(parts)


def compact_entry(row, uid, definitions):
    """Один рядок учасника: номер, ім'я і щонайбільше одна позначка."""
    position = _value(row, 'position', '?')
    if not _value(row, 'full_name'):
        return f'{position}. <i>вільне місце</i>'
    name = html.escape(row['full_name'])
    if _value(row, 'telegram_id') == uid:
        details = own_lab_details(row, definitions)
        return f'👉 <b>{position}. {name}</b>' + (f' · {details}' if details else '')
    if _value(row, 'coursework_priority'):
        marker = '📑'
    elif _value(row, 'swap_wish') == 'higher':
        marker = '⬆️'
    elif _value(row, 'swap_wish') == 'lower':
        marker = '⬇️'
    elif _value(row, 'ready_to_swap'):
        marker = '🔁'
    else:
        marker = ''
    return f'{position}. {name}' + (f' {marker}' if marker else '')


def _status_line(entries, mine, lesson):
    occupied = [row for row in entries if _value(row, 'full_name')]
    if not mine:
        return f'У черзі: <b>{len(occupied)}</b> · ви не записані'
    if lesson and lesson.get('people_ahead') is not None:
        ahead = lesson['people_ahead']
    else:
        ahead = sum(1 for row in occupied if row['position'] < mine['position'])
    return f'📍 Ви <b>№{mine["position"]}</b> · перед вами {ahead} · у черзі {len(occupied)}'


def _lesson_lines(conn, session, lesson):
    if not lesson:
        from datetime import datetime
        from queue_bot.services.consultations import get_plan
        plan = get_plan(conn, session['id'])
        if plan and plan['status'] == 'pending':
            when = datetime.fromtimestamp(plan['starts_at'], schedule.UK_TZ).strftime('%d.%m о %H:%M')
            return [f'🕒 Консультація почнеться {when} · {plan["minutes"]} хв']
        return []
    label = 'Консультація йде' if is_consultation(session) else 'Здача на парі йде'
    line = f'⚡ <b>{label}</b>'
    if lesson['current_name']:
        line += ' · зараз здає ' + html.escape(lesson['current_name'])
    lines = [line]
    if lesson['own']:
        lines.append('🙋 Ваш стан: ' + attendance.LABELS[lesson['own']['state']])
    return lines


def _compact_list(entries, uid, definitions, lesson):
    if not entries:
        return ['Черга порожня.']
    lines = []
    previous = None
    ready = set(lesson['ready_ids']) if lesson else set()
    for row in attendance.display_entries(entries, lesson):
        if lesson:
            group = ('🟢 На місці' if row['id'] in ready else
                     '▫️ Вільні місця' if row['user_id'] is None else '⏸ Поки пропускаємо')
            if group != previous:
                lines.extend(['', f'<b>{group}</b>'])
                previous = group
        lines.append(compact_entry(row, uid, definitions))
    return lines


def card_text(conn, subjects, session, uid, *, details=False, note=''):
    sid = session['id']
    entries = queues.get_entries(conn, sid)
    lesson = attendance.view(conn, sid, uid)
    mine = own_entry(conn, sid, uid, entries)
    subject, teacher = session_names(subjects, session)
    icon = '💬' if is_consultation(session) else '📋'
    lines = [note, ''] if note else []
    lines.append(f'{icon} <b>{html.escape(subject)}</b> · {html.escape(teacher)}')
    if _value(session, 'lesson_title'):
        lines.append('Заняття: ' + html.escape(session['lesson_title']))
    if _value(session, 'description'):
        lines.append('<i>' + html.escape(session['description']) + '</i>')
    if session['status'] == 'archived':
        lines.append('📦 Черга в архіві')
    elif session['status'] in queue_lifecycle.NOTES:
        lines.append(queue_lifecycle.NOTES[session['status']])
    lines.append(_status_line(entries, mine, lesson))
    if summary := format_queue_pair_plan(session, subject, schedule.read_queue_pair_plans(conn)):
        lines.append(summary)
    lines.extend(_lesson_lines(conn, session, lesson))
    if details:
        from queue_bot.handlers.attendance import lesson_summary
        body = format_queue(subjects, session, entries, uid, lesson=lesson, conn=conn).split('\n')
        # Заголовок уже показано вище — лишаємо тільки список.
        start = next((i for i, line in enumerate(body) if line == ''), len(body))
        lines.extend(line for line in body[start:] if line != '📦 <b>Архів</b>')
        if summary := lesson_summary(conn, sid, uid).strip('\n'):
            lines.append(summary)
        lines.extend(['', '<i>' + LEGEND + '</i>'])
    else:
        lines.append('')
        lines.extend(_compact_list(entries, uid, lab_catalog.labs_for_session(session, conn=conn), lesson))
    return '\n'.join(line for line in lines if line is not None).strip()


def _button(text, sid, action):
    return InlineKeyboardButton(text=text, callback_data=f'queue:{sid}:{action}')


def _footer(conn, sid, uid, *, details):
    rows = [[_button('📋 Коротко' if details else 'ℹ️ Детальніше', sid, 'open' if details else 'details'),
             _button(ui.REFRESH, sid, 'details' if details else 'refresh')]]
    last = [_button(ui.BACK, sid, 'back')]
    if admins.is_admin(conn, uid):
        last.append(_button('🛡 Керувати', sid, 'admin'))
    rows.append(last)
    return rows


def main_keyboard(conn, session, uid, *, details=False):
    sid = session['id']
    rows = []
    if session['status'] != 'archived':
        lesson = attendance.view(conn, sid, uid)
        mine = own_entry(conn, sid, uid)
        labs = bool(lab_catalog.labs_for_session(session, conn=conn))
        if lesson and lesson['own'] and session['status'] != 'paused':
            from queue_bot.services.lesson_notifier import keyboard
            rows.extend(keyboard(lesson['own'], session_id=sid).inline_keyboard)
        elif mine:
            if is_consultation(session) and not _value(mine, 'selected_labs'):
                rows.append([_button('✅ Завершити консультацію', sid, 'endc')])
            else:
                rows.append([_button('✅ Позначити здані роботи', sid, 'complete')])
        elif session['status'] == 'open':
            rows.append([_button('➕ Стати в чергу', sid, 'join'), _button('🔢 Обрати місце', sid, 'pick')])
        if mine:
            rows.append(([_button('🧪 Роботи і час', sid, 'labs')] if labs else []) + [_button('🔁 Обмін', sid, 'swap')])
            finish = [_button('🏁 Завершити підхід', sid, 'finish')] if labs else []
            rows.append(finish + [_button('🚪 Вийти з черги', sid, 'leave')])
    return InlineKeyboardMarkup(inline_keyboard=rows + _footer(conn, sid, uid, details=details))


def labs_keyboard(sid):
    return InlineKeyboardMarkup(inline_keyboard=[
        [_button('🧪 Змінити лабораторні', sid, 'editlabs'), _button('⏱ Змінити час', sid, 'edittime')],
        [_button(ui.BACK, sid, 'open')]])


def swap_keyboard(sid, wish):
    higher = '⏸ Зняти «хочу вище»' if wish == 'higher' else '⬆️ Хочу вище'
    lower = '⏸ Зняти «хочу нижче»' if wish == 'lower' else '⬇️ Хочу нижче'
    return InlineKeyboardMarkup(inline_keyboard=[
        [_button('🔁 Запропонувати обмін', sid, 'swaplist')],
        [_button(higher, sid, 'higher'), _button(lower, sid, 'lower')],
        [_button(ui.BACK, sid, 'open')]])


def confirm_keyboard(sid, yes_text, yes_data):
    return InlineKeyboardMarkup(inline_keyboard=[
        [InlineKeyboardButton(text=yes_text, callback_data=yes_data)],
        [_button('⬅️ Ні, назад', sid, 'open')]])


def cancel_keyboard(sid):
    return InlineKeyboardMarkup(inline_keyboard=[[_button(ui.CANCEL, sid, 'open')]])


def swap_label(entry):
    marker = {'higher': ' ⬆️', 'lower': ' ⬇️'}.get(entry.get('swap_wish'), ' 🔁' if entry.get('ready_to_swap') else '')
    return f"{entry['position']}. {entry['full_name']}{marker}"


def sort_swap_candidates(candidates, my_position):
    """Спершу ті, чиє бажання збігається з обміном, потім усі з позначками, потім решта."""
    def key(entry):
        wish = entry.get('swap_wish')
        if (entry['position'] < my_position and wish == 'lower') or (entry['position'] > my_position and wish == 'higher'):
            return (0, entry['position'])
        if wish in ('higher', 'lower') or entry.get('ready_to_swap'):
            return (1, entry['position'])
        return (2, entry['position'])
    return sorted(candidates, key=key)


def swap_list_keyboard(sid, candidates, page):
    pages = max(1, (len(candidates) + SWAP_PAGE_SIZE - 1) // SWAP_PAGE_SIZE)
    page = max(1, min(page, pages))
    visible = candidates[(page - 1) * SWAP_PAGE_SIZE:page * SWAP_PAGE_SIZE]
    rows = [[_button(swap_label(entry), sid, f'swapto:{entry["id"]}')] for entry in visible]
    nav = []
    if page > 1:
        nav.append(_button(ui.PREV_PAGE, sid, f'swaplist:{page - 1}'))
    if pages > 1:
        nav.append(_button(f'{page}/{pages}', sid, f'swaplist:{page}'))
    if page < pages:
        nav.append(_button(ui.NEXT_PAGE, sid, f'swaplist:{page + 1}'))
    if nav:
        rows.append(nav)
    rows.append([_button(ui.BACK, sid, 'swap')])
    return InlineKeyboardMarkup(inline_keyboard=rows), visible, page
