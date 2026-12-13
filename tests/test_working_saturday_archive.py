from datetime import date, datetime
from zoneinfo import ZoneInfo

from queue_bot.services import schedule, working_days


def test_saturday_moves_to_archive_at_1330_without_losing_history(conn, monkeypatch):
    working_days.set_working_saturday(conn, '2026-10-31', 'monday', 'denominator')
    working_days.set_working_saturday(conn, '2026-11-07', 'tuesday', 'numerator')
    tz = ZoneInfo('Europe/Kyiv')
    monkeypatch.setattr(working_days, 'now_in_kyiv', lambda: datetime(2026, 10, 31, 13, 29, 59, tzinfo=tz))
    active, archived = working_days.split_working_saturdays(conn)
    assert len(active) == 2 and archived == []
    assert working_days.get_next_saturday() == date(2026, 10, 31)
    monkeypatch.setattr(working_days, 'now_in_kyiv', lambda: datetime(2026, 10, 31, 13, 30, tzinfo=tz))
    active, archived = working_days.split_working_saturdays(conn)
    assert [r['date'] for r in active] == ['2026-11-07']
    assert [r['date'] for r in archived] == ['2026-10-31']
    assert working_days.get_next_saturday() == date(2026, 11, 7)
    assert working_days.get_working_saturday(conn, '2026-10-31')['replaces_day'] == 'monday'
    lessons, _ = schedule.get_actual_schedule(conn, {'monday': [{'pair': 1, 'subject': 'Історичний предмет'}]}, date(2026, 10, 31))
    assert lessons[0]['subject'] == 'Історичний предмет'
    assert working_days.get_working_saturday(conn, '2026-11-14') is None


def test_archive_survives_restart_and_uses_kyiv_clock(conn, db_path):
    from queue_bot.storage.database import connect
    working_days.set_working_saturday(conn, '2026-10-31', 'monday')
    # 11:30 UTC is 13:30 Kyiv after the October clock change.
    now = datetime.fromisoformat('2026-10-31T11:30:00+00:00')
    reopened = connect(db_path)
    try:
        active, archived = working_days.split_working_saturdays(reopened, now=now)
        assert active == [] and archived[0]['date'] == '2026-10-31'
    finally:
        reopened.close()

import pytest
from types import SimpleNamespace
from unittest.mock import AsyncMock

@pytest.mark.asyncio
@pytest.mark.parametrize('handler,data', [
    ('admin_set_working_saturday_day','ws_set:2026-10-31:tuesday'),
    ('admin_set_parity_working_saturday','ws_setpar:2026-10-31:numerator'),
    ('admin_cancel_working_saturday','ws_cancel:2026-10-31'),
])
async def test_stale_telegram_controls_cannot_change_archived_history(conn, monkeypatch, handler, data):
    from queue_bot.handlers.admin import schedule as handlers
    working_days.set_working_saturday(conn,'2026-10-31','monday','denominator')
    monkeypatch.setattr(working_days,'now_in_kyiv',lambda:datetime(2026,10,31,13,30,tzinfo=working_days.ARCHIVE_TZ))
    callback=SimpleNamespace(data=data,from_user=SimpleNamespace(id=100),answer=AsyncMock(),message=AsyncMock())
    await getattr(handlers,handler)(callback,conn)
    row=working_days.get_working_saturday(conn,'2026-10-31')
    assert row is not None and row['replaces_day']=='monday' and row['week_type']=='denominator'
    assert 'архів' in callback.answer.await_args.args[0].lower()


@pytest.mark.asyncio
async def test_saturday_preview_does_not_send_and_confirmation_rechecks_archive(conn, monkeypatch):
    from queue_bot.handlers.admin import schedule as handlers
    from queue_bot.services import updates

    day = '2026-10-31'
    working_days.set_working_saturday(conn, day, 'monday', 'denominator')
    now = datetime(2026, 10, 31, 10, tzinfo=working_days.ARCHIVE_TZ)
    monkeypatch.setattr(working_days, 'now_in_kyiv', lambda: now)
    send = AsyncMock(return_value=(1, 0))
    monkeypatch.setattr(updates, 'broadcast_message_to_users', send)
    monkeypatch.setattr(updates, 'get_active_user_ids', lambda conn: [1])
    callback = SimpleNamespace(data=f'ws_bc:{day}', from_user=SimpleNamespace(id=100),
                               answer=AsyncMock(), message=AsyncMock(), bot=AsyncMock())
    await handlers.admin_broadcast_working_saturday_prompt(callback, conn)
    send.assert_not_awaited()
    keyboard = callback.message.edit_text.await_args.kwargs['reply_markup']
    callback.data = keyboard.inline_keyboard[0][0].callback_data
    assert callback.data.startswith(f'ws_bc_send:{day}:')
    now = now.replace(hour=14)
    await handlers.admin_broadcast_working_saturday_send(callback, conn)
    assert 'архів' in callback.answer.await_args.args[0].lower()
    send.assert_not_awaited()


def test_pairs_count_keeps_first_pairs_and_survives_day_change(conn):
    data = {'monday': [{'pair': n, 'subject': f'P{n}'} for n in (2, 3, 4, 5)]}
    working_days.set_working_saturday(conn, '2026-11-14', 'monday')
    working_days.set_working_saturday_pairs(conn, '2026-11-14', 2)
    working_days.set_working_saturday(conn, '2026-11-14', 'monday', 'numerator')
    lessons, _ = schedule.get_actual_schedule(conn, data, date(2026, 11, 14))
    assert [l['number'] for l in lessons] == [2, 3]
    working_days.set_working_saturday_pairs(conn, '2026-11-14', None)
    lessons, _ = schedule.get_actual_schedule(conn, data, date(2026, 11, 14))
    assert len(lessons) == 4


def test_saturday_announcement_lists_pairs():
    from queue_bot.handlers.admin.schedule import format_saturday_pairs
    text = format_saturday_pairs([
        {'number': 2, 'subject': 'Веб', 'startTime': '10:00', 'endTime': '11:20'},
        {'number': 2, 'subject': 'Бази <даних>', 'startTime': '10:00', 'endTime': '11:20'},
        {'number': 3, 'subject': 'ООП', 'startTime': '', 'endTime': ''},
    ])
    assert text == ('⏰ <b>2 пара</b> (10:00–11:20) — Веб / Бази &lt;даних&gt;\n'
                    '⏰ <b>3 пара</b> — ООП\n')


@pytest.mark.asyncio
async def test_confirmation_cannot_repeat_broadcast_even_with_a_new_preview(conn, monkeypatch):
    import asyncio
    from queue_bot.handlers.admin import schedule as handlers
    from queue_bot.services import updates

    day = '2026-10-31'
    working_days.set_working_saturday(conn, day, 'monday', 'denominator')
    now = datetime(2026, 10, 31, 10, tzinfo=working_days.ARCHIVE_TZ)
    monkeypatch.setattr(working_days, 'now_in_kyiv', lambda: now)
    send = AsyncMock(return_value=(1, 0))
    monkeypatch.setattr(updates, 'broadcast_message_to_users', send)
    monkeypatch.setattr(updates, 'get_active_user_ids', lambda conn: [1])
    monkeypatch.setattr(handlers, 'render_working_saturday_panel', AsyncMock())
    cb = SimpleNamespace(data=f'ws_bc_prompt:{day}', from_user=SimpleNamespace(id=100),
                         message=AsyncMock(), answer=AsyncMock(), bot=AsyncMock())
    await handlers.admin_broadcast_working_saturday_prompt(cb, conn)
    cb.data = cb.message.edit_text.await_args.kwargs['reply_markup'].inline_keyboard[0][0].callback_data
    working_days.set_working_saturday(conn, day, 'tuesday', 'numerator')
    await handlers.admin_broadcast_working_saturday_send(cb, conn)
    send.assert_not_awaited()
    cb.data = f'ws_bc_prompt:{day}'
    await handlers.admin_broadcast_working_saturday_prompt(cb, conn)
    cb.data = cb.message.edit_text.await_args.kwargs['reply_markup'].inline_keyboard[0][0].callback_data
    await asyncio.gather(*(handlers.admin_broadcast_working_saturday_send(cb, conn) for _ in range(2)))
    await handlers.admin_broadcast_working_saturday_send(cb, conn)
    send.assert_awaited_once()
