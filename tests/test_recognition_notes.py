import json
from datetime import date
from unittest.mock import AsyncMock, MagicMock

import pytest

from queue_bot import config
from queue_bot.services import recognition, replacements, schedule
from queue_bot.services.errors import BotError


@pytest.fixture
def vision(monkeypatch, tmp_path):
    source = {
        'thursday': [
            {'pair': 1, 'subject': 'Знаменник', 'teacher': 'Викладач Чт', 'room': '201', 'week_type': 'denominator'},
            {'pair': 1, 'subject': 'Чисельник', 'week_type': 'numerator'},
        ],
        'friday': [
            {'pair': 1, 'subject': 'Звичайна перша'},
            {'pair': 4, 'subject': 'Звичайна четверта', 'startTime': '14:00', 'endTime': '15:20'},
        ],
    }
    path = tmp_path / 'schedule.json'
    path.write_text(json.dumps(source), encoding='utf-8')
    monkeypatch.setattr(config, 'SCHEDULE_PATH', str(path))
    monkeypatch.setattr(config, 'RECOGNITION_API_KEY', 'nvapi-test')
    monkeypatch.setattr(config, 'RECOGNITION_PROVIDER', 'nvidia')
    response = MagicMock(status=200)
    context = MagicMock()
    context.__aenter__ = AsyncMock(return_value=response)
    client = MagicMock()
    client.post.return_value = context
    client_context = MagicMock()
    client_context.__aenter__ = AsyncMock(return_value=client)
    monkeypatch.setattr(recognition.aiohttp, 'ClientSession', lambda: client_context)
    data = {'date': '2026-10-30', 'confidence': 0.99, 'replacements': [], 'scheduleOverrides': [{
        'targetPair': 4, 'sourceDay': 'thursday', 'sourcePair': 1, 'weekType': 'denominator',
        'text': '4-ті пари проводяться за розкладом четверга / перша пара / знаменник',
    }]}

    async def recognize():
        response.json = AsyncMock(return_value={'choices': [{'message': {'content': json.dumps(data)}}]})
        return await recognition.recognize_replacements_from_images([b'offline'])
    return data, recognize, source, client


@pytest.mark.asyncio
async def test_as_scheduled_row_keeps_explicit_room_and_teacher(vision):
    data, recognize, _, _ = vision
    data['replacements'] = [{'group': 'ПІ-231', 'lessonNumber': 4, 'newSubject': 'По розкладу', 'teacher': 'Новий Викладач', 'room': '305'}]
    item, = (await recognize())['replacements']
    assert item['new_subject'] == 'Знаменник'
    assert (item['teacher'], item['room']) == ('Новий Викладач', '305')


@pytest.mark.asyncio
async def test_unresolvable_header_is_not_silently_ignored(vision):
    for field, value in [('sourceDay', 'unknown'), ('sourcePair', 5), ('weekType', None), ('targetPair', 0)]:
        data, recognize, _, _ = vision
        data['scheduleOverrides'][0][field] = value
        with pytest.raises(BotError):
            await recognize()


@pytest.mark.asyncio
async def test_unparsed_header_requires_manual_correction(vision):
    data, recognize, _, _ = vision
    data['unparsedNotes'] = ['Нерозбірлива загальна зміна розкладу']
    with pytest.raises(BotError, match='приміт'):
        await recognize()


@pytest.mark.asyncio
async def test_malformed_model_fields_receive_helpful_error(vision):
    for field, value in [('replacements', None), ('replacements', ['bad row']), ('confidence', None), ('confidence', 'NaN'), ('date', '2026-02-30')]:
        data, recognize, _, _ = vision
        data[field] = value
        with pytest.raises(BotError):
            await recognize()


@pytest.mark.asyncio
async def test_truncated_as_scheduled_old_subject_and_split_teacher_room(vision, monkeypatch):
    data, recognize, source, client = vision
    source['monday'] = [{'pair': 3, 'subject': 'Тестовий модуль Гама', 'teachers': [{'name': 'Зразковий Д.С.', 'room': '231а'}]}]
    monkeypatch.setattr(schedule, 'load_schedule_data', lambda: source)
    data.update(date='2026-10-30', scheduleOverrides=[], notes=['ЧЕТВЕРТІ ПАРИ ПРОВОДЯТЬСЯ ЗА РОЗКЛАДОМ 3-Ї пари ПОНЕДІЛКА (знаменник)'])
    data.pop('replacements')
    data['rows'] = [{'group': 'ПІ-231', 'lessons': '1-2', 'subject': 'По розклад', 'teacher': 'Новий', 'room': '241'}]
    first, fourth = (await recognize())['replacements']
    assert (first['new_subject'], first['old_subject'], first['teacher']) == ('Звичайна перша', 'Звичайна перша', 'Новий')
    assert (fourth['teacher'], fourth['room'], fourth['old_subject']) == ('Зразковий Д.С.', '231а', 'Звичайна четверта')
    prompt = client.post.call_args.kwargs['json']['messages'][0]['content'][0]['text']
    assert 'Задніпровський' not in prompt


@pytest.mark.asyncio
async def test_wrapped_announcement_is_applied(vision):
    data, recognize, _, _ = vision
    data.update(scheduleOverrides=[], notes=['ЧЕТВЕРТІ ПАРИ ПРОВОДЯТЬСЯ',
                'ЗА РОЗКЛАДОМ ПЕРШОЇ ПАРИ ЧЕТВЕРГА (знаменник)'])
    item, = (await recognize())['replacements']
    assert item['new_subject'] == 'Знаменник'


@pytest.mark.asyncio
async def test_unresolved_announcement_cannot_be_reported_as_no_changes(vision):
    data, recognize, _, _ = vision
    data.update(scheduleOverrides=[], notes=['Четверті пари за розкладом нерозбірливого дня'])
    with pytest.raises(BotError, match='оголошенням'):
        await recognize()


@pytest.mark.asyncio
async def test_admin_forwards_text_replacement_for_review_and_students_are_ignored(conn, make_user, monkeypatch):
    import asyncio
    from datetime import datetime, timezone
    from aiogram.fsm.storage.base import StorageKey
    from aiogram.types import CallbackQuery, Chat, Message, MessageOriginChannel, Update, User
    from queue_bot.handlers import schedule as handlers
    from queue_bot.handlers.start import NameForm
    from queue_bot.routing import create_dispatcher, ordered_routers
    from queue_bot.services import updates

    make_user(1, 'Петренко Іван')
    make_user(100, 'Адмін Власник')
    for router in ordered_routers():
        router._parent_router = None
    dispatcher = create_dispatcher(conn, [])
    bot = AsyncMock()
    bot.id = 5
    monkeypatch.setattr(handlers, '_PENDING_RECOGNITIONS', {})
    monkeypatch.setattr(replacements, 'get_today_key', lambda: '2026-11-25')
    data = {
        'tuesday': [
            {'pair': 1, 'subject': 'ТЕХ', 'teacher': 'Умовний', 'room': '231', 'week_type': 'denominator'},
            {'pair': 1, 'subject': 'Інший предмет', 'week_type': 'numerator'},
        ],
        'wednesday': [{'pair': 4, 'subject': 'Стара пара'}],
    }
    monkeypatch.setattr(schedule, 'read_schedule', lambda _: data)
    broadcast = AsyncMock()
    monkeypatch.setattr(updates, 'broadcast_message_to_users', broadcast)
    for day, pair, subject in [('2026-11-24', 1, 'Вчорашня'), ('2026-11-25', 2, 'Інша заміна'),
                               ('2026-11-25', 4, 'Попередня заміна')]:
        replacements.save_replacement(conn, {'date': day, 'lesson_number': pair, 'new_subject': subject},
                                      auto_archive_previous=False)
    source = MessageOriginChannel(date=datetime(2026, 11, 24, 18, tzinfo=timezone.utc),
                                  chat=Chat(id=-1005, type='channel', title='Заміни ХПК'), message_id=17)
    sent_at = datetime(2026, 11, 25, 8, tzinfo=timezone.utc)
    text = 'Завтра 4 пари проводяться за розкладом 1 пари вівторка'

    def notice(uid, body=text):
        return Message(message_id=18, date=sent_at, chat=Chat(id=uid, type='private'), text=body,
                       from_user=User(id=uid, is_bot=False, first_name='Тест'), forward_origin=source)

    await dispatcher.storage.set_state(StorageKey(bot_id=5, chat_id=1, user_id=1), NameForm.registration)
    await dispatcher.feed_update(bot, Update(update_id=1, message=notice(1)))
    bot.assert_not_awaited()
    assert not handlers._PENDING_RECOGNITIONS

    await dispatcher.feed_update(bot, Update(update_id=2, message=notice(100, f'Завтра для КІ-231 {text[7:]}')))
    bot.assert_not_awaited()
    await dispatcher.feed_update(bot, Update(update_id=3, message=notice(100)))
    preview = bot.call_args.args[0]
    assert '25.11.2026' in preview.text and '4 пара</b> · ТЕХ · Умовний · ауд. 231' in preview.text
    assert [r['new_subject'] for r in replacements.get_replacements(conn, date='2026-11-25')] == [
        'Інша заміна', 'Попередня заміна',
    ]
    broadcast.assert_not_awaited()

    selected = preview.reply_markup.inline_keyboard[0][0]
    callback = CallbackQuery(id='publish', from_user=User(id=100, is_bot=False, first_name='Адмін'),
                             chat_instance='private', message=notice(100), data=selected.callback_data)
    await dispatcher.feed_update(bot, Update(update_id=4, callback_query=callback))
    await asyncio.sleep(0)
    assert [r['new_subject'] for r in replacements.get_replacements(conn, date='2026-11-25')] == ['Інша заміна', 'ТЕХ']
    assert replacements.get_replacements(conn, date='2026-11-24')[0]['new_subject'] == 'Вчорашня'
    day, _ = schedule.get_actual_schedule(conn, data, date(2026, 11, 25))
    assert next(row for row in day if row['number'] == 4)['subject'] == 'ТЕХ'
    broadcast.assert_awaited_once()
