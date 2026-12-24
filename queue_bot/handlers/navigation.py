"""Головне меню, профіль, довідка і єдина кнопка «Назад».

Цей роутер стоїть раніше за інші, тому кнопки головного меню, «⬅️ Назад», «✖️ Скасувати»
і «🏠 Меню» працюють із будь-якого стану й ніколи не потрапляють у поля введення.
Права доступу й далі перевіряють адмінські сервіси.
"""
import inspect

from aiogram import BaseMiddleware, F, Router
from aiogram.filters import Command, StateFilter
from aiogram.fsm.state import State, StatesGroup
from aiogram.types import BotCommand, CallbackQuery, InlineKeyboardButton, InlineKeyboardMarkup, Message, WebAppInfo

from queue_bot import config
from queue_bot.handlers import journal as journal_handlers
from queue_bot.handlers import schedule as schedule_handlers
from queue_bot.handlers import sections, ui
from queue_bot.handlers.common import get_reply_menu, make_keyboard, show
from queue_bot.services import admins, preferences, queues, users
from queue_bot.services.errors import BotError

router = Router()
router.message.filter(F.chat.type == 'private')
router.message(schedule_handlers.is_text_replacement)(schedule_handlers.handle_text_replacement)


class AdminNavigation(StatesGroup):
    queue = State()


class StudentNavigation(StatesGroup):
    queue = State()


COMMANDS = [
    ('start', 'Почати або повернутися на головну'),
    ('menu', 'Головне меню'),
    ('queue', 'Мої та всі черги'),
    ('today', 'Розклад на сьогодні'),
    ('tomorrow', 'Розклад на завтра'),
    ('week', 'Розклад на тиждень'),
    ('grades', 'Мої оцінки'),
    ('labs', 'Мої лабораторні'),
    ('group', 'Моя група'),
    ('app', 'Відкрити Mini App'),
    ('profile', 'Профіль і підгрупа'),
    ('help', 'Як користуватися ботом'),
    ('bug', 'Повідомити про баг'),
    ('cancel', 'Скасувати поточну дію'),
]


async def set_bot_commands(bot):
    """Показує команди в меню Telegram біля поля введення."""
    await bot.set_my_commands([BotCommand(command=name, description=text) for name, text in COMMANDS])


class LegacyButtons(BaseMiddleware):
    """Перекладає написи старих клавіатур на актуальні, щоб обробники знали лише нові.

    Якщо стару кнопку натиснули з колишнього головного меню, після відповіді бот один раз
    надсилає нове меню — і стара клавіатура зникає."""

    async def __call__(self, handler, event, data):
        text = getattr(event, 'text', None)
        new_text = ui.normalize(text) if text else text
        if new_text == text:
            return await handler(event, data)
        result = await handler(event.model_copy(update={'text': new_text}), data)
        conn = data.get('conn')
        if (new_text in ui.MAIN_MENU_BUTTONS and new_text != ui.ADMIN and conn is not None
                and event.chat.type == 'private' and users.get_user(conn, event.from_user.id)):
            await event.answer('⌨️ Меню оновлено.', reply_markup=get_reply_menu(conn, event.from_user.id))
        return result


async def _require_registered(conn, telegram_id):
    if not users.get_user(conn, telegram_id):
        raise BotError('Спочатку зареєструйтесь: /start')


async def student_home(message, state, conn, note=''):
    await _require_registered(conn, message.from_user.id)
    await state.clear()
    await state.update_data(ui_mode='student')
    await message.answer(f'{note}🏠 <b>Головне меню</b>\nОберіть розділ на клавіатурі внизу.',
                         reply_markup=get_reply_menu(conn, message.from_user.id))


async def admin_home(message, state, conn):
    from queue_bot.handlers.admin import admin_panel_open
    await admin_panel_open(message, state, conn)


async def switch_admin(message, state, conn, subjects, *, edit_message=None):
    admins.require_admin(conn, message.from_user.id)
    sid = (await state.get_data()).get('session_id')
    session = queues.get_session(conn, sid) if sid else None
    if not session or session['status'] == 'archived':
        if sid:
            await message.answer('Черга вже недоступна. Оберіть іншу в адмінці.')
        await admin_home(message, state, conn)
        return
    from queue_bot.handlers.admin import open_admin_queue_manager
    await state.clear()
    await state.set_state(AdminNavigation.queue)
    await state.update_data(session_id=sid, ui_mode='admin')
    await open_admin_queue_manager(message, conn, subjects, sid, state=state, edit_message=edit_message)


# ---------- Головне меню ----------

@router.message(F.text == ui.QUEUES, StateFilter('*'))
@router.message(Command('queues', 'queue'), StateFilter('*'))
async def student_queues_section(message, state, conn, subjects):
    await _require_registered(conn, message.from_user.id)
    from queue_bot.handlers.student import view_all_queues
    await view_all_queues(message, state, conn, subjects)


@router.message(F.text == ui.SCHEDULE, StateFilter('*'))
async def schedule_section(message, state, conn):
    await schedule_handlers.open_schedule_menu(message, state, conn)


router.message(F.text == ui.JOURNAL, StateFilter('*'))(journal_handlers.open_journal)
router.message(Command('journal', 'grades'), StateFilter('*'))(journal_handlers.open_journal)


router.message(F.text == ui.LABS, StateFilter('*'))(sections.open_labs)
router.message(Command('labs'), StateFilter('*'))(sections.open_labs)
router.callback_query(F.data.startswith('labs:'))(sections.labs_callback)
router.message(F.text == ui.GROUP, StateFilter('*'))(sections.open_group)
router.message(Command('group'), StateFilter('*'))(sections.open_group)


@router.message(F.text == ui.ADMIN, StateFilter('*'))
async def admin_panel(message, state, conn):
    await admin_home(message, state, conn)


@router.message(F.text == ui.HOME, StateFilter('*'))
@router.message(Command('menu'), StateFilter('*'))
async def home(message, state, conn):
    await student_home(message, state, conn)


@router.message(F.text == ui.APP, StateFilter('*'))
@router.message(Command('app'), StateFilter('*'))
async def open_app(message, conn):
    await _require_registered(conn, message.from_user.id)
    if not config.MINI_APP_URL:
        await message.answer('Mini App зараз недоступний. Усі розділи є в меню внизу.')
        return
    await message.answer('📱 Черги, розклад і оцінки в одному застосунку.', reply_markup=InlineKeyboardMarkup(
        inline_keyboard=[[InlineKeyboardButton(text=ui.APP, web_app=WebAppInfo(url=config.MINI_APP_URL))]]))


@router.message(F.text.in_(ui.RETIRED), StateFilter('*'))
async def retired_button(message, state, conn, subjects):
    """Кнопка зі старої клавіатури: оновлює меню й повертає до черги, де тепер усі дії."""
    await _require_registered(conn, message.from_user.id)
    data = await state.get_data()
    sid = data.get('session_id')
    admin_view = data.get('ui_mode') == 'admin' and admins.is_admin(conn, message.from_user.id)
    await state.clear()
    await message.answer('⌨️ Кнопки оновилися: дії з чергою тепер під повідомленням із чергою.',
                         reply_markup=get_reply_menu(conn, message.from_user.id))
    if sid and queues.get_session(conn, sid):
        await state.update_data(session_id=sid)
        if admin_view:
            await switch_admin(message, state, conn, subjects)
        else:
            from queue_bot.handlers.student import open_queue_screen, select_queue
            await select_queue(state, sid)
            await open_queue_screen(message, conn, subjects, sid)


# ---------- Профіль, довідка ----------

def profile_content(conn, telegram_id):
    user = users.get_user(conn, telegram_id)
    subgroup = f'{user["subgroup"]}' if user['subgroup'] else 'не обрано'
    from html import escape
    title = admins.get_title(conn, telegram_id)
    text = (f'👤 <b>Профіль</b>\n'
            f'Ім\'я: {escape(user["full_name"])}\n'
            f'🏷 Підгрупа: {subgroup}\n'
            + (f'🛡 Роль: {title}\n' if title else '') + '\n'
            '<i>Щоб змінити ім\'я, напишіть старості.</i>')
    markup = make_keyboard([
        [(ui.SUBGROUP, 'profile:subgroup')],
        [(ui.SETTINGS, 'profile:settings')],
        [(ui.HELP, 'help:index'), (ui.BUG, 'profile:bug')],
    ])
    return text, markup


def settings_content(conn, telegram_id):
    rows = [[(f"{'✅' if enabled else '⬜️'} {preferences.PREFERENCES[key]}", f'profile:set:{key}:{int(not enabled)}')]
            for key, enabled in preferences.read(conn, telegram_id).items()]
    text = ('🔔 <b>Сповіщення й приватність</b>\n\n'
            'Виклик до здачі, запити на обмін і заміни в розкладі приходять завжди.\n\n'
            'Ваші оцінки бачать староста й адміністратори в журналі групи та можуть їх виправляти. '
            'Щоб бачили лише ви, вимкніть показ. Примітки завжди приватні.')
    return text, make_keyboard([*rows, [(ui.BACK, 'profile:open')]])


@router.message(F.text == ui.PROFILE, StateFilter('*'))
@router.message(Command('profile'), StateFilter('*'))
async def profile(message, state, conn):
    await _require_registered(conn, message.from_user.id)
    await state.clear()
    await state.update_data(ui_mode='student')
    text, markup = profile_content(conn, message.from_user.id)
    await message.answer(text, reply_markup=markup)


HELP_SECTIONS = {
    'start': ('🚀 Як почати', (
        '🚀 <b>Як почати</b>\n\n'
        '1. Надішліть /start і введіть прізвище та ім\'я.\n'
        '2. Оберіть підгрупу — від неї залежить, які черги ви бачите.\n'
        '3. Унизу з\'явиться головне меню: черги, оцінки, лабораторні, група, розклад і профіль.\n\n'
        'Усі дії виконуються кнопками під повідомленнями. Нижнє меню завжди на місці — '
        'з нього можна перейти в будь-який розділ.')),
    'join': ('📋 Запис у чергу', (
        '📋 <b>Запис у чергу</b>\n\n'
        '1. Відкрийте «📋 Електронна черга». Спершу показано ваші черги, «Усі» — решту.\n'
        '2. Щоб знайти чергу, напишіть назву предмета або прізвище викладача.\n'
        '3. У черзі натисніть «➕ Стати в чергу» (у кінець) або «🔢 Обрати місце».\n'
        '4. Позначте лабораторні й оберіть, скільки хвилин займе здача.\n\n'
        'Нової черги ще немає? У списку натисніть «➕ Створити чергу».')),
    'turn': ('✅ Під час здачі', (
        '✅ <b>Під час здачі</b>\n\n'
        'Угорі картки видно ваше місце і скільки людей перед вами.\n\n'
        '• «✅ Позначити здані роботи» — зберегти здані лабораторні. Якщо здано все, вас знімуть із черги.\n'
        '• «🏁 Завершити підхід» — перейти з незданими роботами в кінець черги.\n'
        '• «🧪 Роботи і час» — змінити лабораторні чи час без втрати місця.\n'
        '• «🚪 Вийти з черги» — звільнити місце.\n\n'
        'Староста може призупинити чергу або закрити запис. Ваше місце при цьому зберігається.\n\n'
        'На парі бот сам запитає, чи ви на місці і чи готові. Запізнення не забирає місце.')),
    'swap': ('🔁 Обмін місцями', (
        '🔁 <b>Обмін місцями</b>\n\n'
        'У картці черги натисніть «🔁 Обмін».\n\n'
        '• «⬆️ Хочу вище» / «⬇️ Хочу нижче» — позначка для інших. Коли бажання збігаються, бот повідомить обох.\n'
        '• «🔁 Запропонувати обмін» — надіслати запит конкретному студенту. Він має 10 хвилин на відповідь.\n\n'
        'Позначки в списку: ⬆️ хоче вище · ⬇️ хоче нижче · 🔁 готовий до обміну · 📑 курсова.')),
    'schedule': ('📅 Розклад і заміни', (
        '📅 <b>Розклад і заміни</b>\n\n'
        '«📅 Розклад» показує пари на сьогодні або завтра з урахуванням підгрупи й тижня. '
        'Під розкладом є перемикачі «Сьогодні», «Завтра», «Тиждень», «🔀 Заміни» і «⏳ Залишок пар».\n\n'
        'Щодня о 17:00 бот надсилає розклад на завтра. Нові заміни приходять одразу після підтвердження старостою.')),
    'journal': ('📓 Оцінки', (
        '📓 <b>Мої оцінки</b>\n\n'
        'Тут ваші оцінки, атестації, семестрова оцінка, екзамен чи залік. Записати кілька оцінок підряд можна '
        'повідомленням: <code>БД 545</code> — назва чи скорочення предмета й цифри одним рядком.\n\n'
        'Оцінки також бачать староста й адміністратори. Вимкнути показ можна у «👤 Мій профіль» → '
        '«🔔 Сповіщення й приватність».')),
    'labs': ('🧪 Лабораторні', (
        '🧪 <b>Мої лабораторні</b>\n\n'
        '✅ оцінено · 🔸 є частина оцінок · ☑️ здано в черзі, оцінки ще немає · ▫️ не здано\n\n'
        'Щотижневе нагадування про незакриті роботи вмикається в налаштуваннях профілю.')),
    'commands': ('⌨️ Команди', (
        '⌨️ <b>Команди</b>\n\n' + '\n'.join(f'/{name} — {text}' for name, text in COMMANDS) +
        '\n\nКоманди також є в меню біля поля введення.')),
}


def help_index_markup():
    keys = list(HELP_SECTIONS)
    rows = [[(HELP_SECTIONS[k][0], f'help:{k}') for k in keys[i:i + 2]] for i in range(0, len(keys), 2)]
    rows.append([(ui.BACK, 'profile:open')])
    return make_keyboard(rows)


HELP_INDEX = '❓ <b>Допомога</b>\nОберіть тему:'


@router.message(F.text == ui.HELP, StateFilter('*'))
@router.message(Command('help'), StateFilter('*'))
async def help_command(message, state):
    await state.clear()
    await message.answer(HELP_INDEX, reply_markup=help_index_markup())


@router.callback_query(F.data.startswith('help:'))
async def help_callback(callback: CallbackQuery):
    key = callback.data.split(':', 1)[1]
    await callback.answer()
    if key in HELP_SECTIONS:
        await show(callback, HELP_SECTIONS[key][1], make_keyboard([[(ui.BACK, 'help:index')]]))
    else:
        await show(callback, HELP_INDEX, help_index_markup())


@router.callback_query(F.data.startswith('profile:'))
async def profile_callback(callback: CallbackQuery, state, conn):
    await _require_registered(conn, callback.from_user.id)
    action = callback.data.split(':', 1)[1]
    await callback.answer()
    if action == 'subgroup':
        from queue_bot.services.subgroups import PROMPT, subgroup_keyboard
        markup = subgroup_keyboard()
        markup.inline_keyboard.append(make_keyboard([[(ui.BACK, 'profile:open')]]).inline_keyboard[0])
        await show(callback, PROMPT, markup)
    elif action == 'settings':
        await show(callback, *settings_content(conn, callback.from_user.id))
    elif action.startswith('set:'):
        # Нове значення записане в кнопці, тож подвійне натискання нічого не перемкне назад.
        key, _, value = action.removeprefix('set:').partition(':')
        preferences.update(conn, callback.from_user.id, {key: value == '1'})
        await show(callback, *settings_content(conn, callback.from_user.id))
    elif action == 'bug':
        from queue_bot.handlers.start import NameForm
        await state.clear()
        await state.set_state(NameForm.reporting_bug)
        await show(callback, '🐞 <b>Повідомити про баг</b>\n\n'
                             'Опишіть, що натискали і що сталося. Можна надіслати скріншот із підписом.',
                   make_keyboard([[(ui.CANCEL, 'profile:open')]]))
    else:
        await state.clear()
        text, markup = profile_content(conn, callback.from_user.id)
        await show(callback, text, markup)


# ---------- Єдина кнопка «Назад» ----------

async def _queue_card(message, state, conn, subjects):
    sid = (await state.get_data()).get('session_id')
    if not sid or not queues.get_session(conn, sid):
        await student_home(message, state, conn)
        return
    from queue_bot.handlers.student import open_queue_screen, select_queue
    await select_queue(state, sid)
    await open_queue_screen(message, conn, subjects, sid)


async def _admin_queue(message, state, conn, subjects):
    if (await state.get_data()).get('session_id'):
        await switch_admin(message, state, conn, subjects)
    else:
        await admin_home(message, state, conn)


async def _user_card(message, state, conn):
    from queue_bot.handlers.admin import admin_open_user_card, admin_back_to_users
    uid = (await state.get_data()).get('current_user_id')
    if uid:
        await admin_open_user_card(message.model_copy(update={'text': f'👤 #{uid}'}), state, conn)
    else:
        await admin_back_to_users(message, state, conn)


async def _student_card(message, state, conn, subjects):
    from queue_bot.handlers.admin import open_admin_student_manager
    from queue_bot.handlers.admin.queues import back_to_students_list
    data = await state.get_data()
    if data.get('entry_id'):
        from queue_bot.handlers.admin.states import AdminOrderState
        await state.set_state(AdminOrderState.managing_entry)
        await open_admin_student_manager(message, conn, subjects, data['entry_id'])
    else:
        await back_to_students_list(message, state, conn, subjects)


async def _registration(message, state, conn):
    await message.answer('Щоб почати, напишіть своє прізвище та ім\'я.')


async def _profile_screen(message, state, conn):
    await profile(message, state, conn)


def _back_targets():
    """Куди веде «Назад» із кожного стану: точний стан важливіший за групу станів."""
    from queue_bot.handlers import admin, bans, consultations, polls
    from queue_bot.handlers.admin import labs, queues as admin_queues, states
    from queue_bot.handlers.start import NameForm
    from queue_bot.handlers.student import StudentFlow
    exact = {
        StudentFlow.pick_position: _queue_card,
        states.AdminPanelState.in_main_menu: student_home,
        states.AdminPanelState.add_student_names: _admin_queue,
        states.AdminPanelState.confirm_queue_deletion: _admin_queue,
        states.AdminUserState.in_users_menu: admin_home,
        states.AdminUserState.viewing_card: admin.admin_back_to_users,
        states.AdminUserState.editing_name: _user_card,
        states.AdminUserState.confirming_name_edit: _user_card,
        states.AdminUserState.confirming_delete: _user_card,
        states.AdminSubjectsState.in_menu: admin.admin_category_queues,
        states.AdminOrderState.picking_student: _admin_queue,
        states.AdminOrderState.managing_entry: admin_queues.back_to_students_list,
        states.AdminManageState.in_admins_menu: admin.admin_category_settings,
        states.AdminManageState.entering_broadcast: admin.admin_category_settings,
        states.AdminManageState.confirming_broadcast: admin.admin_category_settings,
        states.AdminManageState.entering_maintenance_time: admin.admin_category_settings,
        polls.AdminPollState.in_polls_menu: admin_home,
        labs.AdminLabs.subject: admin.admin_view_subjects_menu,
        labs.AdminLabs.batch: labs.back,
        labs.AdminLabs.confirm: labs.back,
        NameForm.registration: _registration,
        NameForm.admin_replying_bug: admin.admin_category_settings,
    }
    groups = {
        'AdminPanelState': admin_home,
        'AdminUserState': admin.admin_category_users,
        'AdminSubjectsState': admin.admin_view_subjects_menu,
        'AdminOrderState': _student_card,
        'AdminManageState': admin.admins_menu,
        'AdminLabs': labs.choose_subject,
        'AdminPollState': polls.open_admin_polls_hub,
        'AdminConsultation': consultations.back,
        'AdminBanFlow': bans.cancel_ban,
        'AdminNavigation': admin.admin_category_queues,
        'EditScheduleState': admin.admin_category_schedule,
        'EditReplacementState': admin.admin_category_schedule,
        'StudentFlow': student_home,
        'LabCountFlow': _queue_card,
        'CompletionFlow': _queue_card,
        'LateTime': _queue_card,
        'TurnTime': _queue_card,
        'NameForm': _profile_screen,
        'JournalFlow': journal_handlers.open_journal,
    }
    targets = {state.state: target for state, target in exact.items()}
    targets.update({f'{group}:': target for group, target in groups.items()})
    return targets


_TARGETS = None


async def _call(target, message, state, conn, subjects):
    params = inspect.signature(target).parameters
    available = {'state': state, 'conn': conn, 'subjects': subjects}
    await target(message, **{name: value for name, value in available.items() if name in params})


@router.message(F.text.in_({ui.BACK, ui.CANCEL}), StateFilter('*'))
@router.message(Command('cancel'), StateFilter('*'))
async def go_back(message, state, conn, subjects):
    """«⬅️ Назад» і «✖️ Скасувати»: на рівень вище від поточного екрана."""
    global _TARGETS
    if _TARGETS is None:
        _TARGETS = _back_targets()
    current = await state.get_state() or ''
    target = _TARGETS.get(current) or _TARGETS.get(current.split(':')[0] + ':')
    if target is None:
        data = await state.get_data()
        is_admin = admins.is_admin(conn, message.from_user.id)
        if is_admin and data.get('session_id') and data.get('ui_mode') == 'admin':
            target = _admin_queue
        elif is_admin and data.get('ui_mode') != 'student':
            target = admin_home
        else:
            target = student_home
    elif current.startswith(('Admin', 'Edit')) and not admins.is_admin(conn, message.from_user.id):
        target = student_home
    await _call(target, message, state, conn, subjects)


# Журнал: текстове введення оцінок.
router.message(journal_handlers.grade_series_input)(journal_handlers.journal_grade_series)
router.message(journal_handlers.JournalFlow.grade, F.text.regexp(r'^\s*[+-]?\d[\d.,]*\s*$'))(journal_handlers.journal_grade)
router.message(journal_handlers.JournalFlow.due_date, F.text.regexp(r'^\s*(?:-|[\d.]+)\s*$'))(journal_handlers.journal_due_date)
router.callback_query(F.message.chat.type == 'private', F.data.startswith('jr:'))(journal_handlers.journal_action)
