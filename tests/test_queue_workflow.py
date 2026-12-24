"""Acceptance stories for the agreed queue workflow, including real Telegram routing."""

import pytest

from queue_bot.handlers.attendance import LateTime
from queue_bot.services import attendance as a, queues
from tests.test_attendance import lesson, own, answer
from tests.test_numbered_flow import app, context, key, last, send, click
@pytest.mark.asyncio
async def test_telegram_notification_switches_queue_and_old_button_only_refreshes(conn, app):
    sid = app[2]
    queues.join_queue(conn, 1, sid, lab_numbers=[1, 2], planned_minutes=15)
    a.start(conn, 100, sid)
    old = a.view(conn, sid, 1)['own']['token']
    other = queues.create_session(conn, 100, 2, 1)
    await app[0].storage.set_data(key(), {'session_id':other})
    await app[0].storage.set_state(key(), LateTime.minutes)
    await click(app, f'qa:{sid}', 'present', nonce=old)
    assert (await context(app))['session_id'] == sid
    assert await app[0].storage.get_state(key()) is None
    current = dict(a.view(conn, sid, 1)['own'])
    await click(app, f'qa:{sid}', 'absent', nonce=old)
    assert dict(a.view(conn, sid, 1)['own']) == current
    calls = [str(c) for c in app[1].call_args_list]
    assert any('актуальні дії' in c for c in calls)
    assert not any('Unexpected' in c or '<b>Помилка:</b>' in c for c in calls)


@pytest.mark.asyncio
@pytest.mark.parametrize('section,expected', [
    ('Черги', 'Мої'), ('Ще', '🏷 Змінити підгрупу'),
    ('📋 Черги', 'Мої'), ('👤 Профіль', '🏷 Змінити підгрупу'),
])
async def test_main_sections_exit_unfinished_input_and_return_to_main_menu(conn, app, section, expected):
    await app[0].storage.set_data(key(), {'session_id':app[2], 'ui_mode':'admin'})
    await app[0].storage.set_state(key(), LateTime.minutes)
    await send(app, section)
    data = await context(app)
    assert 'session_id' not in data
    inline = [c.args[0] for c in app[1].call_args_list
              if getattr(getattr(c.args[0], 'reply_markup', None), 'inline_keyboard', None)][-1]
    assert any(expected in b.text for r in inline.reply_markup.inline_keyboard for b in r)
    if section in {'Черги', '📋 Черги'}:
        assert data['queue_search'] is True
    await send(app, '🏠 Меню')
    assert await app[0].storage.get_state(key()) is None
    assert [b.text for r in last(app).reply_markup.keyboard for b in r] == ['📋 Електронна черга', '📓 Мої оцінки', '🧪 Мої лабораторні', '👥 Моя група', '📅 Розклад', '👤 Мій профіль', '❓ Допомога']
