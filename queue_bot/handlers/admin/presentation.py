"""Admin presentation handlers."""
from queue_bot.handlers import ui
from queue_bot.handlers.common import make_keyboard
from queue_bot.services import schedule

from .common import (
    AdminUserState,
    BotError,
    FSMContext,
    Message,
    ReplyKeyboardMarkup,
    config,
    format_entry,
    format_queue,
    get_admin_users_menu,
    get_paginated_reply_keyboard,
    html,
    make_reply_keyboard,
    paginate,
    queues,
    session_names,
    users,
)


def get_open_session(conn, session_id: int):
    session = queues.get_session(conn, session_id)
    if session is None or session["status"] == "archived":
        raise BotError("Ця черга вже завершена або не існує.")
    return session



def _aq(sid, text, action):
    return (text, f'aq:{sid}:{action}')


def admin_queue_keyboard(session, *, active=False, scheduled=False):
    """Керування чергою: основні дії зверху, видалення окремо внизу."""
    sid = session['id']
    rows = []
    if session['queue_type'] == 'consultation':
        if active:
            rows.append([_aq(sid, '⏹ Зупинити консультацію', 'cstop')])
        elif scheduled:
            rows.append([_aq(sid, '✏️ Змінити запуск', 'cedit'), _aq(sid, '❌ Скасувати запуск', 'ccancel')])
        else:
            rows.append([_aq(sid, '▶️ Запустити консультацію', 'cstart')])
    status = session['status']
    signup = [_aq(sid, '▶️ Відновити чергу', 'resume')] if status == 'paused' else [_aq(sid, '⏸ Призупинити', 'pause')]
    signup.append(_aq(sid, '🔓 Відкрити запис', 'resume') if status == 'closed' else _aq(sid, '🔒 Закрити запис', 'close'))
    rows.append(signup)
    rows += [
        [_aq(sid, '➕ Додати студентів', 'add'), _aq(sid, '👥 Студенти й порядок', 'students')],
        [_aq(sid, '👁 Як бачить студент', 'student'), _aq(sid, ui.REFRESH, 'refresh')],
        [_aq(sid, ui.BACK, 'list')],
        [_aq(sid, '📦 Завершити чергу', 'archive')],
        [_aq(sid, '🗑 Видалити чергу', 'delete')],
    ]
    return make_keyboard(rows)


async def open_admin_queue_manager(message: Message, conn, subjects, session_id: int, note: str = "", state=None, *,
                                   refresh=False, edit_message=None, markup=None):
    """Картка керування чергою — одне повідомлення з інлайн-кнопками."""
    if state is not None:
        from queue_bot.handlers.navigation import AdminNavigation
        await state.set_state(AdminNavigation.queue)
        await state.update_data(session_id=session_id, ui_mode='admin')
    session = get_open_session(conn, session_id)
    entries = queues.get_entries(conn, session_id)
    from queue_bot.services import attendance, consultations
    text = '🛡 <b>Керування чергою</b>\n' + format_queue(
        subjects, session, entries, show_id=True, lesson=attendance.view(conn, session_id, message.from_user.id),
        pair_plans=schedule.read_queue_pair_plans(conn), conn=conn,
    )
    from queue_bot.handlers.attendance import lesson_summary
    text += lesson_summary(conn, session_id, message.from_user.id)
    plan = consultations.get_plan(conn, session_id) if session['queue_type'] == 'consultation' else None
    if plan and plan['status'] in ('expired', 'cancelled'):
        text += '\n\nЗапланований запуск не відбувся. За потреби заплануйте консультацію ще раз.'
    if note:
        text = f"{note}\n\n{text}"
    if markup is None:
        markup = admin_queue_keyboard(session, active=bool(attendance.active_run(conn, session_id)),
                                      scheduled=bool(plan and plan['status'] == 'pending'))
    from queue_bot.handlers import queue_messages
    uid = message.from_user.id
    if (refresh or edit_message is not None) and await queue_messages.refresh(
            message, conn, uid, session_id, 'admin', text, markup=markup, target=edit_message):
        return
    sent = await message.answer(text, reply_markup=markup)
    queue_messages.remember(conn, sent, uid, session_id, 'admin')


STUDENTS_PAGE_SIZE = 8


async def open_admin_student_list(message: Message, conn, subjects, session_id: int, note: str = "", page: int = 1,
                                  *, edit_message=None):
    session = get_open_session(conn, session_id)
    entries = queues.get_entries(conn, session_id)
    from queue_bot.services import attendance
    lesson = attendance.view(conn, session_id, message.from_user.id)
    entries = attendance.display_entries(entries, lesson)
    if not entries:
        await open_admin_queue_manager(message, conn, subjects, session_id, note="У черзі немає студентів.",
                                       edit_message=edit_message)
        return
    page_entries, cur_page, total_pages = paginate(entries, page, per_page=STUDENTS_PAGE_SIZE)
    rows = []
    for entry in page_entries:
        name = entry['full_name'] or 'вільне місце'
        rows.append([(f"{entry['position']}. {name}", f"ae:{entry['id']}:open")])
    nav = []
    if cur_page > 1:
        nav.append(_aq(session_id, ui.PREV_PAGE, f'students:{cur_page - 1}'))
    if total_pages > 1:
        nav.append(_aq(session_id, f'{cur_page}/{total_pages}', f'students:{cur_page}'))
    if cur_page < total_pages:
        nav.append(_aq(session_id, ui.NEXT_PAGE, f'students:{cur_page + 1}'))
    if nav:
        rows.append(nav)
    rows.append([_aq(session_id, ui.BACK, 'open')])
    subject, teacher = session_names(subjects, session)
    text = f"👥 <b>Студенти в черзі</b>\n{html.escape(subject)} · {html.escape(teacher)}\n\nОберіть студента, щоб змінити місце чи позначити здачу."
    if note:
        text = f"{note}\n\n{text}"
    from queue_bot.handlers.common import replace_or_send
    await replace_or_send(message, text, make_keyboard(rows), edit_message)


def admin_student_keyboard(entry, user, run=None):
    """Дії зі студентом, згруповані за змістом; видалення — окремо внизу."""
    eid = entry['id']
    def b(text, action):
        return (text, f'ae:{eid}:{action}')
    rows = [[b('⬆️ Вище', 'up'), b('⬇️ Нижче', 'down'), b('🔢 На місце…', 'num')],
            [b('⏬ У кінець черги', 'end')],
            [b('✅ Позначити «Здав»', 'passed')]]
    if user:
        rows.append([b("✏️ Ім'я", 'name'), b('🟢 Розблокувати' if user['is_blocked'] else '⛔ Заблокувати', 'block'),
                     b('⏳ Бан', 'ban')])
    if run:
        rows.append([(label, f'attadmin:{eid}:{run["id"]}:{action}') for label, action in
                     [('📣 Викликати', 'call'), ('🙋 На місці', 'present')]])
        rows.append([(label, f'attadmin:{eid}:{run["id"]}:{action}') for label, action in
                     [('⏭ Пропустити', 'skipped'), ('🏁 Завершити підхід', 'finish')]])
    rows.append([b(ui.BACK, 'list')])
    rows.append([b('❌ Прибрати з черги', 'remove')])
    return make_keyboard(rows)


async def open_admin_student_manager(message: Message, conn, subjects, entry_id: int, note: str = "", *, edit_message=None):
    entry = queues.get_entry(conn, entry_id)
    if entry is None or entry["status"] != "active":
        raise BotError("Запис не знайдено або він уже неактивний.")
    session = get_open_session(conn, entry["session_id"])
    subject, teacher = session_names(subjects, session)
    user = conn.execute("SELECT * FROM users WHERE id = ?", (entry["user_id"],)).fetchone() if entry["user_id"] else None
    user_name = html.escape(user["full_name"]) if user else "вільне місце"
    tg_info = f" <code>[ID: {user['telegram_id']}]</code>" if user and user["telegram_id"] and user["telegram_id"] > 0 else ""
    lines = [f"👤 <b>{user_name}</b>{tg_info}",
             f"📋 {html.escape(subject)} · {html.escape(teacher)}",
             f"📍 Місце в черзі: <b>{entry['position']}</b>"]
    if user and user["is_blocked"]:
        lines.append("⛔ Заблокований")
    from queue_bot.services import attendance
    run = attendance.active_run(conn, entry['session_id'])
    if run:
        lines.append("⚡ Іде здача — можна змінити готовність студента.")
    text = "\n".join(lines)
    if note:
        text = f"{note}\n\n{text}"
    from queue_bot.handlers.common import replace_or_send
    await replace_or_send(message, text, admin_student_keyboard(entry, user, run), edit_message)


def format_user_card(user) -> str:
    is_placeholder = bool(user["telegram_id"] and user["telegram_id"] < 0)
    tg_status = "ще не прив’язано" if is_placeholder else "прив’язано"
    user = dict(user)
    status_text = "⛔ заблокований" if user.get("is_blocked") else "активний"
    if user.get('is_blocked') and user.get('banned_until'):
        from datetime import datetime
        from zoneinfo import ZoneInfo
        until = datetime.fromisoformat(user['banned_until']).astimezone(ZoneInfo(config.TIMEZONE))
        status_text = f'⏳ бан до {until:%d.%m.%Y %H:%M} (за Києвом)'
    lines = [
        "👤 <b>Користувач</b>",
        "",
        f"ПІБ: <b>{html.escape(user['full_name'])}</b>",
        f"Telegram: {tg_status}",
    ]
    if not is_placeholder and user["telegram_id"] and user["telegram_id"] > 0:
        lines.append(f"Telegram ID: <code>{user['telegram_id']}</code>")
    lines.append(f"Статус: {status_text}")
    return "\n".join(lines)



async def send_user_rows(message, users_list, title, back_text):
    user_buttons = [f"👤 #{u['id']} {u['full_name']}" for u in users_list]
    row_pairs = [[label] for label in user_buttons]
    markup = make_reply_keyboard(row_pairs + [[back_text]])
    lines = [title, ''] + [f"{index}. {html.escape(user['full_name'])}" for index, user in enumerate(users_list, 1)]
    # Send every name immediately, without page controls. Split only if a long
    # roster exceeds Telegram's message limit; numbering stays continuous.
    chunks, chunk = [], ''
    for line in lines:
        candidate = chunk + ('\n' if chunk else '') + line
        if len(candidate.encode('utf-16-le')) // 2 > 3900:
            chunks.append(chunk)
            chunk = line
        else:
            chunk = candidate
    if chunk:
        chunks.append(chunk)
    for index, text in enumerate(chunks):
        await message.answer(text, reply_markup=markup if index == len(chunks) - 1 else None)


async def show_users_list(message: Message, state: FSMContext, conn):
    users_list = users.list_users(conn)
    await state.set_state(AdminUserState.browsing_users)
    if not users_list:
        await message.answer("Користувачів у базі ще немає.", reply_markup=get_admin_users_menu())
        return
    await send_user_rows(message, users_list, f"👥 <b>Користувачі</b> · Усього: {len(users_list)}", ui.BACK)
