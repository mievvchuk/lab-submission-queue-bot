import asyncio
from datetime import datetime
from unittest.mock import AsyncMock, MagicMock

import pytest

from queue_bot import config
from queue_bot.handlers import schedule as handlers
from queue_bot.services import channel_import, recognition, replacements, schedule, schedule_notifier, updates
from queue_bot.services.errors import BotError


def test_publication_does_not_archive_a_future_day(conn, monkeypatch):
    monkeypatch.setattr(replacements, 'get_today_key', lambda: '2026-12-12')
    for day in ['2026-12-11', '2026-12-14', '2026-12-15']:
        replacements.save_replacement(conn, dict(date=day, lesson_number=1, new_subject='ТЕХ'))
    assert [r['date'] for r in replacements.get_replacements(conn)] == ['2026-12-14', '2026-12-15']
    rows = replacements.get_replacements(conn, from_date='2026-12-11', include_archived=True)
    assert [r['date'] for r in rows if r['is_archived']] == ['2026-12-11']


def test_single_unreadable_photo_cannot_produce_partial_draft():
    result = dict(date='2026-12-14', confidence=.9, tableReadable=False, rows=[
        dict(group='ПІ-231', lessons='8:30', subject='ТЕХ екзамен')])
    with pytest.raises(BotError, match='таблиц'):
        recognition._parse_result(result, 'ПІ-231', '2026-12-14', True, {})


@pytest.mark.parametrize('number, subject', [(None, 'ТЕХ'), ('11-22', 'ТЕХ'), ('?', 'ТЕХ'), (2, None), (2, '  ')])
def test_missing_fields_never_turn_into_first_pair_or_none(number, subject):
    result = dict(date='2026-12-14', confidence=.9, tableReadable=True, replacements=[
        dict(lessonNumber=3, newSubject='Фізика'), dict(lessonNumber=number, newSubject=subject)])
    with pytest.raises(BotError):
        recognition._parse_result(result, 'ПІ-231', '2026-12-14', True, {})


def test_odd_last_hour_and_dash_variants():
    assert recognition.lesson_pairs('3–5') == [2, 3]
    assert recognition.lesson_pairs('5—8') == [3, 4]
    assert recognition.lesson_pairs('8-3') == []
    assert recognition.normalize_lesson_pair(None, '7–8') == 4


def test_multiple_replacements_in_same_slot_are_kept_once_each():
    base = [dict(number=1, subject='А', teacher='Перший'), dict(number=1, subject='Б', teacher='Другий')]
    rows = [dict(lesson_number=1, new_subject=subject) for subject in ['ТЕХ', 'Фізика']]
    for original in ([], base):
        assert [v['subject'] for v in schedule._apply_replacements(original, rows)] == ['ТЕХ', 'Фізика']
    assert len(schedule._apply_replacements(base, rows[:1])) == 1


@pytest.mark.asyncio
async def test_stale_preview_cannot_publish_another_edit(conn, monkeypatch):
    monkeypatch.setattr(config, 'OWNER_ID', 100)
    monkeypatch.setattr(handlers, '_PENDING_RECOGNITIONS', {})
    monkeypatch.setattr(updates, 'broadcast_message_to_users', AsyncMock())
    key = 'channel_draft:replacements_xpk:905'
    draft = dict(date='2099-12-14', status='pending', source='https://t.me/replacements_xpk/905',
                 replacements=[dict(lesson_number=1, new_subject='ТЕХ екзамен')])
    channel_import.set_state(conn, key, draft)
    cb = MagicMock(data='ch_edit:905', from_user=MagicMock(id=100), answer=AsyncMock())
    cb.message.answer = AsyncMock(side_effect=[MagicMock(message_id=10), MagicMock(message_id=11)])
    cb.message.edit_text = AsyncMock()
    state = MagicMock(clear=AsyncMock())
    await handlers.edit_channel_result(cb, state, conn)
    await handlers.edit_channel_result(cb, state, conn)
    cb.message.message_id = 10
    cb.data = 'ch_sv:905'
    await handlers.confirm_channel_import(cb, conn)
    assert channel_import.get_state(conn, key) == draft
    assert replacements.get_replacements(conn, date=draft['date']) == []
    cb.data = 'rec_rj:ch905'
    await handlers.reject_recognition(cb, state, conn)
    assert 'ch905' in handlers._PENDING_RECOGNITIONS


@pytest.mark.asyncio
@pytest.mark.parametrize('action', ['ch_yes', 'ch_no'])
async def test_old_channel_notification_cannot_decide_a_reprocessed_draft(conn, monkeypatch, action):
    monkeypatch.setattr(config, 'OWNER_ID', 100)
    key = 'channel_draft:replacements_xpk:905'
    draft = dict(date='2099-12-14', status='pending', preview_id=123, replacements=[], source='905')
    channel_import.set_state(conn, key, draft)
    cb = MagicMock(data=f'{action}:905', from_user=MagicMock(id=100), answer=AsyncMock())
    cb.message.message_id = 122
    await handlers.confirm_channel_import(cb, conn)
    assert channel_import.get_state(conn, key) == draft
    assert 'попередня версія' in cb.answer.call_args.args[0]


@pytest.mark.asyncio
async def test_unchanged_confirmed_draft_does_not_resend(conn, monkeypatch):
    monkeypatch.setattr(config, 'OWNER_ID', 100)
    monkeypatch.setattr(handlers, '_PENDING_RECOGNITIONS', {})
    monkeypatch.setattr(updates, 'broadcast_message_to_users', AsyncMock())
    key = 'channel_draft:replacements_xpk:905'
    draft = dict(date='2099-12-14', status='confirmed', source='https://t.me/replacements_xpk/905',
                 replacements=[dict(lesson_number=1, new_subject='ТЕХ екзамен')])
    channel_import.set_state(conn, key, draft)
    cb = MagicMock(data='ch_edit:905', from_user=MagicMock(id=100), answer=AsyncMock())
    cb.message.answer = AsyncMock(return_value=MagicMock(message_id=25))
    cb.message.edit_text = AsyncMock()
    await handlers.edit_channel_result(cb, MagicMock(clear=AsyncMock()), conn)
    cb.message.message_id = 25
    cb.data = 'ch_sv:905'
    await handlers.confirm_channel_import(cb, conn)
    assert 'Змін немає' in cb.answer.call_args.args[0]
    assert channel_import.get_state(conn, key) == draft
    cb.message.edit_text.assert_not_awaited()
    updates.broadcast_message_to_users.assert_not_awaited()


@pytest.mark.asyncio
@pytest.mark.parametrize('has_lessons, delivered', [(False, 0), (True, 0), (True, 1)])
async def test_evening_correction_only_if_timetable_was_delivered(conn, monkeypatch, has_lessons, delivered):
    clock = MagicMock()
    clock.now.return_value = datetime(2026, 12, 13, 17, 5, tzinfo=schedule.UK_TZ)
    monkeypatch.setattr(schedule_notifier, 'datetime', clock)
    monkeypatch.setattr(config, 'NOTIFICATION_TIME', '17:00')
    monkeypatch.setattr(schedule_notifier, 'notify_remaining_pairs', AsyncMock())
    monkeypatch.setattr(schedule, 'read_schedule', lambda _: {})
    monkeypatch.setattr(schedule, 'get_actual_schedule', lambda *args: ([{}] if has_lessons else [], []))
    monkeypatch.setattr(schedule, 'format_schedule_for_date', lambda *args: 'Розклад')
    monkeypatch.setattr(updates, 'get_active_user_ids', lambda _: [200])
    send = AsyncMock(return_value=(delivered, 1 - delivered))
    monkeypatch.setattr(updates, 'broadcast_message_to_users', send)
    monkeypatch.setattr(schedule_notifier, 'asyncio', MagicMock(sleep=AsyncMock(side_effect=[None, asyncio.CancelledError()])))
    with pytest.raises(asyncio.CancelledError):
        await schedule_notifier.start_schedule_notifier(MagicMock(), conn)
    assert send.await_count == int(has_lessons)
    assert schedule_notifier.has_sent_today(conn, 'evening_2026-12-13') == bool(delivered)


@pytest.mark.asyncio
async def test_older_post_does_not_replace_newer_confirmed_schedule(conn, monkeypatch):
    monkeypatch.setattr(config, 'OWNER_ID', 100)
    day = '2099-12-14'
    for post, status in [(904, 'pending'), (905, 'confirmed'), (906, 'confirmed')]:
        channel_import.set_state(conn, f'channel_draft:replacements_xpk:{post}',
                                 dict(date=day, replacements=[], status=status, source=str(post)))
    replacements.save_replacement(conn, dict(date=day, lesson_number=1, new_subject='ТЕХ екзамен'))
    cb = MagicMock(data='ch_yes:904', from_user=MagicMock(id=100), answer=AsyncMock())
    cb.message.edit_text = AsyncMock()
    await handlers.confirm_channel_import(cb, conn)
    assert 'новіший допис' in cb.answer.call_args.args[0]
    assert [r['post_id'] for r in channel_import.confirmed_results(conn, day)] == ['906']
    assert replacements.get_replacements(conn, date=day)[0]['new_subject'] == 'ТЕХ екзамен'


@pytest.mark.asyncio
async def test_expired_telegram_controls_do_not_interrupt_approved_delivery(conn, monkeypatch):
    from aiogram.exceptions import TelegramBadRequest
    monkeypatch.setattr(config, 'OWNER_ID', 100)
    monkeypatch.setattr(updates, 'get_active_user_ids', lambda _: [200])
    send = AsyncMock()
    monkeypatch.setattr(updates, 'broadcast_message_to_users', send)
    channel_import.set_state(conn, 'channel_draft:replacements_xpk:905',
                             dict(date='2099-12-14', replacements=[], status='pending', source='905'))
    cb = MagicMock(data='ch_yes:905', from_user=MagicMock(id=100))
    cb.answer = AsyncMock(side_effect=[TelegramBadRequest(method=MagicMock(), message='query is too old'), None])
    cb.message.edit_text = AsyncMock(side_effect=TelegramBadRequest(method=MagicMock(), message='message not found'))
    await handlers.confirm_channel_import(cb, conn)
    await handlers.confirm_channel_import(cb, conn)
    await asyncio.sleep(0)
    send.assert_awaited_once()
