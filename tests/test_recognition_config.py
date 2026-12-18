from unittest.mock import AsyncMock, MagicMock
import pytest
from queue_bot import config
from queue_bot.services import recognition
from queue_bot.services.errors import BotError


@pytest.mark.asyncio
async def test_nvidia_retries_only_temporary_http_errors(monkeypatch):
    for statuses, delays in [
        ([503, 200], [2]),
        ([502, 503, 503], [2, 4]),
        ([401], []),
    ]:
        monkeypatch.setattr(config, 'RECOGNITION_API_KEY', 'nvapi-test')
        monkeypatch.setattr(config, 'RECOGNITION_PROVIDER', 'nvidia')
        monkeypatch.setattr(config, 'NVIDIA_API_URL', 'https://example.invalid/vision')
        sleep = AsyncMock()
        monkeypatch.setattr(recognition.asyncio, 'sleep', sleep)
        content = (
            '{"date":"2026-10-26","confidence":0.99,"replacements":'
            '[{"group":"ПІ-231","lessonNumber":1,"newSubject":"Тест"}]}'
        )
        contexts = []
        for status in statuses:
            response = MagicMock(status=status)
            response.json = AsyncMock(return_value={'choices': [{'message': {'content': content}}]})
            context = MagicMock()
            context.__aenter__ = AsyncMock(return_value=response)
            contexts.append(context)
        session = MagicMock()
        session.post.side_effect = contexts
        session_context = MagicMock()
        session_context.__aenter__ = AsyncMock(return_value=session)
        monkeypatch.setattr(recognition.aiohttp, 'ClientSession', lambda: session_context)

        if statuses[-1] == 200:
            result = await recognition.recognize_replacements_from_images([b'offline-test'])
            assert result['replacements'][0]['new_subject'] == 'Тест'
        else:
            hint = 'сервіс розпізнавання тимчасово недоступний' if delays else 'ключ NVIDIA недійсний'
            with pytest.raises(BotError, match=hint) as error:
                await recognition.recognize_replacements_from_images([b'offline-test'])
            assert type(error.value) is BotError  # The channel importer retries this post on a later poll.
            assert 'чіткіше фото' not in str(error.value)
        assert session.post.call_count == len(statuses)
        assert all(call == session.post.call_args_list[0] for call in session.post.call_args_list)
        assert [call.args[0] for call in sleep.await_args_list] == delays


@pytest.mark.asyncio
async def test_nvidia_disables_thinking_and_explains_empty_content(monkeypatch):
    from queue_bot.services.errors import BotError
    monkeypatch.setattr(config, 'RECOGNITION_API_KEY', 'nvapi-test')
    monkeypatch.setattr(config, 'RECOGNITION_PROVIDER', 'nvidia')
    response = MagicMock(status=200)
    response.json = AsyncMock(return_value={'choices': [{'finish_reason': 'length', 'message': {
        'content': None, 'reasoning_content': 'Let me look at the table...'}}]})
    response_context = MagicMock()
    response_context.__aenter__ = AsyncMock(return_value=response)
    session = MagicMock()
    session.post.return_value = response_context
    session_context = MagicMock()
    session_context.__aenter__ = AsyncMock(return_value=session)
    monkeypatch.setattr(recognition.aiohttp, 'ClientSession', lambda: session_context)
    with pytest.raises(BotError, match='NVIDIA не повернув таблицю: модель витратила весь ліміт'):
        await recognition.recognize_replacements_from_images([b'offline-test'])
    assert session.post.call_args.kwargs['json']['chat_template_kwargs'] == {'enable_thinking': False}


def test_token_and_timeout_defaults_depend_on_provider(monkeypatch):
    for key, provider, tokens, timeout in [
        ('nvapi-test', 'auto', 4096, 120),
        ('nvapi-test', 'nvidia', 4096, 120),
        ('', 'auto', 4096, 120),
    ]:
        import importlib
        for name in ('RECOGNITION_MAX_TOKENS', 'RECOGNITION_TIMEOUT_SECONDS', 'NVIDIA_API_KEY'):
            monkeypatch.setenv(name, '')
            monkeypatch.delenv(name)
        monkeypatch.setenv('RECOGNITION_API_KEY', key)
        monkeypatch.setenv('RECOGNITION_PROVIDER', provider)
        try:
            importlib.reload(config)
            assert (config.RECOGNITION_MAX_TOKENS, config.RECOGNITION_TIMEOUT_SECONDS) == (tokens, timeout)
        finally:
            monkeypatch.undo()
            importlib.reload(config)


@pytest.mark.parametrize('start, pair', [
    ('8:30', 1), ('08:30', 1), ('10:00', 2), ('11:50', 3), ('13:20', 4), ('14:50', 5),
])
def test_recognition_uses_timetable_start_times(start, pair):
    assert recognition.lesson_pairs(start) == [pair]
    assert recognition.normalize_lesson_pair(5, start) == pair


def test_recognition_rejects_time_outside_timetable():
    with pytest.raises(BotError, match='09:00'):
        recognition.lesson_pairs('09:00')
    with pytest.raises(BotError, match='09:00'):
        recognition.normalize_lesson_pair(1, '09:00')


@pytest.mark.asyncio
async def test_past_vision_date_is_reread_from_enlarged_header(monkeypatch):
    for header, expected in [
        ("Заміни в розкладі 24 листопада 2026 р.\nВівторок – знаменник", "2026-11-24"),
        ("Заміни в розкладі 24.11.2026 р.\nВівторок – знаменник", "2026-11-24"),
        ("Заміни в розкладі 24 листопада 2020 р.\nВівторок – знаменник", "2020-11-24"),
        (None, "2020-11-24"),
    ]:
        import base64
        from io import BytesIO

        from PIL import Image, ImageDraw

        monkeypatch.setattr(config, "RECOGNITION_API_KEY", "nvapi-test")
        monkeypatch.setattr(config, "RECOGNITION_PROVIDER", "nvidia")
        monkeypatch.setattr(recognition.replacements, "get_today_key", lambda: "2026-11-23")
        picture = Image.new("RGB", (605, 844), "white")
        draw = ImageDraw.Draw(picture)
        draw.rectangle((0, 200, 604, 843), fill="black")
        file = BytesIO()
        picture.save(file, "PNG")
        read = AsyncMock(side_effect=[
            {
                "date": "2020-11-24",
                "dateText": "Заміни в розкладі 24 листопада 2020 р.\nВівторок – знаменник",
                "confidence": .95,
                "rows": [["ПІ-231", "3-4", "", "ТБМ", "Умовний", "231"],
                         ["", "7-8", "", "Перездача заборгованостей", "", ""]],
            },
            {"dateText": header},
        ])
        monkeypatch.setattr(recognition, "_request_vision", read)

        result = await recognition.recognize_replacements_from_images([file.getvalue()])

        assert result["date"] == expected
        assert [(item["lesson_number"], item["date"]) for item in result["replacements"]] == [(2, expected), (4, expected)]
        first, second = [call.args[2] for call in read.await_args_list]
        assert len(first["messages"][0]["content"]) == len(second["messages"][0]["content"]) == 2
        details, image = second["messages"][0]["content"]
        assert "чотири цифри року" in details["text"]
        crop = Image.open(BytesIO(base64.b64decode(image["image_url"]["url"].split(",", 1)[1])))
        assert crop.width > picture.width
        assert crop.height / crop.width <= .22
        assert crop.convert("L").getextrema() == (255, 255)
