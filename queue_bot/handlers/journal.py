"""Private Telegram screens backed by the same grade records as the Mini App."""

import asyncio
import html
import logging
import re
from datetime import date, datetime
from uuid import uuid4

from aiogram.exceptions import TelegramNetworkError, TelegramServerError
from aiogram.fsm.state import State, StatesGroup
from aiogram.types import BufferedInputFile, InlineKeyboardButton, InlineKeyboardMarkup, InputMediaPhoto

from queue_bot.handlers.common import journal_web_app, show
from queue_bot.services import admins, journal, journal_overview_image
from queue_bot.services.errors import BotError
from queue_bot.services.journal_layout import RESULT_NUMBERS, attestation_grade, credit_text, is_result, result_title


log = logging.getLogger(__name__)
_TEMPORARY_SEND_ERRORS = (TelegramNetworkError, TelegramServerError)
_SEND_RETRY_DELAY = 0.75


async def _retry_send(send, *args, **kwargs):
    try:
        return await send(*args, **kwargs)
    except _TEMPORARY_SEND_ERRORS:
        await asyncio.sleep(_SEND_RETRY_DELAY)
        return await send(*args, **kwargs)


class JournalFlow(StatesGroup):
    browsing = State()
    grade = State()
    due_date = State()


def _period_label(period):
    year, semester = period.split(":")
    return f"{year} · семестр {semester}"


def _avg(data, student_id, subject_key, number):
    stats = data["averages"].get(str(student_id), {}).get(subject_key, {}).get(str(number), {})
    if number in (1, 2):
        mark = attestation_grade(stats)
        return "—" if mark is None else str(mark)
    average = stats.get("average")
    return f"{average:.2f}" if average is not None else "—"


def _cell_index(data, student_id, subject_key):
    return {(r["kind"], r["number"], r["part"]): r for r in data["records"]
            if r["user_id"] == student_id and r["subject_key"] == subject_key}


def _grade_text(record):
    if record and record["kind"] == "credit":
        return credit_text(record["grade"])
    return f"{record['grade']:g}" if record else "—"


def _result_cells(data, subject, records):
    """Підсумкові результати предмета: зайвий тип контролю показуємо, лише якщо він уже внесений."""
    control = data["controls"].get(subject["key"])
    return [(kind, number) for kind, numbers in RESULT_NUMBERS.items() for number in numbers
            if kind not in ("exam", "credit") or control in (None, kind) or (kind, number, 1) in records]


def _work_button(work, records, button, attestation):
    number = work["number"]
    grades = " / ".join(_grade_text(records.get(("lab", number, part))) for part in range(1, work["parts"] + 1))
    title = f"{work['title']} · {grades}"
    if work["parts"] == 1:
        return button(title, "cell", "lab", number, 1, attestation)
    return button(title, "parts", number, attestation)


async def _render(event, state, data, context, screen="subjects", *args, note=None):
    context = context.copy()
    token = uuid4().hex[:10]
    actions = []
    rows = []
    target = context.get("student") or data["viewer_id"]
    student = next((row for row in data["students"] if row["id"] == target), None)
    subject = next((row for row in data["subjects"] if row["key"] == context.get("subject")), None)
    records = _cell_index(data, target, subject["key"]) if subject else {}
    lines = [f"📘 <b>Електронний журнал</b>\n{_period_label(data['period'])}"]
    flow = JournalFlow.browsing

    def button(label, action, *values):
        index = len(actions)
        actions.append([action, *values])
        return InlineKeyboardButton(text=label, callback_data=f"jr:{token}:{index}")

    def paged(items, page, action, *values, size=8):
        last = (len(items) - 1) // size
        page = max(0, min(page, last))
        for item in items[page * size:(page + 1) * size]:
            rows.append([item])
        navigation = []
        if page > 0:
            navigation.append(button("‹ Попередні", action, *values, page - 1))
        if page < last:
            navigation.append(button("Наступні ›", action, *values, page + 1))
        if navigation:
            rows.append(navigation)

    if screen in ("overview", "group_overview"):
        group = screen == "group_overview"
        lines.append("\n<b>Журнал групи</b> · дві окремі таблиці за атестаціями." if group else "\n<b>Мої оцінки</b>")
        if group:
            if data["hidden_students"]:
                lines.append(f"Не показано студентів: {data['hidden_students']}. Вони не дозволили показ оцінок групі.")
            rows.append([button("📊 Мої оцінки", "overview")])
        else:
            if target_app := journal_web_app():
                rows.append([InlineKeyboardButton(text="📱 Відкрити в Мініапці", web_app=target_app)])
            rows.append([button("✏️ Змінити оцінки", "subjects")])
            if context["admin"]:
                rows.append([button("👥 Журнал групи", "group_overview")])
        if len(data["periods"]) > 1 or not group:
            rows.append([button("📅 Навчальний період", "periods")])
        if note:
            rows.append([button("🔄 Повторити зображення", screen)])

    elif screen == "subjects":
        lines.append("\n<b>Мої оцінки</b>\nОберіть предмет.")
        lines.append("Швидке введення: <code>Назва предмета 4545544</code>. Кожна цифра — окрема оцінка.")
        paged([button(s["name"], "subject", s["key"]) for s in data["subjects"]], args[0] if args else 0, "subjects")
        rows.append([button("‹ До відомості", "overview")])

    elif screen == "periods":
        lines.append("\nОберіть навчальний період.")
        paged([button(_period_label(p), "period", p) for p in data["periods"]], args[0] if args else 0, "periods")
        rows.append([button("‹ До відомості", context.get("overview", "overview"))])

    else:
        if not subject or not student:
            raise BotError("Оберіть предмет і студента ще раз.")
        lines.append(f"\n<b>{html.escape(subject['name'])}</b>")
        if data["group"]:
            lines.append(html.escape(student["name"]))
        if screen == "subject":
            if subject.get("coursework_for"):
                record = records.get(("lab", 1, 1))
                lines.append(f"Оцінка: <b>{_grade_text(record)}</b>")
                lines.append("Оцінка входить до середнього балу другої атестації та семестру з основного предмета.")
                rows.append([button("✏️ Змінити оцінку" if record else "➕ Додати оцінку", "cell", "lab", 1, 1, 0)])
            else:
                available = {work["attestation"] for work in subject["labs"]}
                selected = args[0] if args else context.get("attestation")
                if selected not in (1, 2):
                    selected = min(available, default=1)
                context["attestation"] = selected
                page = args[1] if len(args) > 1 else 0
                context["works_page"] = page
                tabs, dates = [], []
                for n in (1, 2):
                    due = next((d["due_date"] for d in data["dates"] if d["subject_key"] == subject["key"] and d["number"] == n), None)
                    when = f" · {date.fromisoformat(due):%d.%m.%Y}" if due else ""
                    lines.append(f"Атестація {n}: <b>{_avg(data, target, subject['key'], n)}</b>{when}")
                    tabs.append(button(f"{'✓ ' if n == selected else ''}Атестація {n}", "subject", n))
                    if data["can_set_dates"]:
                        dates.append(button(f"Дата {n}", "due", n))
                lines.append(f"Семестр: <b>{_avg(data, target, subject['key'], 'all')}</b>")
                rows.append(tabs)
                entries = [_work_button(work, records, button, selected)
                           for work in subject["labs"] if work["attestation"] == selected]
                paged(entries, page, "subject", selected)
                if not entries:
                    lines.append(f"\nДля атестації {selected} робіт ще немає.")
                if dates:
                    rows.append(dates)
                rows.append([button("🎓 Підсумкові результати", "results")])
                configured = {("lab", work["number"], p) for work in subject["labs"] for p in range(1, work["parts"] + 1)}
                if any(cell not in configured and not is_result(*cell[:2]) for cell in records):
                    rows.append([button("🗂 Попередні записи", "works", 0)])
            rows.append([button("🖼 Зображення оцінок", "image")])
            rows.append([button("‹ До предметів", "subjects")])

        elif screen == "results":
            lines.append("\n<b>Підсумкові результати</b>\nЗапишіть оцінки, які ви фактично отримали. "
                         "Середній бал за роботи від них не змінюється.")
            for kind, number in _result_cells(data, subject, records):
                text = f"{result_title(kind, number)} · {_grade_text(records.get((kind, number, 1)))}"
                rows.append([button(text, "cell", kind, number, 1, 0)])
            rows.append([button("‹ До предмета", "subject")])

        elif screen == "works":
            attestation, *page = args
            lines.append(f"\n<b>{f'Атестація {attestation}' if attestation else 'Попередні записи'}</b>")
            if attestation:
                entries = [_work_button(w, records, button, attestation) for w in subject["labs"] if w["attestation"] == attestation]
            else:
                configured = {("lab", w["number"], p) for w in subject["labs"] for p in range(1, w["parts"] + 1)}
                entries = [button(f"{'ЛР' if kind == 'lab' else 'Атестація'} {n} · оцінка {p}: {_grade_text(rec)}", "cell", kind, n, p, 0)
                           for (kind, n, p), rec in records.items() if (kind, n, p) not in configured and not is_result(kind, n)]
            if not entries:
                lines.append("Робіт у цьому розділі немає.")
            paged(entries, page[0] if page else 0, "works", attestation)
            rows.append([button("‹ До предмета", "subject")])

        elif screen == "parts":
            number, attestation = args
            work = next((w for w in subject["labs"] if w["number"] == number), None)
            if not work:
                raise BotError("Робота більше не доступна. Відкрийте предмет знову.")
            lines.append(f"\n<b>{html.escape(work['title'])}</b>\nОберіть оцінку.")
            for part in range(1, work["parts"] + 1):
                label = f"Оцінка {part} · {_grade_text(records.get(('lab', number, part)))}"
                rows.append([button(label, "cell", "lab", number, part, attestation)])
            rows.append([button("‹ До робіт", "subject", attestation, context.get("works_page", 0))])

        elif screen == "cell":
            kind, number, part, attestation = args
            record = records.get((kind, number, part))
            work = next((w for w in subject["labs"] if kind == "lab" and w["number"] == number), None)
            if record and not record["can_edit"]:
                raise BotError("Цю оцінку може редагувати лише її власник або адміністратор.")
            result = is_result(kind, number) and not subject.get("coursework_for")
            if not record and not result and (not work or part > work["parts"]):
                raise BotError("Такої клітинки в журналі немає.")
            title = work["title"] if work else f"ЛР {number}" if kind == "lab" else result_title(kind, number)
            part_label = "" if subject.get("coursework_for") or kind != "lab" else f" · оцінка {part}"
            lines.append(f"\n<b>{html.escape(title)}{part_label}</b>\nПоточна оцінка: {_grade_text(record)}")
            if record and record.get("note"):
                lines.append(f"Примітка: {html.escape(record['note'])}")
            if kind == "credit":
                lines.append("Оберіть результат заліку.")
            elif result:
                lines.append("Оберіть фактично отриману оцінку.")
            else:
                lines.append("Оберіть бал або надішліть число від 0 до 5. Дробову оцінку можна ввести через кому.")
            context["draft"] = dict(period=data["period"], user_id=target, subject_key=subject["key"], kind=kind,
                                    number=number, part=part, note=record.get("note", "") if record else "")
            if record:
                context["draft"].update(record_id=record["id"], revision=record["revision"])
            if subject.get("coursework_for"):
                context["return_to"] = ["subject"]
            elif result:
                context["return_to"] = ["results"]
            elif attestation == 0:
                context["return_to"] = ["works", 0]
            elif work and work["parts"] > 1:
                context["return_to"] = ["parts", number, attestation]
            else:
                context["return_to"] = ["subject", attestation, context.get("works_page", 0)]
            if kind == "credit":
                rows.append([button(credit_text(n), "grade", n) for n in (1, 0)])
            else:
                rows.extend([[button(str(n), "grade", n) for n in range(first, first + 3)] for first in (0, 3)])
            if record:
                rows.append([button("🗑 Видалити оцінку", "confirm_delete_grade", _grade_text(record), *args)])
            rows.append([button("❌ Скасувати", *context["return_to"])])
            flow = JournalFlow.grade

        elif screen == "confirm_delete_grade":
            grade, *cell = args
            lines.append(f"Видалити оцінку <b>{grade}</b>?")
            rows.append([button("🗑 Так, видалити", "delete_grade")])
            rows.append([button("❌ Скасувати", "cell", *cell)])

        elif screen == "due":
            if not data["can_set_dates"]:
                raise BotError("Дату атестації може змінити лише власник бота.")
            number, = args
            lines.append(f"\n<b>Дата атестації {number}</b>\nНадішліть дату у форматі ДД.ММ.РРРР або «-», щоб прибрати її.")
            context["due_number"] = number
            rows.append([button("❌ Скасувати", "subject")])
            flow = JournalFlow.due_date

    if note:
        lines.append(f"\n{note}")
    context.update(token=token, actions=actions)
    previous_flow = await state.get_state()
    previous_context = (await state.get_data()).get("journal")
    await state.set_state(flow)
    await state.update_data(journal=context)
    markup = InlineKeyboardMarkup(inline_keyboard=rows)
    try:
        if hasattr(event, "message"):
            await _retry_send(show, event, "\n".join(lines), markup)
        else:
            await _retry_send(event.answer, "\n".join(lines), reply_markup=markup)
    except _TEMPORARY_SEND_ERRORS:
        current_context = (await state.get_data()).get("journal")
        if current_context and current_context["token"] == token:
            await state.set_state(previous_flow)
            await state.update_data(journal=previous_context)
        raise


def _view(conn, uid, subjects, context, *, group=False):
    context["admin"] = admins.is_admin(conn, uid)
    return journal.view(conn, uid, subjects, group=group, period=context.get("period"))


async def _deliver_overview(message, pages, label, check_access, *, protect_content):
    # Telegram albums accept 2–10 images. A short report is one photo.
    for start in range(0, len(pages), 10):
        check_access()
        batch = pages[start:start + 10]
        files = [BufferedInputFile(content, filename=f"journal-{start + i}.png")
                 for i, content in enumerate(batch, 1)]
        if len(files) == 1:
            await _retry_send(message.answer_photo, files[0], caption=label, protect_content=protect_content)
        else:
            media = [InputMediaPhoto(media=file, caption=label if index == 0 else None)
                     for index, file in enumerate(files)]
            await _retry_send(message.answer_media_group, media=media, protect_content=protect_content)


async def _overview(event, state, conn, subjects, context, *, group=False):
    context.pop("student", None)
    uid = event.from_user.id
    data = _view(conn, uid, subjects, context, group=group)
    context["period"] = data["period"]
    context["overview"] = screen = "group_overview" if group else "overview"
    message = event.message if hasattr(event, "message") else event
    if group:
        reports = []
        for attestation in (1, 2):
            columns, rows = journal_overview_image.group_attestation_table(
                data["subjects"], data["students"], data["averages"], attestation=attestation,
            )
            pages = await asyncio.to_thread(
                journal_overview_image.render_group, data["period"], columns, rows, attestation=attestation,
            )
            reports.append((f"Журнал групи · Атестація {attestation}", pages))

        def check_access():
            admins.require_admin(conn, uid)
    else:
        student = next(row for row in data["students"] if row["id"] == data["viewer_id"])
        sections = journal_overview_image.personal_sections(data["subjects"], data["records"], data["viewer_id"])
        own_averages = data["averages"].get(str(data["viewer_id"]), {})
        summaries = {subject["name"]: own_averages.get(subject["key"], {}) for subject in data["subjects"]}
        pages = await asyncio.to_thread(
            journal_overview_image.render_personal, student["name"], data["period"], sections, summaries,
        )
        reports = [("Мої оцінки", pages)]

        def check_access():
            return None

    note = None
    for label, pages in reports:
        try:
            await _deliver_overview(message, pages, label, check_access,
                                    protect_content=group and not admins.is_owner(conn, uid))
        except _TEMPORARY_SEND_ERRORS as error:
            log.warning("Could not deliver a journal overview after retry: %s", type(error).__name__)
            note = "⚠️ Telegram тимчасово не надіслав усю відомість."
    await _render(event, state, data, context, screen, note=note)


async def open_journal(message, state, conn, subjects):
    await state.clear()
    await _overview(message, state, conn, subjects, {})


async def grade_series_input(message, conn, subjects, raw_state=None):
    text = message.text or ""
    match = re.fullmatch(r"\s*([^\W\d_][^\r\n]*?)\s+([0-9]+)\s*", text)
    if not match:
        return False
    label, digits = match.groups()
    matches = journal.match_subjects(journal.catalog(subjects, conn=conn), label)
    if not matches and raw_state != JournalFlow.browsing.state:
        return False
    return {"journal_subjects": matches, "journal_digits": digits}


async def journal_grade_series(message, state, conn, journal_subjects, journal_digits):
    if not journal_subjects:
        raise BotError("Предмет не знайдено. Вкажіть повну назву або відоме скорочення.")
    if len(journal_subjects) > 1:
        options = ", ".join(subject["name"] for subject in journal_subjects[:5])
        raise BotError(f"Вкажіть точнішу назву. Підходять: {options}.")
    subject, = journal_subjects
    mode = await state.get_state()
    context = (await state.get_data()).get("journal", {}) if mode and mode.startswith("JournalFlow:") else {}
    period = journal.submit_grade_series(conn, message.from_user.id, subject, journal_digits, period=context.get("period"))
    await message.answer(
        f"✅ <b>Ваші оцінки збережено</b>\n{html.escape(subject['name'])} · {_period_label(period)}\n"
        f"Перші {len(journal_digits)} клітинок: {' · '.join(journal_digits)}."
    )


async def journal_action(callback, state, conn, subjects):
    context = (await state.get_data()).get("journal")
    parts = callback.data.split(":")
    if not context or len(parts) != 3 or parts[1] != context["token"] or not parts[2].isdigit():
        raise BotError("Ця кнопка застаріла. Відкрийте «📓 Мої оцінки» знову.")
    index = int(parts[2])
    if not 0 <= index < len(context["actions"]):
        raise BotError("Ця кнопка застаріла.")
    action, *args = context["actions"][index]
    context = context.copy()
    uid = callback.from_user.id
    if action in ("group_overview", "student", "students") or (
        context.get("student") is not None and action not in ("personal", "overview")
    ):
        await _overview(callback, state, conn, subjects, context, group=True)
        return
    if action in ("overview", "personal", "period"):
        if action == "period":
            context["period"] = args[0]
        await _overview(callback, state, conn, subjects, context,
                        group=action == "period" and context.get("overview") == "group_overview")
        return
    if action == "grade":
        await _save_grade(callback, state, conn, subjects, context, args[0])
        return
    if action == "delete_grade":
        journal.delete_grade(conn, uid, context["draft"])
        data = _view(conn, uid, subjects, context)
        destination = context["return_to"]
        if not any(subject["key"] == context["subject"] for subject in data["subjects"]):
            destination = ["subjects"]
        await _render(callback, state, data, context, *destination, note="✅ Оцінку видалено.")
        return
    selecting_subject = action == "subject" and bool(args) and isinstance(args[0], str)
    if selecting_subject:
        context["subject"] = args[0]
        context.pop("attestation", None)
        args = []
    data = _view(conn, uid, subjects, context,
                 group=action == "periods" and context.get("overview") == "group_overview")
    context["period"] = data["period"]
    if action == "image" or selecting_subject:
        note = None
        try:
            await _send_image(callback, data, context)
        except _TEMPORARY_SEND_ERRORS as error:
            log.warning("Could not deliver a journal image after retry: %s", type(error).__name__)
            note = "⚠️ Telegram тимчасово не зміг надіслати таблицю. Натисніть «Зображення оцінок», щоб спробувати ще раз."
        if selecting_subject:
            await _render(callback.message, state, data, context, "subject", note=note)
        elif note:
            await _retry_send(callback.message.answer, note)
        return
    await _render(callback, state, data, context, action, *args)


async def _send_image(callback, data, context):
    from queue_bot.services import journal_image

    target = data["viewer_id"]
    student = next((row for row in data["students"] if row["id"] == target), None)
    subject = next((row for row in data["subjects"] if row["key"] == context.get("subject")), None)
    if not student or not subject:
        raise BotError("Оберіть предмет і студента ще раз.")

    records = [r for r in data["records"] if r["user_id"] == target and r["subject_key"] == subject["key"]]
    averages = data["averages"].get(str(target), {}).get(subject["key"], {})
    linked = next((row["key"] for row in data["subjects"] if row.get("coursework_for") == subject["key"]), None)
    coursework = ([row for row in data["records"] if row["user_id"] == target and row["subject_key"] == linked]
                  if linked else None)
    images = await asyncio.to_thread(
        journal_image.render_journal, subject, student, data["period"], records, averages, coursework,
    )
    for index, content in enumerate(images, 1):
        await _retry_send(
            callback.message.answer_photo, BufferedInputFile(content, filename=f"journal-{index}.png"),
            caption=f"📘 {html.escape(subject['name'])} · {index}/{len(images)}" if len(images) > 1 else None,
            protect_content=False,
        )


async def _save_grade(event, state, conn, subjects, context, value):
    uid = event.from_user.id
    if context.get("student") is not None:
        raise BotError("Оберіть свої оцінки в електронному журналі.")
    journal.submit(conn, uid, subjects, {**context["draft"], "grade": value})
    data = _view(conn, uid, subjects, context)
    await _render(event, state, data, context, *context["return_to"], note="✅ Оцінку збережено.")


async def journal_grade(message, state, conn, subjects):
    context = (await state.get_data())["journal"]
    try:
        value = float(message.text.strip().replace(",", "."))
    except ValueError:
        raise BotError("Введіть число від 0 до 5.") from None
    await _save_grade(message, state, conn, subjects, context, value)


async def journal_due_date(message, state, conn, subjects):
    context = (await state.get_data())["journal"]
    try:
        due = None if message.text.strip() == "-" else datetime.strptime(message.text.strip(), "%d.%m.%Y").date().isoformat()
    except ValueError:
        raise BotError("Вкажіть дату у форматі ДД.ММ.РРРР або «-».") from None
    journal.set_date(conn, message.from_user.id, subjects, {
        "period": context["period"], "subject_key": context["subject"],
        "number": context["due_number"], "due_date": due,
    })
    data = _view(conn, message.from_user.id, subjects, context)
    await _render(message, state, data, context, "subject", note="✅ Дату оновлено.")
