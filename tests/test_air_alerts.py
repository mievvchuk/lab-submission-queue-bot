import logging
from unittest.mock import AsyncMock, MagicMock

import pytest

from queue_bot import config
from queue_bot.services import air_alerts as alerts, attendance, queues
from queue_bot.services.lesson_notifier import deliver


@pytest.mark.parametrize('threat', ['air_raid', 'chemical', 'nuclear', 'artillery_shelling', 'urban_fights'])
@pytest.mark.parametrize('level', ['yellow', 'red', None, 'future_level'])
def test_region_and_threat_filter(threat, level):
    base = dict(alert_type=threat, alert_level=level, location_type='raion',
                location_title='Хмельницький район')
    assert alerts.relevant_alert(base)
    assert not alerts.relevant_alert(dict(base, location_type='oblast', location_uid='3'))
    assert not alerts.relevant_alert(dict(base, location_title='Шепетівський район'))
    assert not alerts.relevant_alert(dict(base, location_title='Кам’янець-Подільський район'))
    assert not alerts.relevant_alert(dict(base, location_type='city', location_title='Хмельницький'))
    assert not alerts.relevant_alert(dict(base, finished_at='2026-11-17T06:00:00Z'))


def test_repeated_alert_and_stale_state(conn, monkeypatch):
    monkeypatch.setattr(config, 'ALERTS_API_TOKEN', 'test')
    assert alerts.blocked(conn, 1000)
    alerts.record(conn, True, 1000)
    alerts.record(conn, False, 1100)
    assert alerts.state(conn)['resume_at'] == 1400
    alerts.record(conn, True, 1300)
    alerts.record(conn, False, 1500)
    assert alerts.state(conn)['resume_at'] == 1800
    alerts.record(conn, False, 1790)
    assert alerts.blocked(conn, 1799)
    assert not alerts.blocked(conn, 1800)
    assert alerts.blocked(conn, 1900)


@pytest.mark.asyncio
async def test_pause_delivery_deadlines_and_expiry(conn, make_user, monkeypatch):
    make_user(1, 'Петренко Іван')
    sid = queues.create_session(conn, 100, 1, 1)
    queues.join_queue(conn, 1, sid, lab_numbers=[1], planned_minutes=15)
    attendance.start(conn, 100, sid, minutes=90, now=1000)
    run = attendance.active_run(conn, sid, now=1000)
    aid = attendance.members(conn, run['id'])[0]['id']
    conn.execute('UPDATE lesson_attendance SET deadline = 1600 WHERE id = ?', (aid,))
    monkeypatch.setattr(config, 'ALERTS_API_TOKEN', 'test')
    alerts.record(conn, True, 1100)
    alerts.freeze_timers(conn, now=1100)
    bot = AsyncMock()
    await deliver(bot, conn, [], now=1100)
    bot.send_message.assert_not_called()
    alerts.record(conn, False, 1500)
    alerts.freeze_timers(conn, now=1500)
    alerts.record(conn, False, 1800)
    alerts.freeze_timers(conn, now=1800)
    assert not alerts.blocked(conn, 1800)
    row = attendance.members(conn, run['id'])[0]
    assert row['deadline'] == 2300
    assert attendance.active_run(conn, sid, now=1800)['ends_at'] == 6400
    await deliver(bot, conn, [], now=1800)
    assert bot.send_message.call_count == 1
    # A class that ends during the pause must not deliver old check-ins.
    conn.execute('UPDATE lesson_messages SET sent = 0')
    await deliver(bot, conn, [], now=6500)
    assert bot.send_message.call_count == 1


@pytest.mark.asyncio
async def test_api_failure_pauses_and_retries_without_exposing_token(conn, monkeypatch, caplog):
    monkeypatch.setattr(config, 'ALERTS_API_TOKEN', 'secret-token')
    def fail(**kwargs):
        raise OSError('offline')
    monkeypatch.setattr(alerts.aiohttp, 'ClientSession', fail)
    await alerts.refresh(conn, now=1000)
    assert alerts.blocked(conn, 1000)
    assert alerts.state(conn)['checked_at'] == 1000
    await alerts.refresh(conn, now=1005)
    assert alerts.state(conn)['checked_at'] == 1000
    assert 'secret-token' not in caplog.text


def test_schedule_does_not_start_during_pause(conn, monkeypatch):
    from queue_bot.services.lesson_scheduler import sync_schedule
    monkeypatch.setattr(config, 'ALERTS_API_TOKEN', 'test')
    # No timetable load or run creation is allowed until the gate opens.
    sync_schedule(conn, [], now=1000, schedule_data={})
    assert conn.execute('SELECT COUNT(*) FROM lesson_runs').fetchone()[0] == 0


@pytest.mark.asyncio
@pytest.mark.parametrize('status,delay', [(401,300), (403,300), (429,90), (503,20)])
async def test_backoff_and_recovery(conn, monkeypatch, caplog, status, delay):
    monkeypatch.setattr(config, 'ALERTS_API_TOKEN', 'secret-token')
    caplog.set_level(logging.INFO, logger=alerts.__name__)
    client = MagicMock()
    monkeypatch.setattr(alerts.aiohttp, 'ClientSession', client)
    session = MagicMock()
    client.return_value.__aenter__.return_value = session
    response = MagicMock()
    session.get.return_value.__aenter__.return_value = response
    response.status = status
    response.headers = {'Retry-After': '90'} if status == 429 else {}
    response.raise_for_status.side_effect = RuntimeError('secret-token')
    await alerts.refresh(conn, now=1000)
    assert alerts.state(conn)['retry_at'] == 1000 + delay
    assert f'HTTP {status}' in caplog.text
    assert 'secret-token' not in caplog.text
    await alerts.refresh(conn, now=1000+delay-1)
    assert client.call_count == 1
    assert alerts.blocked(conn, 1000+delay-1)
    response.status = 200
    response.raise_for_status.side_effect = None
    response.json = AsyncMock(return_value={'alerts': []})
    await alerts.refresh(conn, now=1000+delay)
    saved = alerts.state(conn)
    assert saved['failures'] == 0 and saved['retry_at'] == 0
    assert saved['resume_at'] == 1000+delay+alerts.GRACE_SECONDS
    assert alerts.blocked(conn, 1000+delay)
    assert 'Alerts API recovered' in caplog.text
    if status == 429:
        assert saved['limited_until'] == 4600
        await alerts.refresh(conn, now=1000+delay+44)
        assert client.call_count == 2
        await alerts.refresh(conn, now=1000+delay+45)
        assert client.call_count == 3
        await alerts.refresh(conn, now=1500)
        assert not alerts.blocked(conn, 1560)
        assert alerts.blocked(conn, 1561)
        await alerts.refresh(conn, now=4600)
        assert alerts.state(conn)['limited_until'] == 0
        await alerts.refresh(conn, now=4620)
        assert client.call_count == 6


def test_retry_policy():
    assert alerts._retry_delay(503, 'invalid', 2, 1000) == 40
    assert alerts._retry_delay(None, None, 100, 1000) == 120
    assert alerts._retry_delay(429, None, 1, 1000) == 60
    assert alerts._retry_delay(429, 'Thu, 01 Jan 1970 00:20:00 GMT', 1, 1000) == 200
