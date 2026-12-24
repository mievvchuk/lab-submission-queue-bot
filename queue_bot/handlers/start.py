import html

from aiogram import F, Router
from aiogram.filters import Command, StateFilter
from aiogram.fsm.context import FSMContext
from aiogram.fsm.state import State, StatesGroup
from aiogram.types import CallbackQuery, Message, ReplyKeyboardRemove

from queue_bot.handlers import ui
from queue_bot.handlers.common import (
    get_reply_menu,
    make_keyboard,
    make_reply_keyboard,
    notify_admins_user_registered,
    show,
)
from queue_bot.services import admins, users
from queue_bot.services.errors import BotError
from queue_bot.services.subgroups import PROMPT, subgroup_keyboard

router = Router()
router.message.filter(F.chat.type == "private")
fallback_router = Router()  # підключається в bot.py останнім

class NameForm(StatesGroup):
    registration = State()
    reporting_bug = State()
    admin_replying_bug = State()


@router.message(Command("start"), StateFilter("*"))
async def start(message: Message, state: FSMContext, conn):
    await state.clear()
    from queue_bot.services.maintenance import get_maintenance_end_time, is_maintenance_active
    if is_maintenance_active(conn):
        end_t = get_maintenance_end_time(conn)
        await message.answer(
            f"🛠 <b>Увага: увімкнено режим технічних робіт (до {end_t})!</b>\n"
            f"Для студентів доступ та кнопки тимчасово деактивовано.\n"
            f"Ви маєте повний доступ як адміністратор.",
            reply_markup=get_reply_menu(conn, message.from_user.id),
        )
        return
    if users.get_user(conn, message.from_user.id):
        from queue_bot.handlers.navigation import student_home
        await student_home(message, state, conn)
        return
    await message.answer(
        "👋 <b>Вітаємо!</b> Тут можна записатися в чергу на здачу лабораторних, "
        "стежити за зданими роботами й дивитися розклад.\n\nДля початку напишіть своє <b>прізвище та ім'я</b>:",
        reply_markup=ReplyKeyboardRemove(),
    )
    await state.set_state(NameForm.registration)


@router.message(NameForm.registration, F.text)
async def register(message: Message, state: FSMContext, conn):
    try:
        new_user = users.register_user(conn, message.from_user.id, message.text)
    except BotError as error:
        await message.answer(f"{error}\nСпробуйте ще раз:")
        return
    await state.clear()
    await notify_admins_user_registered(
        message.bot, conn, new_user, username=message.from_user.username
    )
    await message.answer(
        "✅ Ім’я збережено.\n\n" + PROMPT,
        reply_markup=subgroup_keyboard(),
    )


@router.message(Command("subgroup"), StateFilter("*"))
async def choose_subgroup(message: Message, state: FSMContext, conn):
    user = users.get_user(conn, message.from_user.id)
    if not user:
        raise BotError("Спочатку зареєструйтесь: /start")
    await state.clear()
    current = f"Ваша підгрупа: {user['subgroup']}.\n\n" if user["subgroup"] else ""
    await message.answer(current + PROMPT, reply_markup=subgroup_keyboard())


@router.callback_query(F.data.in_({"subgroup:1", "subgroup:2"}), StateFilter("*"))
async def save_subgroup(callback: CallbackQuery, state: FSMContext, conn):
    subgroup = int(callback.data.split(":")[1])
    users.set_subgroup(conn, callback.from_user.id, subgroup)
    await state.clear()
    await show(callback, f"✅ Підгрупу збережено: {subgroup}.")
    await callback.bot.send_message(
        callback.from_user.id,
        "🏠 <b>Головне меню</b>\nОберіть розділ на клавіатурі внизу. Як користуватися ботом — /help.",
        reply_markup=get_reply_menu(conn, callback.from_user.id),
    )


# ---------- Повідомлення про баги (Баг-репорти) ----------

@router.message(Command("bug"), StateFilter("*"))
@router.message(F.text == ui.BUG, StateFilter("*"))
async def start_bug_report(message: Message, state: FSMContext, conn):
    if not users.get_user(conn, message.from_user.id):
        raise BotError("Спочатку зареєструйтесь: /start")
    await state.clear()
    await state.set_state(NameForm.reporting_bug)
    await message.answer(
        "🐞 <b>Повідомити про баг</b>\n\n"
        "Опишіть, що натискали і що сталося. Можна надіслати скріншот із підписом.",
        reply_markup=make_keyboard([[(ui.CANCEL, "profile:open")]]),
    )


@router.message(NameForm.reporting_bug)
async def receive_bug_report(message: Message, state: FSMContext, conn):
    from queue_bot.services import bugs

    photo_id = message.photo[-1].file_id if message.photo else None
    text = (message.text or message.caption or "").strip()

    try:
        report_id = bugs.create_bug_report(
            conn,
            telegram_id=message.from_user.id,
            text=text,
            username=message.from_user.username,
            photo_file_id=photo_id,
            fallback_name=message.from_user.full_name or "Студент",
        )
    except BotError as err:
        await message.answer(f"⚠️ {err}\nНадішліть опис текстом.",
                             reply_markup=make_keyboard([[(ui.CANCEL, "profile:open")]]))
        return

    await bugs.notify_admins_new_bug(message.bot, conn, report_id)
    await state.clear()
    await message.answer(
        f"✅ <b>Дякуємо! Баг-репорт #{report_id} передано адміністраторам.</b>\n"
        "Відповідь, якщо буде потрібна, прийде в цей чат.",
    )


@router.message(F.text == "🐞 Баг-репорти", StateFilter("*"))
async def admin_view_bug_reports(message: Message, state: FSMContext, conn):
    if not admins.is_owner(conn, message.from_user.id):
        await message.answer("⛔ Цей розділ доступний лише власнику бота.")
        return
    from aiogram.types import InlineKeyboardButton, InlineKeyboardMarkup
    from queue_bot.handlers.common import get_admin_settings_menu
    from queue_bot.services import bugs
    from queue_bot.services.maintenance import is_maintenance_active

    open_reports = bugs.list_bug_reports(conn, status="open", limit=10)
    if not open_reports:
        await message.answer(
            "🐞 <b>Баг-репорти</b>\n\n🎉 Наразі нових нерозглянутих баг-репортів немає!",
            reply_markup=get_admin_settings_menu(is_maintenance=is_maintenance_active(conn)),
        )
        return

    await message.answer(
        f"🐞 <b>Відкриті баг-репорти ({len(open_reports)}):</b>",
        reply_markup=get_admin_settings_menu(is_maintenance=is_maintenance_active(conn)),
    )
    for rep in open_reports[:5]:
        card_text = bugs.format_bug_report_card(rep)
        kb = InlineKeyboardMarkup(
            inline_keyboard=[
                [
                    InlineKeyboardButton(text="💬 Відповісти студенту", callback_data=f"bug_reply:{rep['id']}"),
                    InlineKeyboardButton(text="✅ Вирішено", callback_data=f"bug_resolve:{rep['id']}"),
                ]
            ]
        )
        if rep["photo_file_id"]:
            # Повний опис може перевищити ліміт підпису Telegram (1024 символи), тому він окремо.
            await message.answer_photo(rep["photo_file_id"], caption=f"🐞 Скріншот до звернення #{rep['id']}")
        await message.answer(card_text, reply_markup=kb)


@router.callback_query(F.data.startswith("bug_resolve:"))
async def admin_resolve_bug_callback(callback: CallbackQuery, conn):
    if not admins.is_owner(conn, callback.from_user.id):
        await callback.answer("Тільки для власника бота.", show_alert=True)
        return
    from contextlib import suppress
    from queue_bot.services import bugs

    report_id = int(callback.data.split(":")[1])
    report = bugs.get_bug_report(conn, report_id)
    if not report:
        await callback.answer("Баг-репорт не знайдено.", show_alert=True)
        return

    bugs.resolve_bug_report(conn, report_id)
    await callback.answer("Позначено як вирішений!")

    updated_card = bugs.format_bug_report_card(bugs.get_bug_report(conn, report_id))
    with suppress(Exception):
        if callback.message.photo:
            await callback.message.edit_reply_markup(reply_markup=None)
        else:
            await callback.message.edit_text(text=updated_card, reply_markup=None)

    with suppress(Exception):
        await callback.bot.send_message(
            report["user_telegram_id"],
            f"✅ <b>Ваш баг-репорт #{report_id} розглянуто та позначено як вирішений!</b>\n"
            "Дякуємо, що допомагаєте робити бота кращим.",
        )


@router.callback_query(F.data.startswith("bug_reply:"))
async def admin_reply_bug_callback(callback: CallbackQuery, state: FSMContext, conn):
    if not admins.is_owner(conn, callback.from_user.id):
        await callback.answer("Тільки для власника бота.", show_alert=True)
        return
    from queue_bot.services import bugs

    report_id = int(callback.data.split(":")[1])
    report = bugs.get_bug_report(conn, report_id)
    if not report:
        await callback.answer("Баг-репорт не знайдено.", show_alert=True)
        return

    await state.set_state(NameForm.admin_replying_bug)
    await state.update_data(reply_bug_id=report_id)
    await callback.answer()
    await callback.message.answer(
        f"💬 <b>Відповідь на баг-репорт #{report_id}</b> (студент: <b>{html.escape(report['user_name'])}</b>)\n\n"
        "Напишіть текст відповіді в чат — бот надішле її студенту та позначить звернення вирішеним 👇",
        reply_markup=make_reply_keyboard([[ui.CANCEL]]),
    )


@router.message(NameForm.admin_replying_bug, F.text)
async def admin_send_bug_reply(message: Message, state: FSMContext, conn):
    if not admins.is_owner(conn, message.from_user.id):
        await state.clear()
        return
    from contextlib import suppress
    from queue_bot.handlers.common import get_admin_reply_menu
    from queue_bot.services import bugs

    data = await state.get_data()
    report_id = data.get("reply_bug_id")
    report = bugs.get_bug_report(conn, report_id) if report_id else None
    if not report:
        await state.clear()
        await message.answer("Баг-репорт не знайдено.", reply_markup=get_admin_reply_menu())
        return

    reply_text = message.text.strip()
    bugs.resolve_bug_report(conn, report_id, admin_reply=reply_text)
    await state.clear()

    delivered = False
    with suppress(Exception):
        await message.bot.send_message(
            report["user_telegram_id"],
            f"💬 <b>Відповідь адміністратора на ваш баг-репорт #{report_id}:</b>\n\n"
            f"{html.escape(reply_text)}",
        )
        delivered = True

    status_note = "доставлено студенту" if delivered else "збережено (не вдалося доставити в ПП)"
    await message.answer(
        f"✅ <b>Відповідь на баг-репорт #{report_id} ({status_note})!</b>",
        reply_markup=get_admin_reply_menu(),
    )


@fallback_router.message(F.chat.type == "private", StateFilter("*"))
async def unknown_message(message: Message, conn):
    """Спрацьовує останнім: текст або кнопка, яких бот не знає (наприклад, зі старої клавіатури)."""
    if not users.get_user(conn, message.from_user.id):
        await message.answer("Щоб почати, надішліть /start.")
        return
    await message.answer("🤔 Не впізнав цю команду. Оберіть розділ у меню внизу або надішліть /help.",
                         reply_markup=get_reply_menu(conn, message.from_user.id))


@fallback_router.callback_query(StateFilter("*"))
async def stale_button(callback: CallbackQuery):
    """Спрацьовує останнім: кнопка не належить жодному обробнику (застаріла)."""
    await show(callback, "Ця кнопка застаріла. Відкрийте потрібний розділ у меню внизу або натисніть /start.")
