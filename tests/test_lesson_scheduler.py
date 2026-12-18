from datetime import datetime, timedelta
from unittest.mock import AsyncMock

import pytest

from queue_bot.services import attendance, queues, schedule
from queue_bot.services.lesson_scheduler import sync_schedule
from queue_bot.services.lesson_notifier import deliver

SUBJECTS = [
    {'id': 1, 'name': 'Тестовий модуль Епсилон',
     'teachers': [{'id': 1, 'name': 'Тестовий С.В.'}, {'id': 2, 'name': 'Умовний Є.С.'}]},
    {'id': 2, 'name': 'Тестовий модуль Бета', 'teachers': [{'id': 1, 'name': 'Тестовий С.В.'}]},
]
DATA = {'tuesday': [{'pair': 1, 'subject': 'ТЕХ', 'teachers': [{'name': 'Тестовий С.В.', 'room': '243а'}]}]}


def at(value):
    return int(datetime.fromisoformat(value).replace(tzinfo=schedule.UK_TZ).timestamp())


@pytest.fixture
def queue(conn, make_user):
    make_user(1, 'Петренко Іван')
    sid = queues.create_session(conn, 100, 1, 1)
    queues.join_queue(conn, 1, sid)
    return sid


def check(conn, clock, data=DATA):
    sync_schedule(conn, SUBJECTS, now=at(clock), schedule_data=data)
    attendance.tick(conn, now=at(clock))


def test_only_matching_subject_teacher_and_lesson_queue_start(conn, queue):
    other_teacher = queues.create_session(conn, 100, 1, 2)
    other_subject = queues.create_session(conn, 100, 2, 1)
    consultation = queues.create_session(conn, 100, 1, 1, queue_type='consultation')
    for sid in (other_teacher, other_subject, consultation):
        queues.join_queue(conn, 1, sid)
    check(conn, '2026-11-03T08:35:00')
    assert conn.execute('SELECT COUNT(*) FROM lesson_runs').fetchone()[0] == 1
    assert attendance.active_run(conn, queue, now=at('2026-11-03T08:35:00'))
    assert all(queues.get_session(conn, sid)['status'] == 'open'
               for sid in (other_teacher, other_subject, consultation))


@pytest.mark.parametrize('number', list(schedule.PAIR_TIMES))
def test_each_pair_starts_presence_exactly_five_minutes_later(conn, queue, number):
    begin = datetime.fromisoformat('2026-11-03T' + schedule.PAIR_TIMES[number][0]).replace(tzinfo=schedule.UK_TZ)
    launch = int((begin + timedelta(minutes=5)).timestamp())
    data = {'tuesday':[{**DATA['tuesday'][0], 'pair':number}]}
    sync_schedule(conn, SUBJECTS, now=launch-1, schedule_data=data)
    assert queues.get_session(conn, queue)['status'] == 'open'
    assert attendance.active_run(conn, queue, now=launch-1) is None
    sync_schedule(conn, SUBJECTS, now=launch, schedule_data=data)
    assert queues.get_session(conn, queue)['status'] == 'open'
    assert attendance.active_run(conn, queue, now=launch)


def test_replacement_moves_launch_to_actual_subject_and_cancels_old_run(conn, queue):
    other = queues.create_session(conn, 100, 2, 1)
    queues.join_queue(conn, 1, other)
    check(conn, '2026-11-03T08:35:00')
    # Use the same source of replacements as the bot's timetable.
    conn.execute('''INSERT INTO replacements(date, group_name, lesson_number, new_subject, teacher)
                    VALUES (?, ?, ?, ?, ?)''',
                 ('2026-11-03', 'ПІ-231', 1, 'ТБМ', 'Тестовий С.В.'))
    check(conn, '2026-11-03T08:35:00')
    assert attendance.active_run(conn, queue, now=at('2026-11-03T08:35:00')) is None
    assert attendance.active_run(conn, other, now=at('2026-11-03T08:35:00'))


@pytest.mark.asyncio
@pytest.mark.parametrize('replacement_teacher', [None, '—', 'Умовний'])
async def test_replacement_delivers_presence_when_teacher_is_missing_or_only_surname(
    conn, make_user, replacement_teacher,
):
    from queue_bot.services import replacements

    subject = SUBJECTS[0]
    make_user(1, 'Петренко Іван')
    sid = queues.create_session(conn, 100, 1, 2)
    other = queues.create_session(conn, 100, 1, 1)
    queues.join_queue(conn, 1, sid)
    schedule.replace_schedule_from_backup(conn, {
        'tuesday': [{'pair': 1, 'subject': 'ТБМ', 'teacher': 'Тестовий С.В.'}],
    })
    replacements.save_replacement(conn, {
        'date': '2026-11-03', 'lesson_number': 1,
        'new_subject': 'Тестовий модуль Епсилон (ТЕХ)',
        'teacher': replacement_teacher,
    })

    now = at('2026-11-03T08:35:00')
    sync_schedule(conn, [subject], now=now)
    assert attendance.active_run(conn, sid, now=now)
    assert attendance.active_run(conn, other, now=now) is None
    bot = AsyncMock()
    await deliver(bot, conn, [subject], now=now)
    bot.send_message.assert_awaited_once()
    user_id, text = bot.send_message.await_args.args
    assert user_id == 1 and 'Ви вже на місці?' in text


def test_room_only_replacement_uses_planned_teacher(conn, queue):
    from queue_bot.services import replacements

    other = queues.create_session(conn, 100, 1, 2)
    queues.join_queue(conn, 1, other)
    replacements.save_replacement(conn, {
        'date': '2026-11-03', 'lesson_number': 1,
        'new_subject': 'Тестовий модуль Епсилон', 'room': '230',
    })
    now = at('2026-11-03T08:35:00')
    sync_schedule(conn, SUBJECTS, now=now, schedule_data=DATA)
    assert attendance.active_run(conn, queue, now=now)
    assert attendance.active_run(conn, other, now=now) is None


def test_manual_start_is_adopted_without_duplicate_presence(conn, queue):
    rid = attendance.start(conn, 100, queue, minutes=90, now=at('2026-11-03T08:29:00'))
    check(conn, '2026-11-03T08:35:00')
    run = attendance.active_run(conn, queue, now=at('2026-11-03T08:35:00'))
    assert run['id'] == rid and run['ends_at'] == at('2026-11-03T09:50:00')
    assert conn.execute('SELECT COUNT(*) FROM lesson_messages').fetchone()[0] == 1


def test_stopping_presence_does_not_disable_permanent_signup(conn, queue, monkeypatch):
    monkeypatch.setattr(attendance, 'now_seconds', lambda: at('2026-11-03T08:32:00'))
    attendance.stop(conn, 100, queue)
    check(conn, '2026-11-03T08:35:00')
    assert queues.get_session(conn, queue)['status'] == 'open'
    assert conn.execute('SELECT COUNT(*) FROM lesson_runs').fetchone()[0] == 0


@pytest.mark.asyncio
async def test_end_keeps_signup_and_preserves_partial_results_and_pending_approach(conn, queue, monkeypatch):
    from queue_bot.services.errors import BotError
    queues.leave_queue(conn, 1, queue)
    queues.join_queue(conn, 1, queue, lab_numbers=[1, 2], planned_minutes=20)
    check(conn, '2026-11-03T08:35:00')
    now = at('2026-11-03T08:36:00')
    monkeypatch.setattr(attendance, 'now_seconds', lambda: now)
    row = attendance.view(conn, queue, 1)['own']
    attendance.respond(conn, 1, row['token'], 'present')
    row = attendance.view(conn, queue, 1)['own']
    attendance.respond(conn, 1, row['token'], 'ready', minutes=120)
    entry = queues._own_active_entry(conn, 1, queue)
    queues.record_own_passed_lab_numbers(conn, 1, queue, [1], entry_id=entry['id'], expected_revision=entry['entry_revision'])
    before = dict(queues.get_entry(conn, entry['id']))
    token = attendance.view(conn, queue, 1)['own']['token']
    check(conn, '2026-11-03T09:49:59')
    assert queues.get_session(conn, queue)['status'] == 'open'
    check(conn, '2026-11-03T09:50:00')
    assert queues.get_session(conn, queue)['status'] == 'open'
    assert dict(queues.get_entry(conn, entry['id'])) == before
    assert before['selected_labs'] == '[2]' and before['passed_labs'] == '[1]'
    with pytest.raises(BotError):
        attendance.respond(conn, 1, token, 'extend', minutes=10, now=at('2026-11-03T09:50:00'))
    bot = AsyncMock()
    await deliver(bot, conn, SUBJECTS, now=at('2026-11-03T09:50:00'))
    bot.send_message.assert_not_awaited()
    check(conn, '2026-11-10T08:35:00')
    assert queues.get_session(conn, queue)['status'] == 'open'
    assert dict(queues.get_entry(conn, entry['id'])) == before
    run = attendance.active_run(conn, queue, now=at('2026-11-10T08:35:00'))
    assert attendance.members(conn, run['id'])[0]['state'] == 'pending'


@pytest.mark.asyncio
async def test_invalid_timetable_does_not_block_existing_timeouts_and_delivery(monkeypatch):
    import asyncio
    from unittest.mock import Mock
    from queue_bot.services import lesson_notifier, lesson_scheduler
    monkeypatch.setattr(lesson_scheduler, 'sync_schedule', Mock(side_effect=ValueError('invalid timetable')))
    tick = Mock()
    delivery = AsyncMock()
    monkeypatch.setattr(attendance, 'tick', tick)
    monkeypatch.setattr(lesson_notifier, 'deliver', delivery)
    async def stop_loop(_):
        raise asyncio.CancelledError
    monkeypatch.setattr(lesson_notifier.asyncio, 'sleep', stop_loop)
    with pytest.raises(asyncio.CancelledError):
        await lesson_notifier.watch_lessons(None, None, [])
    tick.assert_called_once()
    delivery.assert_awaited_once()
