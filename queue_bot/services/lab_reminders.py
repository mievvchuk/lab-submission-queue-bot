"""Щотижневе нагадування про незакриті роботи — лише тим, хто сам його ввімкнув."""
import asyncio
import html
import logging
from contextlib import suppress
from datetime import datetime

from aiogram.exceptions import TelegramAPIError

from queue_bot.services import lab_progress, schedule
from queue_bot.services.restrictions import restriction_message

log = logging.getLogger(__name__)
WEEKDAY, HOUR = 6, 18  # Неділя, 18:00 за Києвом
CHECK_SECONDS = 600


async def send_due(bot, conn, subjects, *, now=None):
    now = now or datetime.now(schedule.UK_TZ)
    if now.weekday() != WEEKDAY or now.hour < HOUR:
        return 0
    week = '{}-{}'.format(*now.isocalendar()[:2])
    rows = conn.execute('SELECT telegram_id FROM users WHERE notify_labs AND telegram_id > 0 AND deleted_at IS NULL').fetchall()
    sent = 0
    for row in rows:
        telegram_id = row['telegram_id']
        if restriction_message(conn, telegram_id) or not _claim(conn, telegram_id, week):
            continue
        text = message(lab_progress.view(conn, telegram_id, subjects))
        if text:
            with suppress(TelegramAPIError):
                await bot.send_message(telegram_id, text)
                sent += 1
    return sent


def message(progress):
    lines = []
    for subject in progress['subjects']:
        missing = [work['title'] for work in subject['works'] if work['status'] == 'missing']
        if missing:
            lines.append(f"• <b>{html.escape(subject['name'])}</b>: {html.escape(', '.join(missing))}")
    if not lines:
        return ''
    return ('🧪 <b>Ще не здано</b>\n\n' + '\n'.join(lines) +
            '\n\n<i>Вимкнути нагадування: «👤 Мій профіль» → «🔔 Сповіщення й приватність».</i>')


def _claim(conn, telegram_id, week):
    """Позначаємо тиждень до надсилання, тож перезапуск бота не дублює нагадування."""
    return conn.execute("""INSERT INTO bot_state(key, value) VALUES (?, ?)
        ON CONFLICT(key) DO UPDATE SET value = excluded.value WHERE bot_state.value <> excluded.value
        RETURNING key""", (f'lab_reminder:{telegram_id}', week)).fetchone() is not None


async def watch(bot, conn, subjects):
    while True:
        try:
            await send_due(bot, conn, subjects)
        except Exception as error:
            from queue_bot.services import diagnostics
            await diagnostics.report(error, bot=bot, conn=conn, context={'source': 'worker', 'operation': 'lab_reminders'})
        await asyncio.sleep(CHECK_SECONDS)
