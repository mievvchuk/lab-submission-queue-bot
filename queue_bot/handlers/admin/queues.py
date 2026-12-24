"""Admin queues handlers."""
from queue_bot.handlers import ui
from queue_bot.handlers.common import format_queue_list_pair_plans
from queue_bot.services import queue_lifecycle

from .common import (
    AdminOrderState,
    AdminPanelState,
    BotError,
    FSMContext,
    Message,
    get_paginated_reply_keyboard,
    html,
    make_reply_keyboard,
    notify_next_students,
    paginate,
    queue_label,
    queues,
    re,
    users,
)


QUEUES_PAGE_SIZE = 8


async def _show_active_queues(message, state, conn, subjects, page, *, edit_message=None):
    """Список активних черг — інлайн-кнопками під одним повідомленням."""
    from queue_bot.handlers.common import make_keyboard, queue_button_label, replace_or_send
    sessions = queues.list_sessions(conn, queues.UNFINISHED)
    await state.set_state(AdminPanelState.select_queue_for_view)
    pages = max(1, (len(sessions) + QUEUES_PAGE_SIZE - 1) // QUEUES_PAGE_SIZE)
    page = max(1, min(page, pages))
    await state.update_data(page=page, ui_mode='admin')
    page_sessions = sessions[(page - 1) * QUEUES_PAGE_SIZE:page * QUEUES_PAGE_SIZE]
    rows = [[(queue_button_label(subjects, session), f"aq:{session['id']}:open")] for session in page_sessions]
    nav = []
    if page > 1:
        nav.append((ui.PREV_PAGE, f'aqlist:{page - 1}'))
    if pages > 1:
        nav.append((f'{page}/{pages}', f'aqlist:{page}'))
    if page < pages:
        nav.append((ui.NEXT_PAGE, f'aqlist:{page + 1}'))
    if nav:
        rows.append(nav)
    rows.append([("➕ Створити чергу", "findnew"), ("📚 Предмети та викладачі", "aqsubjects")])
    text = "📋 <b>Керування чергами</b>\n"
    text += "Оберіть чергу." if sessions else "Активних черг немає."
    if summaries := format_queue_list_pair_plans(conn, page_sessions, subjects):
        text += "\n" + summaries
    await replace_or_send(message, text, make_keyboard(rows), edit_message)


async def admin_pick_active_queues(message: Message, state: FSMContext, conn, subjects):
    await state.clear()
    await _show_active_queues(message, state, conn, subjects, 1)


async def admin_queue_list_callback(callback, state, conn, subjects):
    from queue_bot.handlers.common import as_user
    await callback.answer()
    if callback.data == 'aqsubjects':
        from .subjects import admin_view_subjects_menu
        await admin_view_subjects_menu(as_user(callback), state, conn, subjects)
        return
    page = callback.data.split(':')[1]
    await _show_active_queues(as_user(callback), state, conn, subjects, int(page) if page.isdigit() else 1,
                              edit_message=callback.message)


async def admin_queue_callback(callback, state, conn, subjects):
    """Кнопки картки керування чергою: ``aq:{sid}:{дія}``."""
    from queue_bot.handlers.common import as_user
    from .presentation import admin_queue_keyboard, get_open_session, open_admin_queue_manager, open_admin_student_list
    from queue_bot.handlers.navigation import AdminNavigation
    parts = callback.data.split(':')
    if len(parts) < 3 or not parts[1].isdigit():
        raise BotError('Кнопка застаріла. Відкрийте чергу знову.')
    sid, action, arg = int(parts[1]), parts[2], parts[3] if len(parts) > 3 else ''
    message = as_user(callback)
    await callback.answer()
    if action == 'list':
        page = (await state.get_data()).get('page', 1)
        await state.clear()
        await _show_active_queues(message, state, conn, subjects, page, edit_message=callback.message)
        return
    get_open_session(conn, sid)
    await state.clear()
    await state.set_state(AdminNavigation.queue)
    await state.update_data(session_id=sid, ui_mode='admin')
    edit = dict(edit_message=callback.message)
    if action in ('open', 'refresh'):
        await open_admin_queue_manager(message, conn, subjects, sid, state=state, **edit)
    elif action == 'student':
        from queue_bot.handlers.student import open_queue_screen, select_queue
        await select_queue(state, sid)
        await open_queue_screen(message, conn, subjects, sid, **edit)
    elif action == 'add':
        await admin_click_add_students(message, state, conn, subjects, **edit)
    elif action == 'students':
        await state.set_state(AdminOrderState.picking_student)
        page = int(arg) if arg.isdigit() else 1
        await state.update_data(students_page=page)
        await open_admin_student_list(message, conn, subjects, sid, page=page, **edit)
    elif action in queue_lifecycle.ACTIONS:
        from queue_bot.handlers.common import notify_queue_state
        changed, people = queue_lifecycle.change(conn, callback.from_user.id, sid, action)
        await open_admin_queue_manager(message, conn, subjects, sid, state=state, **edit)
        if changed:
            await notify_queue_state(callback.bot, conn, subjects, sid, action, people)
    elif action == 'archive':
        from queue_bot.handlers.common import make_keyboard
        await open_admin_queue_manager(
            message, conn, subjects, sid, state=state, **edit,
            note="📦 <b>Завершити чергу?</b>\nУсі, хто ще не здав, вийдуть із неї. Історія збережеться.",
            markup=make_keyboard([[('📦 Так, завершити', f'aq:{sid}:archiveok')], [(ui.BACK, f'aq:{sid}:open')]]))
    elif action == 'archiveok':
        queue_lifecycle.archive(conn, callback.from_user.id, sid)
        await state.clear()
        await _show_active_queues(message, state, conn, subjects, 1, **edit)
    elif action == 'delete':
        from queue_bot.handlers.common import make_keyboard
        session = get_open_session(conn, sid)
        await open_admin_queue_manager(
            message, conn, subjects, sid, state=state, **edit,
            note=f"🗑 <b>Видалити чергу {html.escape(queue_label(subjects, session))}?</b>\n"
                 "Усі записи та історію буде видалено безповоротно.",
            markup=make_keyboard([[('🗑 Так, видалити', f'aq:{sid}:deleteok')], [(ui.BACK, f'aq:{sid}:open')]]))
    elif action == 'deleteok':
        queues.delete_session(conn, callback.from_user.id, sid)
        await state.clear()
        await _show_active_queues(message, state, conn, subjects, 1, **edit)
    elif action in ('cstart', 'cedit', 'ccancel', 'cstop'):
        from queue_bot.handlers import consultations
        handler = {'cstart': consultations.choose_method, 'cedit': consultations.choose_method,
                   'ccancel': consultations.cancel_plan, 'cstop': consultations.ask_stop}[action]
        import inspect
        params = inspect.signature(handler).parameters
        await handler(message, state, conn, **({'subjects': subjects} if 'subjects' in params else {}))
    else:
        raise BotError('Кнопка застаріла. Відкрийте чергу знову.')


async def admin_entry_callback(callback, state, conn, subjects):
    """Кнопки картки студента в черзі: ``ae:{entry_id}:{дія}``."""
    from queue_bot.handlers.common import as_user
    from .presentation import open_admin_student_list, open_admin_student_manager
    parts = callback.data.split(':')
    if len(parts) != 3 or not parts[1].isdigit():
        raise BotError('Кнопка застаріла. Відкрийте список студентів знову.')
    entry_id, action = int(parts[1]), parts[2]
    entry = queues.get_entry(conn, entry_id)
    if not entry:
        raise BotError('Запис не знайдено.')
    message = as_user(callback)
    await callback.answer()
    await state.clear()
    await state.set_state(AdminOrderState.managing_entry)
    await state.update_data(session_id=entry['session_id'], entry_id=entry_id, ui_mode='admin')
    edit = dict(edit_message=callback.message)
    if action == 'open':
        await open_admin_student_manager(message, conn, subjects, entry_id, **edit)
    elif action == 'list':
        await state.set_state(AdminOrderState.picking_student)
        await open_admin_student_list(message, conn, subjects, entry['session_id'], **edit)
    elif action == 'up':
        await _move_student(message, state, conn, subjects, queues.move_up, "⬆️ Переміщено вище.", **edit)
    elif action == 'down':
        await _move_student(message, state, conn, subjects, queues.move_down, "⬇️ Переміщено нижче.", **edit)
    elif action == 'end':
        await _move_student(message, state, conn, subjects, queues.move_to_end, "⏬ Переміщено в кінець.", **edit)
    elif action == 'num':
        await student_ask_number(message, state, **edit)
    elif action == 'name':
        await student_ask_rename(message, state, conn, **edit)
    elif action == 'block':
        await student_toggle_block(message, state, conn, subjects, **edit)
    elif action == 'ban':
        from queue_bot.handlers.bans import start_ban
        await start_ban(message, state, conn)
    elif action == 'passed':
        await student_mark_passed_by_admin(message, state, conn, subjects, **edit)
    elif action == 'remove':
        await student_remove_by_admin(message, state, conn, subjects, **edit)
    else:
        raise BotError('Кнопка застаріла. Відкрийте список студентів знову.')


async def admin_click_add_students(message: Message, state: FSMContext, conn, subjects, *, edit_message=None):
    from .presentation import get_open_session
    data = await state.get_data()
    session_id = data.get("session_id")
    if not session_id:
        raise BotError("Чергу не обрано.")
    session = get_open_session(conn, session_id)
    await state.set_state(AdminPanelState.add_student_names)
    await state.update_data(session_id=session_id)
    from queue_bot.handlers.common import make_keyboard, replace_or_send
    await replace_or_send(
        message,
        f"➕ <b>Додати студентів</b> · {html.escape(queue_label(subjects, session))}\n\n"
        "Надішліть прізвище та ім'я або список — кожного з нового рядка.\n"
        "Можна вказати місце: <code>3. Петренко Іван</code>.",
        make_keyboard([[(ui.CANCEL, f'aq:{session_id}:open')]]), edit_message)



async def receive_student_names(message: Message, state: FSMContext, conn, subjects):
    from .presentation import open_admin_queue_manager
    data = await state.get_data()
    session_id = data.get("session_id")
    lines = [line.strip() for line in message.text.split("\n") if line.strip()]
    if not lines:
        await message.answer("Введіть хоча б одне прізвище та ім'я:")
        return

    added = []
    skipped = []

    for raw in lines:
        match = re.match(r"^(\d+)[\.\)\-\s]+(.+)$", raw)
        if match:
            requested_pos = int(match.group(1))
            cleaned = match.group(2).strip()
        else:
            requested_pos = None
            cleaned = raw.strip()

        try:
            user = users.get_or_create_user_by_name(conn, cleaned)
            pos = queues.add_student_by_admin(
                conn, message.from_user.id, session_id, user["id"], position=requested_pos
            )
            added.append(f"{pos}. {user['full_name']}")
        except Exception as e:
            skipped.append(f"{raw} ({e})")

    await state.clear()
    await state.update_data(session_id=session_id)
    result_text = f"✅ <b>Додано студентів:</b> {len(added)}\n"
    if added:
        result_text += "\n".join(added[:10]) + ("\n..." if len(added) > 10 else "")
    if skipped:
        result_text += f"\n\n⚠️ Пропущено: {len(skipped)}"

    await open_admin_queue_manager(message, conn, subjects, session_id, note=result_text, state=state)






async def back_to_students_list(message: Message, state: FSMContext, conn, subjects):
    from .panels import admin_panel_open
    from .presentation import open_admin_student_list
    data = await state.get_data()
    session_id = data.get("session_id")
    if not session_id:
        await admin_panel_open(message, state, conn)
        return
    await state.set_state(AdminOrderState.picking_student)
    await open_admin_student_list(message, conn, subjects, session_id, page=data.get("students_page", 1))


def _entry_cancel(entry_id):
    from queue_bot.handlers.common import make_keyboard
    return make_keyboard([[(ui.CANCEL, f'ae:{entry_id}:open')]])


async def _move_student(message, state, conn, subjects, move, note, *, edit_message=None):
    from .presentation import open_admin_student_manager
    entry_id = (await state.get_data()).get("entry_id")
    if not entry_id:
        raise BotError("Студента не обрано.")
    move(conn, message.from_user.id, entry_id)
    await open_admin_student_manager(message, conn, subjects, entry_id, note=note, edit_message=edit_message)


async def student_ask_number(message: Message, state: FSMContext, *, edit_message=None):
    from queue_bot.handlers.common import replace_or_send
    entry_id = (await state.get_data()).get("entry_id")
    if not entry_id:
        raise BotError("Студента не обрано.")
    await state.set_state(AdminOrderState.entering_number)
    await replace_or_send(message, "🔢 Напишіть нове місце для студента (1–100).\n"
                                   "Якщо номер більший за довжину черги, перед ним з'являться вільні місця.",
                          _entry_cancel(entry_id), edit_message)


async def student_receive_number(message: Message, state: FSMContext, conn, subjects):
    from .presentation import open_admin_student_manager
    entry_id = (await state.get_data()).get("entry_id")
    if not message.text.strip().isdigit():
        await message.answer("Напишіть число від 1 до 100.")
        return
    pos = int(message.text.strip())
    try:
        queues.move_entry(conn, message.from_user.id, entry_id, pos)
    except BotError as err:
        await message.answer(f"{err}\nСпробуйте ще раз:")
        return
    await state.set_state(AdminOrderState.managing_entry)
    await open_admin_student_manager(message, conn, subjects, entry_id, note=f"🔢 Місце змінено на {pos}.")


async def student_ask_rename(message: Message, state: FSMContext, conn, *, edit_message=None):
    from queue_bot.handlers.common import replace_or_send
    entry_id = (await state.get_data()).get("entry_id")
    if not entry_id:
        raise BotError("Студента не обрано.")
    entry = queues.get_entry(conn, entry_id)
    user = conn.execute("SELECT * FROM users WHERE id = ?", (entry["user_id"],)).fetchone() if entry["user_id"] else None
    if not user:
        raise BotError("Користувача не знайдено.")
    await state.set_state(AdminOrderState.entering_name)
    await state.update_data(user_id=user["id"])
    await replace_or_send(message, f"✏️ Напишіть нове прізвище та ім'я для «{html.escape(user['full_name'])}»:",
                          _entry_cancel(entry_id), edit_message)


async def student_receive_rename(message: Message, state: FSMContext, conn, subjects):
    from .presentation import open_admin_student_manager
    data = await state.get_data()
    try:
        updated_user = users.admin_rename_user(conn, data.get("user_id"), message.text.strip())
    except BotError as err:
        await message.answer(f"{err}\nСпробуйте ще раз:")
        return
    await state.set_state(AdminOrderState.managing_entry)
    await open_admin_student_manager(message, conn, subjects, data.get("entry_id"),
                                     note=f"✅ Ім'я змінено на «{html.escape(updated_user['full_name'])}».")


async def student_toggle_block(message: Message, state: FSMContext, conn, subjects, *, edit_message=None):
    from .presentation import open_admin_student_list, open_admin_student_manager
    data = await state.get_data()
    entry_id, session_id = data.get("entry_id"), data.get("session_id")
    if not entry_id:
        raise BotError("Студента не обрано.")
    entry = queues.get_entry(conn, entry_id)
    user = conn.execute("SELECT * FROM users WHERE id = ?", (entry["user_id"],)).fetchone() if entry["user_id"] else None
    if not user:
        raise BotError("Користувача не знайдено.")
    from queue_bot.services import restrictions
    name = html.escape(user['full_name'])
    if not user['is_blocked']:
        restrictions.set_restriction(conn, message.from_user.id, user['id'])
        await state.set_state(AdminOrderState.picking_student)
        await open_admin_student_list(message, conn, subjects, session_id, note=f"⛔ Студента «{name}» заблоковано.",
                                      edit_message=edit_message)
    else:
        restrictions.clear_restriction(conn, message.from_user.id, user['id'])
        await open_admin_student_manager(message, conn, subjects, entry_id, note=f"🟢 Студента «{name}» розблоковано.",
                                         edit_message=edit_message)


async def _resolve_entry(message, state, conn, subjects, action, note, *, edit_message=None):
    from .presentation import open_admin_student_list
    data = await state.get_data()
    entry_id, session_id = data.get("entry_id"), data.get("session_id")
    if not entry_id:
        raise BotError("Студента не обрано.")
    entry = queues.get_entry(conn, entry_id)
    pos = entry["position"] if entry else None
    action(conn, message.from_user.id, entry_id)
    if session_id:
        await notify_next_students(message.bot, conn, subjects, session_id, removed_position=pos)
    await state.set_state(AdminOrderState.picking_student)
    await open_admin_student_list(message, conn, subjects, session_id, note=note, edit_message=edit_message)


async def student_mark_passed_by_admin(message: Message, state: FSMContext, conn, subjects, *, edit_message=None):
    await _resolve_entry(message, state, conn, subjects, queues.mark_done, "✅ Здачу зараховано.", edit_message=edit_message)


async def student_remove_by_admin(message: Message, state: FSMContext, conn, subjects, *, edit_message=None):
    await _resolve_entry(message, state, conn, subjects, queues.remove_entry, "❌ Запис прибрано з черги.",
                         edit_message=edit_message)
