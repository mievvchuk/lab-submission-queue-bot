"""Студентські черги: список, картка черги, запис, обмін і створення черги.

Нижня клавіатура завжди лишається головним меню. Усі дії з чергою — інлайн-кнопки
під одним повідомленням, яке редагується на місці.
"""
import html
import logging
import re
from contextlib import suppress

from aiogram import F, Router
from aiogram.fsm.context import FSMContext
from aiogram.fsm.state import State, StatesGroup
from aiogram.types import CallbackQuery, InlineKeyboardButton, InlineKeyboardMarkup, Message

from queue_bot import config
from queue_bot.handlers import queue_card, queue_messages, ui
from queue_bot.handlers.common import (
    as_user,
    available_teacher_rows,
    format_queue_list_pair_plans,
    get_reply_menu,
    make_keyboard,
    make_reply_keyboard,
    notify_admins_queue_opened,
    notify_next_students,
    notify_swap_wishes,
    queue_button_label,
    queue_label,
    selected_teacher_subject,
    session_names,
    show,
    teacher_subject_rows,
)
from queue_bot.handlers.completions import CompletionFlow, begin_completion, receive_passed_labs, passed_selection_callback
from queue_bot.handlers.lab_counts import (
    LabCountFlow, begin_lab_count, receive_lab_count, receive_planned_minutes,
    lab_selection_callback, minutes_choice_callback,
)
from queue_bot.services import admins, queues, schedule, users, swap_requests, queue_navigation
from queue_bot.services import subjects as subjects_module
from queue_bot.services.errors import BotError

log = logging.getLogger(__name__)
router = Router()
router.message.filter(F.chat.type == "private")

LIST_PAGE_SIZE = 5


class StudentFlow(StatesGroup):
    browsing_queues = State()
    pick_position = State()
    suggesting_choice = State()
    suggesting_subject_for_teacher = State()
    suggesting_teacher_name = State()
    suggesting_new_subject_name = State()
    suggesting_new_subject_teacher = State()


def get_session_or_fail(conn, session_id: int):
    session = queues.get_session(conn, session_id)
    if session is None:
        raise BotError("Чергу не знайдено.")
    return session


async def ensure_session_id(message: Message, state: FSMContext) -> int | None:
    """Повертає вибрану чергу або просить обрати її знову."""
    session_id = (await state.get_data()).get("session_id")
    if not session_id:
        await message.answer(f"Спочатку відкрийте чергу через «{ui.QUEUES}».")
        return None
    return session_id


async def select_queue(state, sid):
    await state.clear()
    await state.update_data(session_id=sid, ui_mode='student')


async def open_queue_screen(message: Message, conn, subjects, session_id: int, note: str = "", *,
                            telegram_id=None, refresh=False, edit_message=None, details=False, markup=None):
    """Показує картку черги: редагує наявне повідомлення або надсилає одне нове."""
    session = get_session_or_fail(conn, session_id)
    uid = telegram_id if telegram_id is not None else message.from_user.id
    from queue_bot.services.subgroups import require_queue_access
    require_queue_access(conn, uid, session)
    text = queue_card.card_text(conn, subjects, session, uid, details=details, note=note)
    if markup is None:
        markup = queue_card.main_keyboard(conn, session, uid, details=details)
    if (edit_message is not None or refresh) and await queue_messages.refresh(
            message, conn, uid, session_id, 'student', text, markup=markup, target=edit_message):
        return
    sent = await message.answer(text, reply_markup=markup)
    queue_messages.remember(conn, sent, uid, session_id, 'student')


# ---------- Список черг ----------

async def view_all_queues(message: Message, state: FSMContext, conn, subjects, *, callback=None):
    """«📋 Електронна черга»: спершу власні черги, якщо вони є, інакше всі доступні."""
    uid = callback.from_user.id if callback else message.from_user.id
    await state.clear()
    scope = 'mine' if queues.list_student_sessions(conn, uid, mine=True) else 'all'
    await show_queue_search(message, state, conn, subjects, scope=scope, callback=callback)


def search_sessions(sessions, subjects, query):
    import unicodedata

    def normalized(value):
        return ''.join(c for c in unicodedata.normalize('NFKC', value).casefold() if c.isalnum())
    needle = normalized(query)
    result = []
    for session in sessions:
        subject, teacher = session_names(subjects, session)
        initials = ''.join(word[0] for word in re.findall(r'[^\W\d_]+', subject, re.UNICODE))
        if not needle or any(needle in normalized(value) for value in (subject, teacher, initials)):
            result.append(session)
    return sorted(result, key=lambda item: queue_label(subjects, item).casefold())


async def show_queue_search(message, state, conn, subjects, query='', page=1, *, scope='all', callback=None):
    uid = callback.from_user.id if callback else message.from_user.id
    available = queues.list_student_sessions(conn, uid, mine=scope == 'mine')
    sessions = search_sessions(available, subjects, query)
    pages = max(1, (len(sessions) + LIST_PAGE_SIZE - 1) // LIST_PAGE_SIZE)
    page = max(1, min(page, pages))
    await state.set_state(StudentFlow.browsing_queues)
    await state.update_data(queue_search=True, query=query, page=page, queue_scope=scope, ui_mode='student')
    page_sessions = sessions[(page - 1) * LIST_PAGE_SIZE:page * LIST_PAGE_SIZE]
    totals = queues.queue_totals(conn, page_sessions, uid) if scope == 'mine' else {}
    rows = []
    for item in page_sessions:
        label = queue_button_label(subjects, item)
        if scope == 'mine' and (position := totals[item['id']][1]):
            label += f' · №{position}'
        rows.append([InlineKeyboardButton(text=label, callback_data=f'findq:{item["id"]}')])
    nav = []
    if page > 1:
        nav.append(InlineKeyboardButton(text=ui.PREV_PAGE, callback_data=f'findpage:{page - 1}'))
    if pages > 1:
        nav.append(InlineKeyboardButton(text=f'{page}/{pages}', callback_data=f'findpage:{page}'))
    if page < pages:
        nav.append(InlineKeyboardButton(text=ui.NEXT_PAGE, callback_data=f'findpage:{page + 1}'))
    if nav:
        rows.append(nav)
    rows.append([InlineKeyboardButton(text=('✅ ' if scope == key else '') + label, callback_data=f'findscope:{key}')
                 for key, label in (('mine', 'Мої'), ('all', 'Усі'))])
    rows.append([InlineKeyboardButton(text='➕ Створити чергу', callback_data='findnew'),
                 InlineKeyboardButton(text='🕘 Історія', callback_data='findhistory:1')])
    lines = [f'📋 <b>{"Мої черги" if scope == "mine" else "Усі черги"}</b>']
    profile = users.get_user(conn, uid)
    if profile and profile['subgroup']:
        lines.append(f'🏷 Підгрупа {profile["subgroup"]}')
    if query:
        lines.append(f'🔍 Пошук: {html.escape(query)}')
    if sessions:
        if summaries := format_queue_list_pair_plans(conn, page_sessions, subjects):
            lines.append(summaries)
    elif query:
        lines.append('Нічого не знайдено.')
    else:
        lines.append('Ви ще не записані в жодну чергу.' if scope == 'mine' else 'Активних черг зараз немає.')
    lines.append('\n<i>Щоб знайти чергу, напишіть назву предмета або прізвище викладача.</i>')
    markup = InlineKeyboardMarkup(inline_keyboard=rows)
    text = '\n'.join(lines)
    if callback:
        await show(callback, text, markup)
    else:
        await message.answer(text, reply_markup=markup)


async def show_origin_list(callback, state, conn, subjects, sid):
    """Повертає з картки до того списку, з якого чергу відкрили."""
    origin = queue_navigation.return_to(conn, callback.from_user.id, sid)
    await state.clear()
    if origin.get('source') in ('search', 'search_my'):
        await show_queue_search(callback.message, state, conn, subjects, origin.get('query', ''), origin.get('page', 1),
                                scope='mine' if origin['source'] == 'search_my' else 'all', callback=callback)
    else:
        await view_all_queues(callback.message, state, conn, subjects, callback=callback)


@router.callback_query(F.data.in_({'findnew', 'findhome'}) | F.data.startswith(('findscope:', 'findpage:')))
async def queue_search_page(callback, state, conn, subjects):
    await callback.answer()
    if callback.data == 'findnew':
        await start_open_queue(callback, state, conn, subjects)
        return
    if callback.data == 'findhome':
        await view_all_queues(callback.message, state, conn, subjects, callback=callback)
        return
    data = await state.get_data()
    action, value = callback.data.split(':', 1)
    if action == 'findscope' and value in ('mine', 'all'):
        await show_queue_search(callback.message, state, conn, subjects, scope=value, callback=callback)
    elif value.isdigit():
        await show_queue_search(callback.message, state, conn, subjects, data.get('query', ''), int(value),
                                scope=data.get('queue_scope', 'all'), callback=callback)


@router.callback_query(F.data.startswith('findhistory:'))
async def queue_history(callback, conn, subjects):
    value = callback.data.split(':', 1)[1]
    page = int(value) if value.isdigit() and 0 < int(value) <= 10000 else 1
    items, more = queues.student_history(conn, callback.from_user.id, page)
    lines = ['🕘 <b>Історія черг</b>']
    for row in items:
        subject, teacher = session_names(subjects, row)
        labs = f" · лаб. {', '.join(map(str, row['passed_labs']))}" if row['passed_labs'] else ''
        when = (row['completed_at'] or row['created_at']).astimezone(schedule.UK_TZ)
        lines.append(f'<b>{html.escape(subject)}</b> — {html.escape(teacher)}\n'
                     f"{row['status_text']}{labs} · {when:%d.%m.%Y %H:%M}")
    if not items:
        lines.append('Завершених записів ще немає.')
    rows = [[InlineKeyboardButton(text=text, callback_data=f'findhistory:{number}') for text, number, visible in (
        (ui.PREV_PAGE, page - 1, page > 1), (ui.NEXT_PAGE, page + 1, more)) if visible],
        [InlineKeyboardButton(text='⬅️ До черг', callback_data='findhome')]]
    await callback.answer()
    await show(callback, '\n\n'.join(lines), InlineKeyboardMarkup(inline_keyboard=[row for row in rows if row]))


@router.callback_query(F.data.startswith('findq:'))
async def queue_search_select(callback, state, conn, subjects):
    try:
        sid = int(callback.data.split(':')[1])
    except ValueError:
        await callback.answer('Чергу не знайдено.', show_alert=True)
        return
    session = queues.get_session(conn, sid)
    if not session or session['status'] == 'archived':
        await callback.answer('Ця черга більше недоступна.', show_alert=True)
        return
    data = await state.get_data()
    scope = 'search_my' if data.get('queue_scope') == 'mine' else 'search'
    queue_navigation.remember(conn, callback.from_user.id, sid, scope, data.get('page', 1), query=data.get('query', ''))
    await select_queue(state, sid)
    await callback.answer()
    await open_queue_screen(callback.message, conn, subjects, sid, telegram_id=callback.from_user.id,
                            edit_message=callback.message)


async def queue_search_text_filter(message, state):
    if not (await state.get_data()).get('queue_search') or not message.text:
        return False
    return bool(re.match(r'^\w', message.text, re.UNICODE))


@router.message(StudentFlow.browsing_queues, queue_search_text_filter)
async def queue_search_text(message, state, conn, subjects):
    data = await state.get_data()
    await show_queue_search(message, state, conn, subjects, message.text.strip()[:256], scope=data.get("queue_scope", "all"))


# ---------- Дії в картці черги ----------

async def toggle_swap_wish(bot, conn, subjects, uid, sid, direction):
    """Ставить або знімає «хочу вище/нижче» і повертає підказку для картки."""
    position = queues.get_user_position(conn, uid, sid)
    if position is None:
        raise BotError("Ви не записані в цю чергу.")
    current = queues.get_swap_wish(conn, uid, sid)
    removing = current == direction
    higher = direction == "higher"
    if not removing:
        if higher and position == 1:
            raise BotError("Ви вже перший у черзі.")
        total = len(queues.get_entries(conn, sid))
        if not higher and total > 1 and position == total:
            raise BotError("Ви вже останній у черзі.")
    changed = queues.apply_swap_wish(conn, uid, sid, None if removing else direction,
                                     remove_only=direction if removing else None)
    if not changed:
        return "Побажання не змінилося."
    if removing:
        return "⏸ Позначку «хочу вище» знято." if higher else "⏸ Позначку «хочу нижче» знято."
    note = ("⬆️ Ви позначені «хочу вище». Ті, хто перед вами, побачать це й зможуть поступитися місцем."
            if higher else
            "⬇️ Ви позначені «хочу нижче». Ті, хто після вас, побачать це й зможуть помінятися.")
    matches = await notify_swap_wishes(bot, conn, subjects, sid, uid, direction)
    names = ", ".join(f"{html.escape(m['full_name'])} (№{m['position']})" for m in matches if m.get("full_name"))
    if names:
        note += f"\n💡 Збіг: {names}. Запропонуйте обмін кнопкою «🔁 Запропонувати обмін»."
    return note


def swap_candidates(conn, sid, uid):
    entries = queues.get_entries(conn, sid)
    own = next((e for e in entries if e["telegram_id"] == uid), None)
    if not own:
        raise BotError("Ви не записані в цю чергу.")
    candidates = [dict(e) for e in entries
                  if e["user_id"] and (e["telegram_id"] or 0) > 0 and e["telegram_id"] != uid]
    return own, queue_card.sort_swap_candidates(candidates, own["position"])


async def send_swap_request(bot, conn, subjects, sender_id, own_entry, target, expected):
    """Створює запит на обмін і надсилає його іншому студенту."""
    target_user = conn.execute("SELECT * FROM users WHERE id = ?", (target["user_id"],)).fetchone()
    if not target_user or not target_user["telegram_id"] or target_user["telegram_id"] <= 0:
        raise BotError("Цей студент ще не підключив свій Telegram.")
    sender = users.get_user(conn, sender_id)
    sender_name = sender["full_name"] if sender else "Студент"
    subject, teacher = session_names(subjects, get_session_or_fail(conn, own_entry["session_id"]))
    request = swap_requests.create(conn, sender_id, own_entry["id"], target["id"], expected=expected)
    text = (
        f"🔁 <b>Пропозиція обміну місцями</b>\n\n"
        f"<b>{html.escape(sender_name)}</b> (№{own_entry['position']}) пропонує помінятися в черзі\n"
        f"📋 {html.escape(subject)} · {html.escape(teacher)}\n\n"
        f"Ваше місце: <b>{target['position']}</b> → після обміну: <b>{own_entry['position']}</b>\n"
        "⏳ Відповісти можна протягом 10 хвилин."
    )
    markup = make_keyboard([[("✅ Погодитися", f"sw_yes:{request['token']}"), ("❌ Відхилити", f"sw_no:{request['token']}")]])
    try:
        await bot.send_message(target_user["telegram_id"], text, reply_markup=markup)
    except Exception:
        swap_requests.cancel_delivery(conn, request["token"])
        raise BotError("Не вдалося надіслати запит студенту.")
    return target_user


async def _swap_list(callback, state, conn, subjects, sid, page):
    own, candidates = swap_candidates(conn, sid, callback.from_user.id)
    if not candidates:
        await open_queue_screen(callback.message, conn, subjects, sid, telegram_id=callback.from_user.id,
                                edit_message=callback.message, note="У черзі немає інших студентів для обміну.")
        return
    markup, visible, page = queue_card.swap_list_keyboard(sid, candidates, page)
    data = await state.get_data()
    choices = dict(data.get('swap_choices') or {})
    choices.update({str(e['id']): swap_requests.snapshot(own, e) for e in visible})
    await state.update_data(swap_choices=choices)
    await open_queue_screen(callback.message, conn, subjects, sid, telegram_id=callback.from_user.id,
                            edit_message=callback.message, markup=markup,
                            note="🔁 <b>З ким помінятися?</b> Спершу показано тих, чиє бажання збігається з вашим.")


async def _swap_confirm(callback, state, conn, subjects, sid, entry_id):
    own, candidates = swap_candidates(conn, sid, callback.from_user.id)
    target = next((e for e in candidates if str(e['id']) == entry_id), None)
    snapshot = (await state.get_data()).get('swap_choices', {}).get(entry_id)
    if not target or swap_requests.snapshot(own, target) != snapshot:
        await callback.answer("Черга змінилася. Оберіть студента ще раз.", show_alert=True)
        await _swap_list(callback, state, conn, subjects, sid, 1)
        return
    await state.update_data(swap_target=target['id'], swap_snapshot=snapshot)
    wish = {'lower': ' Він хоче нижче.', 'higher': ' Він хоче вище.'}.get(target.get('swap_wish'),
            ' Він готовий до обміну.' if target.get('ready_to_swap') else '')
    note = (f"🔁 Запропонувати обмін <b>{html.escape(target['full_name'])}</b> (№{target['position']})?"
            f" Ви отримаєте №{target['position']}, він — №{own['position']}.{wish}")
    await open_queue_screen(callback.message, conn, subjects, sid, telegram_id=callback.from_user.id,
                            edit_message=callback.message, note=note,
                            markup=queue_card.confirm_keyboard(sid, '✅ Надіслати запит', f'queue:{sid}:swapsend'))


async def _swap_send(callback, state, conn, subjects, sid):
    data = await state.get_data()
    own = queues._own_active_entry(conn, callback.from_user.id, sid)
    target = queues.get_entry(conn, data.get('swap_target')) if data.get('swap_target') else None
    if not target or target["status"] != "active":
        raise BotError("Цього студента вже немає в черзі.")
    target_user = await send_swap_request(callback.bot, conn, subjects, callback.from_user.id, own, target,
                                          data.get('swap_snapshot') or '')
    await select_queue(state, sid)
    await open_queue_screen(callback.message, conn, subjects, sid, telegram_id=callback.from_user.id,
                            edit_message=callback.message,
                            note=f"✅ Запит на обмін надіслано: {html.escape(target_user['full_name'])}.")


async def _ask_position(callback, state, conn, subjects, sid):
    await select_queue(state, sid)
    await state.set_state(StudentFlow.pick_position)
    await open_queue_screen(callback.message, conn, subjects, sid, telegram_id=callback.from_user.id,
                            edit_message=callback.message, markup=queue_card.cancel_keyboard(sid),
                            note='🔢 <b>Напишіть номер вільного місця</b> від 1 до 100, наприклад 14.')


@router.callback_query(F.data.startswith('queue:'))
async def queue_action(callback, state, conn, subjects):
    """Усі кнопки картки черги."""
    parts = (callback.data or '').split(':')
    if len(parts) < 3 or not parts[1].isdigit():
        await callback.answer('Оновіть чергу й оберіть дію ще раз.', show_alert=True)
        return
    sid, action, arg = int(parts[1]), parts[2], parts[3] if len(parts) > 3 else ''
    uid = callback.from_user.id
    session = queues.get_session(conn, sid)
    if not session:
        await callback.answer('Цієї черги вже немає.', show_alert=True)
        return
    user_message = as_user(callback)
    card = dict(telegram_id=uid, edit_message=callback.message)
    try:
        if action == 'back':
            await callback.answer()
            await show_origin_list(callback, state, conn, subjects, sid)
            return
        if action == 'admin':
            await callback.answer()
            from queue_bot.handlers.navigation import switch_admin
            await state.update_data(session_id=sid)
            await switch_admin(user_message, state, conn, subjects, edit_message=callback.message)
            return
        if action not in ('swapto', 'swapsend', 'swaplist'):
            await select_queue(state, sid)
        if action in ('open', 'refresh', 'more'):
            await open_queue_screen(callback.message, conn, subjects, sid, **card)
        elif action == 'details':
            await open_queue_screen(callback.message, conn, subjects, sid, details=True, **card)
        elif action == 'join':
            await begin_lab_count(user_message, state, conn, sid, subjects=subjects, edit_message=callback.message)
        elif action == 'pick':
            await _ask_position(callback, state, conn, subjects, sid)
        elif action in ('complete', 'endc'):
            await begin_completion(user_message, state, conn, sid, subjects=subjects,
                                   end_consultation=action == 'endc', edit_message=callback.message)
        elif action == 'labs':
            await open_queue_screen(callback.message, conn, subjects, sid, markup=queue_card.labs_keyboard(sid), **card)
        elif action in ('editlabs', 'edittime'):
            await begin_lab_count(user_message, state, conn, sid, subjects=subjects, edit_message=callback.message,
                                  action='edit' if action == 'editlabs' else 'time')
        elif action == 'swap':
            if not queue_card.own_entry(conn, sid, uid):
                raise BotError("Ви не записані в цю чергу.")
            await open_queue_screen(callback.message, conn, subjects, sid, **card,
                                    markup=queue_card.swap_keyboard(sid, queues.get_swap_wish(conn, uid, sid)))
        elif action in ('higher', 'lower'):
            note = await toggle_swap_wish(callback.bot, conn, subjects, uid, sid, action)
            await open_queue_screen(callback.message, conn, subjects, sid, note=note, **card,
                                    markup=queue_card.swap_keyboard(sid, queues.get_swap_wish(conn, uid, sid)))
        elif action == 'swaplist':
            await _swap_list(callback, state, conn, subjects, sid, int(arg) if arg.isdigit() else 1)
        elif action == 'swapto':
            await _swap_confirm(callback, state, conn, subjects, sid, arg)
        elif action == 'swapsend':
            await _swap_send(callback, state, conn, subjects, sid)
        elif action == 'leave':
            await open_queue_screen(callback.message, conn, subjects, sid, **card,
                                    note='🚪 <b>Вийти з черги?</b> Ваше місце займе наступний.',
                                    markup=queue_card.confirm_keyboard(sid, '🚪 Так, вийти', f'queue:{sid}:leaveok'))
        elif action == 'leaveok':
            position = queues.get_user_position(conn, uid, sid)
            queues.leave_queue(conn, uid, sid)
            await notify_next_students(callback.bot, conn, subjects, sid, removed_position=position)
            await open_queue_screen(callback.message, conn, subjects, sid, note='🚪 Ви вийшли з черги.', **card)
        elif action == 'finish':
            entry = queues._own_active_entry(conn, uid, sid)
            await open_queue_screen(callback.message, conn, subjects, sid, **card,
                                    note='🏁 <b>Завершити підхід?</b> Нездані роботи збережуться, а ви перейдете в кінець черги.',
                                    markup=queue_card.confirm_keyboard(sid, '🏁 Так, завершити',
                                                                       f'turn:{entry["id"]}:{entry["entry_revision"]}'))
        else:
            raise BotError('Оновіть чергу й оберіть дію ще раз.')
        with suppress(Exception):
            await callback.answer()
    except (ValueError, BotError) as exc:
        await callback.answer(str(exc), show_alert=True)


@router.message(StudentFlow.pick_position, F.text)
async def handle_join_number(message: Message, state: FSMContext, conn, subjects):
    session_id = (await state.get_data()).get("session_id")
    if not session_id:
        await state.clear()
        raise BotError(f"Спочатку відкрийте чергу через «{ui.QUEUES}».")
    text = message.text.strip()
    if not text.isdigit() or not 1 <= int(text) <= 100:
        await message.answer("Напишіть число від 1 до 100, наприклад 3.")
        return
    try:
        await begin_lab_count(message, state, conn, session_id, position=int(text), subjects=subjects)
    except BotError as err:
        await message.answer(f"{err}\nСпробуйте інший номер.")


# ---------- Відповіді на обмін ----------

@router.callback_query(F.data.startswith("sw_yes:"))
async def swap_accept(callback: CallbackQuery, conn, subjects):
    token = callback.data.removeprefix("sw_yes:")
    request, positions = swap_requests.respond(conn, callback.from_user.id, token, accept=True)
    sender_user = conn.execute("SELECT * FROM users WHERE id = ?", (request["sender_user_id"],)).fetchone()
    target_user = conn.execute("SELECT * FROM users WHERE id = ?", (request["target_user_id"],)).fetchone()
    new_sender_pos, new_target_pos = positions
    await show(callback, f"✅ <b>Обмін виконано</b>\nВи помінялися з {html.escape(sender_user['full_name'])}. "
                         f"Ваше нове місце: <b>{new_target_pos}</b>.")
    if sender_user and sender_user["telegram_id"] and sender_user["telegram_id"] > 0:
        with suppress(Exception):
            await callback.bot.send_message(
                sender_user["telegram_id"],
                f"✅ <b>Обмін виконано</b>\n{html.escape(target_user['full_name'])} погодився. "
                f"Ваше нове місце: <b>{new_sender_pos}</b>.",
            )


@router.callback_query(F.data.startswith("sw_no:"))
async def swap_decline(callback: CallbackQuery, conn, subjects):
    token = callback.data.removeprefix("sw_no:")
    request, _ = swap_requests.respond(conn, callback.from_user.id, token, accept=False)
    target_user = conn.execute("SELECT * FROM users WHERE id = ?", (request["target_user_id"],)).fetchone()
    sender_user = conn.execute("SELECT * FROM users WHERE id = ?", (request["sender_user_id"],)).fetchone()
    await show(callback, "❌ Ви відхилили пропозицію обміну.")
    if sender_user and sender_user["telegram_id"] and sender_user["telegram_id"] > 0:
        target_name = target_user["full_name"] if target_user else "Студент"
        with suppress(Exception):
            await callback.bot.send_message(sender_user["telegram_id"],
                                            f"❌ {html.escape(target_name)} відхилив пропозицію обміну.")


@router.callback_query(F.data.startswith("sw_req:"))
async def swap_request_from_notification(callback: CallbackQuery, conn, subjects):
    parts = callback.data.split(":")
    if len(parts) != 4 or not all(v.isdecimal() for v in parts[1:3]):
        raise BotError("Кнопка застаріла. Відкрийте обмін у черзі повторно.")
    initiator = queues.get_entry(conn, int(parts[1]))
    if not initiator or initiator["status"] != "active":
        raise BotError("Цей запис уже неактивний або чергу було змінено.")
    owner = conn.execute("SELECT * FROM users WHERE id = ?", (initiator["user_id"],)).fetchone()
    if not owner or owner["telegram_id"] != callback.from_user.id:
        raise BotError("Ця кнопка призначена для іншого студента.")
    receiver = queues.get_entry(conn, int(parts[2]))
    if not receiver or receiver["status"] != "active":
        raise BotError("Студент уже змінив позицію або вийшов із черги.")
    receiver_user = await send_swap_request(callback.bot, conn, subjects, callback.from_user.id,
                                            initiator, receiver, parts[3])
    await show(callback, f"✅ Запит на обмін надіслано: {html.escape(receiver_user['full_name'])} "
                         f"(№{initiator['position']} ↔ №{receiver['position']}).")


# ---------- Створення черги ----------

QUEUE_TYPES = {'l': ('lesson', '📖 Пара', 'пару'), 'c': ('consultation', '💬 Консультація', 'консультацію')}


async def start_open_queue(target, state: FSMContext, conn, subjects):
    """Перший крок створення черги. target — повідомлення або натискання кнопки."""
    await state.clear()
    markup = make_keyboard([
        [(QUEUE_TYPES['l'][1], 'newq:type:l'), (QUEUE_TYPES['c'][1], 'newq:type:c')],
        [(ui.BACK, 'findhome')]])
    text = '➕ <b>Нова черга</b>\nНа що створюємо чергу?'
    if isinstance(target, CallbackQuery):
        await show(target, text, markup)
    else:
        await target.answer(text, reply_markup=markup)


def _subject_choices(subjects, kind):
    q_type = QUEUE_TYPES[kind][0]
    available = [s for s in subjects if q_type != 'lesson' or 'курсов' not in s['name'].lower()]
    rows = [[(f"📚 {s['name']}", f"newq:subj:{kind}:{s['id']}")] for s in available]
    rows.append([('💡 Запропонувати предмет чи викладача', 'newq:suggest')])
    rows.append([(ui.BACK, 'newq:start')])
    return make_keyboard(rows)


async def _create_queue(callback, state, conn, subjects, kind, subject, teacher):
    q_type, _, type_label = QUEUE_TYPES[kind]
    existing = queues.find_active_session_by_subject_teacher(conn, subject["id"], teacher["id"], queue_type=q_type)
    if existing:
        await select_queue(state, existing["id"])
        await open_queue_screen(callback.message, conn, subjects, existing["id"], telegram_id=callback.from_user.id,
                                edit_message=callback.message, note="ℹ️ Така черга вже є — ось вона.")
        return
    session_id = queues.create_queue(conn, callback.from_user.id, subject["id"], teacher["id"], queue_type=q_type)
    await select_queue(state, session_id)
    queue_navigation.remember(conn, callback.from_user.id, session_id, 'search')
    user = users.get_user(conn, callback.from_user.id)
    creator = user["full_name"] if user else (callback.from_user.full_name or "Студент")
    badge = " [Консультація]" if q_type == "consultation" else ""
    await notify_admins_queue_opened(callback.bot, conn, callback.from_user.id, creator, subject["name"] + badge, teacher["name"])
    await open_queue_screen(callback.message, conn, subjects, session_id, telegram_id=callback.from_user.id,
                            edit_message=callback.message, note=f"🎉 Чергу на {type_label} створено.")


@router.callback_query(F.data.startswith('newq:'))
async def new_queue_step(callback: CallbackQuery, state: FSMContext, conn, subjects):
    parts = callback.data.split(':')
    step = parts[1] if len(parts) > 1 else ''
    await callback.answer()
    if step == 'start':
        await start_open_queue(callback, state, conn, subjects)
    elif step == 'suggest':
        await prompt_student_subject_proposal(callback.message, state)
    elif step == 'type' and len(parts) == 3 and parts[2] in QUEUE_TYPES:
        await show(callback, f'{QUEUE_TYPES[parts[2]][1]} · оберіть предмет:', _subject_choices(subjects, parts[2]))
    elif step == 'subj' and len(parts) == 4 and parts[2] in QUEUE_TYPES and parts[3].isdigit():
        kind, subject = parts[2], next((s for s in subjects if s['id'] == int(parts[3])), None)
        if not subject:
            raise BotError('Предмет не знайдено. Почніть спочатку.')
        from queue_bot.services.subgroups import available_to
        user = users.get_user(conn, callback.from_user.id)
        subgroup = user['subgroup'] if user else None
        teachers = [t for t in subject['teachers'] if admins.is_admin(conn, callback.from_user.id)
                    or available_to({'subject_id': subject['id'], 'teacher_id': t['id']}, subgroup)]
        if not teachers:
            raise BotError('Для вашої підгрупи в цьому предметі немає викладача.')
        if len(teachers) == 1:
            await _create_queue(callback, state, conn, subjects, kind, subject, teachers[0])
            return
        rows = [[(f"👨‍🏫 {t['name']}", f"newq:teach:{kind}:{subject['id']}:{t['id']}")] for t in teachers]
        rows.append([(ui.BACK, f'newq:type:{kind}')])
        await show(callback, f'📚 {html.escape(subject["name"])} · оберіть викладача:', make_keyboard(rows))
    elif step == 'teach' and len(parts) == 5 and parts[2] in QUEUE_TYPES and parts[3].isdigit() and parts[4].isdigit():
        subject = next((s for s in subjects if s['id'] == int(parts[3])), None)
        teacher = next((t for t in (subject or {}).get('teachers', []) if t['id'] == int(parts[4])), None)
        if not teacher:
            raise BotError('Викладача не знайдено. Почніть спочатку.')
        await _create_queue(callback, state, conn, subjects, parts[2], subject, teacher)
    else:
        raise BotError('Кнопка застаріла. Почніть створення черги знову.')


# ---------- Пропозиції нових предметів і викладачів ----------

SUGGEST_TEACHER = "👨‍🏫 Додати викладача до предмета"
SUGGEST_SUBJECT = "📚 Запропонувати новий предмет"


async def prompt_student_subject_proposal(message: Message, state: FSMContext):
    await state.clear()
    await state.set_state(StudentFlow.suggesting_choice)
    await message.answer(
        "💡 <b>Запропонувати предмет чи викладача</b>\n"
        "Власник бота перевірить заявку, після чого пункт з'явиться для всієї групи.",
        reply_markup=make_reply_keyboard([[SUGGEST_TEACHER], [SUGGEST_SUBJECT], [ui.CANCEL]]),
    )


@router.message(StudentFlow.suggesting_choice, F.text == SUGGEST_TEACHER)
async def student_suggest_teacher_pick_subject(message: Message, state: FSMContext, subjects):
    await state.set_state(StudentFlow.suggesting_subject_for_teacher)
    await message.answer("Оберіть предмет, до якого додати викладача:",
                         reply_markup=make_reply_keyboard(teacher_subject_rows(subjects, ui.CANCEL)))


@router.message(StudentFlow.suggesting_subject_for_teacher, F.text.startswith("📚 "))
async def student_suggest_teacher_subject_selected(message: Message, state: FSMContext, subjects):
    matched_sub = await selected_teacher_subject(message, subjects)
    if not matched_sub:
        return
    await state.set_state(StudentFlow.suggesting_teacher_name)
    await state.update_data(suggest_sub_id=matched_sub["id"], suggest_sub_name=matched_sub["name"])
    await message.answer(
        f"👨‍🏫 Викладач для предмета «{html.escape(matched_sub['name'])}»: оберіть на кнопках або напишіть ПІБ.",
        reply_markup=make_reply_keyboard(available_teacher_rows(subjects, matched_sub, ui.CANCEL)),
    )


async def _submit_subject_request(message, state, conn, *, new_subject):
    teacher_name = message.text.strip()
    if len(teacher_name) < 3 or len(teacher_name) > 60:
        await message.answer("ПІБ викладача має бути від 3 до 60 символів. Спробуйте ще раз:")
        return
    data = await state.get_data()
    if new_subject:
        sub_id, sub_name = None, data.get("suggest_new_sub_name", "Новий предмет")
        title, action, label = "новий предмет", "Додати новий предмет", "Назва"
        confirmation = f"Предмет «{html.escape(sub_name)}» з викладачем {html.escape(teacher_name)} передано на перевірку."
    else:
        sub_id, sub_name = data.get("suggest_sub_id"), data.get("suggest_sub_name", "Предмет")
        title, action, label = "викладача", "Додати викладача до предмета", "Предмет"
        confirmation = f"Викладача {html.escape(teacher_name)} для предмета «{html.escape(sub_name)}» передано на перевірку."
    user = users.get_user(conn, message.from_user.id)
    user_name = user["full_name"] if user else (message.from_user.full_name or "Студент")
    req = subjects_module.create_subject_request(
        conn=conn, user_telegram_id=message.from_user.id, user_name=user_name,
        req_type="add_subject" if new_subject else "add_teacher",
        subject_id=sub_id, subject_name=sub_name, teacher_name=teacher_name,
    )
    await state.clear()
    owner_kb = make_keyboard([[("✅ Додати в бот", f"subreq_ok:{req['id']}"), ("❌ Відхилити", f"subreq_no:{req['id']}")]])
    uname = f" (@{html.escape(message.from_user.username)})" if message.from_user.username else ""
    with suppress(Exception):
        await message.bot.send_message(
            chat_id=config.OWNER_ID,
            text=(f"💡 <b>Заявка на {title} від {html.escape(user_name)}</b>{uname}\n\n"
                  f"📌 Дія: <b>{action}</b>\n📚 {label}: <b>{html.escape(sub_name)}</b>\n"
                  f"👨‍🏫 Викладач: <b>{html.escape(teacher_name)}</b>"),
            reply_markup=owner_kb,
        )
    await message.answer(f"✅ <b>Заявку надіслано.</b>\n{confirmation}",
                         reply_markup=get_reply_menu(conn, message.from_user.id))


@router.message(StudentFlow.suggesting_teacher_name, F.text)
async def student_suggest_teacher_name_received(message: Message, state: FSMContext, conn, subjects):
    await _submit_subject_request(message, state, conn, new_subject=False)


@router.message(StudentFlow.suggesting_choice, F.text == SUGGEST_SUBJECT)
async def student_suggest_new_subject_start(message: Message, state: FSMContext, conn):
    await state.set_state(StudentFlow.suggesting_new_subject_name)
    await message.answer("📚 Напишіть повну назву предмета, наприклад <code>Програмування мовою Rust</code>:",
                         reply_markup=make_reply_keyboard([[ui.CANCEL]]))


@router.message(StudentFlow.suggesting_new_subject_name, F.text)
async def student_suggest_new_subject_name_received(message: Message, state: FSMContext, conn, subjects):
    sub_name = message.text.strip()
    if len(sub_name) < 2 or len(sub_name) > 80:
        await message.answer("Назва предмета має бути від 2 до 80 символів. Спробуйте ще раз:")
        return
    await state.set_state(StudentFlow.suggesting_new_subject_teacher)
    await state.update_data(suggest_new_sub_name=sub_name)
    names = [t["name"] for t in subjects_module.list_all_teachers(subjects)]
    rows = [names[i:i + 2] for i in range(0, len(names), 2)] + [[ui.CANCEL]]
    await message.answer(f"Викладач для предмета «{html.escape(sub_name)}»: оберіть на кнопках або напишіть ПІБ.",
                         reply_markup=make_reply_keyboard(rows))


@router.message(StudentFlow.suggesting_new_subject_teacher, F.text)
async def student_suggest_new_subject_teacher_received(message: Message, state: FSMContext, conn):
    await _submit_subject_request(message, state, conn, new_subject=True)


# ---------- Обробка заявок студентів власником бота ----------

@router.callback_query(F.data.startswith("subreq_ok:"))
async def owner_approve_subject_request(callback: CallbackQuery, conn, subjects):
    if not admins.is_owner(conn, callback.from_user.id):
        await callback.answer("Тільки для власника бота.", show_alert=True)
        return
    req_id = callback.data.split(":")[1]
    req = subjects_module.get_subject_request(conn, req_id)
    if not req or req.get("status") != "pending":
        await callback.answer("Заявка вже оброблена або застаріла.", show_alert=True)
        return
    try:
        if req["type"] == "add_teacher":
            subjects_module.add_teacher_to_subject(conn, subjects, req["subject_id"], req["teacher_name"])
            item_desc = f"викладача <b>{html.escape(req['teacher_name'])}</b> до предмета <b>{html.escape(req['subject_name'])}</b>"
        else:
            subjects_module.add_new_subject(conn, subjects, req["subject_name"], req["teacher_name"])
            item_desc = f"предмет <b>«{html.escape(req['subject_name'])}»</b> ({html.escape(req['teacher_name'])})"
    except BotError as error:
        await callback.answer(str(error), show_alert=True)
        return
    subjects_module.update_subject_request_status(conn, req_id, "approved")
    await callback.answer("Схвалено та додано в бот!")
    await callback.message.edit_text(f"✅ <b>Заявку #{req_id} схвалено.</b>\nДодано {item_desc}.", reply_markup=None)
    with suppress(Exception):
        await callback.bot.send_message(
            chat_id=req["user_telegram_id"],
            text=f"🎉 <b>Заявку схвалено.</b> Додано {item_desc}.\nСтворити чергу: «{ui.QUEUES}» → «➕ Створити чергу».",
        )


@router.callback_query(F.data.startswith("subreq_no:"))
async def owner_reject_subject_request(callback: CallbackQuery, conn):
    if not admins.is_owner(conn, callback.from_user.id):
        await callback.answer("Тільки для власника бота.", show_alert=True)
        return
    req_id = callback.data.split(":")[1]
    req = subjects_module.get_subject_request(conn, req_id)
    if not req or req.get("status") != "pending":
        await callback.answer("Заявка вже оброблена або застаріла.", show_alert=True)
        return
    subjects_module.update_subject_request_status(conn, req_id, "rejected")
    await callback.answer("Заявку відхилено.")
    await callback.message.edit_text(f"❌ <b>Заявку #{req_id} відхилено.</b>", reply_markup=None)
    with suppress(Exception):
        await callback.bot.send_message(
            chat_id=req["user_telegram_id"],
            text=f"❌ Заявку на додавання «{html.escape(req['subject_name'])}» відхилено.",
        )


# ---------- Кнопки зі старих повідомлень ----------

@router.callback_query(F.data.startswith("vq:"))
async def legacy_view_queue(callback: CallbackQuery, conn, subjects, state: FSMContext):
    session_id = int(callback.data.split(":")[1])
    await select_queue(state, session_id)
    await open_queue_screen(callback.message, conn, subjects, session_id, telegram_id=callback.from_user.id,
                            edit_message=callback.message)


@router.callback_query(F.data.startswith(("sd:", "sn:")))
async def legacy_button_finish(callback: CallbackQuery, conn, subjects, state: FSMContext):
    prefix, session_id = callback.data.split(":")
    session_id = int(session_id)
    if prefix == "sd":
        await begin_completion(as_user(callback), state, conn, session_id, subjects=subjects, edit_message=callback.message)
        return
    queues.finish_own_entry(conn, callback.from_user.id, session_id, False)
    await open_queue_screen(callback.message, conn, subjects, session_id, telegram_id=callback.from_user.id,
                            edit_message=callback.message, note="🏁 Підхід завершено. Ви в кінці черги.")


@router.callback_query(F.data.startswith("lv:"))
async def legacy_ask_leave(callback: CallbackQuery, conn):
    session_id = int(callback.data.split(":")[1])
    queues.leave_queue(conn, callback.from_user.id, session_id)
    await show(callback, "🚪 Ви вийшли з черги.")


# Конкретні дії мають вигравати у текстового введення кількості.
router.message(LabCountFlow.entering, F.text)(receive_lab_count)
router.message(LabCountFlow.minutes, F.text)(receive_planned_minutes)
router.message(CompletionFlow.count, F.text)(receive_passed_labs)
router.callback_query(F.data.startswith('labpick:'))(lab_selection_callback)
router.callback_query(F.data.startswith('labdone:'))(passed_selection_callback)
router.callback_query(F.data.startswith('qmin:'))(minutes_choice_callback)
