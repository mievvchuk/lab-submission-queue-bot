"""Silent, persistent attendance gate for Khmelnytskyi Raion."""
import json
import logging
import time
from email.utils import parsedate_to_datetime

import aiohttp

from queue_bot import config
from queue_bot.storage.database import transaction

log = logging.getLogger(__name__)
STATE_KEY = 'attendance_air_alert'
GRACE_SECONDS = 300
POLL_SECONDS = 20
LIMITED_POLL_SECONDS = 45
COOLDOWN_SECONDS = 3600


def state(conn):
    row = conn.execute('SELECT value FROM bot_state WHERE key = ?', (STATE_KEY,)).fetchone()
    return json.loads(row['value']) if row else {}


def blocked(conn, now=None):
    if not config.ALERTS_API_TOKEN:
        return False
    now = int(time.time()) if now is None else now
    saved = state(conn)
    return (saved.get('active', True) or now < saved.get('resume_at', 0)
            or now - saved.get('checked_at', 0) > 60)


def relevant_alert(alert):
    """Match every active threat level/type reported for this district only."""
    return (not alert.get('finished_at')
            and alert.get('location_type') == 'raion'
            and alert.get('location_title') == 'Хмельницький район')


def record(conn, active, now, *, failures=0, retry_at=0, rate_limited=False):
    old = state(conn)
    resume_at = old.get('resume_at', 0)
    # Unknown state is treated as a pause too. A fresh successful clear reading
    # after startup/failure starts a full grace period rather than assuming safety.
    if active:
        resume_at = 0
    elif old.get('active', True):
        resume_at = now + GRACE_SECONDS
    value = dict(old, active=active, resume_at=resume_at, checked_at=now,
                 failures=failures, retry_at=retry_at,
                 frozen_at=old.get('frozen_at', now))
    if rate_limited:
        value['limited_until'] = now + COOLDOWN_SECONDS
    elif old.get('limited_until', 0) <= now:
        value['limited_until'] = 0
    conn.execute('''INSERT INTO bot_state(key, value) VALUES (?, ?)
        ON CONFLICT(key) DO UPDATE SET value = excluded.value''', (STATE_KEY, json.dumps(value)))


def _retry_delay(status, header, failures, now):
    delay = min(120, POLL_SECONDS * 2 ** min(failures - 1, 3))
    if status in (401, 403):
        delay = 300
    elif status == 429:
        delay = max(60, delay)
    if header:
        try:
            seconds = int(header) if header.isdecimal() else int(parsedate_to_datetime(header).timestamp()) - now
            delay = max(delay, seconds)
        except (ValueError, TypeError, OverflowError, OSError):
            pass
    return delay


async def refresh(conn, *, now=None):
    if not config.ALERTS_API_TOKEN:
        return
    simulated = now is not None
    now = int(time.time()) if now is None else now
    saved = state(conn)
    # A single successful retry does not mean the per-IP limit has cleared.
    interval = LIMITED_POLL_SECONDS if now < saved.get('limited_until', 0) else POLL_SECONDS
    if now < saved.get('retry_at', 0) or now - saved.get('checked_at', 0) < interval:
        return
    status = None
    retry_after = None
    try:
        async with aiohttp.ClientSession(timeout=aiohttp.ClientTimeout(total=10)) as client:
            async with client.get('https://api.alerts.in.ua/v1/alerts/active.json',
                    headers={'Authorization': f'Bearer {config.ALERTS_API_TOKEN}'}) as response:
                status = response.status
                retry_after = response.headers.get('Retry-After')
                response.raise_for_status()
                data = await response.json()
        if (not isinstance(data, dict) or not isinstance(data.get('alerts'), list)
                or not all(isinstance(item, dict) and item.get('location_type')
                           and item.get('location_title') for item in data['alerts'])):
            raise ValueError('Invalid alerts response')
        active = any(relevant_alert(alert) for alert in data['alerts'])
    except Exception as error:
        # Exception messages, URLs, headers and response bodies may contain credentials.
        failed_at = now if simulated else int(time.time())
        failures = saved.get('failures', 0) + 1
        delay = max(interval, _retry_delay(status, retry_after, failures, failed_at))
        record(conn, True, failed_at, failures=failures, retry_at=failed_at + delay, rate_limited=status == 429)
        log.warning('Alerts API unavailable (HTTP %s, %s, attempt %d), retry in %ds, attendance paused',
                    status or '-', type(error).__name__, failures, delay)
        return
    record(conn, active, now)
    if saved.get('failures'):
        log.info('Alerts API recovered after %d failed checks, poll interval %ds', saved['failures'], interval)
    elif 'limited_until' not in saved:
        log.info('Alerts API check succeeded (HTTP %s)', status)


def freeze_timers(conn, *, now=None):
    """Keep response time while paused, including across process restarts.

    Lesson end times stay fixed: an ended class must never send a delayed check-in.
    """
    if not config.ALERTS_API_TOKEN:
        return
    now = int(time.time()) if now is None else now
    with transaction(conn):
        saved = state(conn)
        previous = saved.get('frozen_at', now)
        was_paused = saved.get('paused', False)
        paused = blocked(conn, now)
        if was_paused:
            for run in conn.execute('''SELECT r.* FROM lesson_runs r JOIN queue_sessions s ON s.id = r.session_id
                    WHERE r.active = 1 AND r.ends_at > ? AND s.status <> 'paused' ''', (now,)).fetchall():
                delta = max(0, now - max(previous, run['started_at']))
                conn.execute('''UPDATE lesson_attendance SET
                    deadline = CASE WHEN deadline IS NULL THEN NULL ELSE deadline + ? END,
                    turn_due = CASE WHEN turn_due > 0 THEN turn_due + ? ELSE turn_due END
                    WHERE run_id = ?''', (delta, delta, run['id']))
                conn.execute('UPDATE lesson_runs SET started_at = started_at + ? WHERE id = ?', (delta, run['id']))
        saved.update(frozen_at=now, paused=paused)
        conn.execute('''INSERT INTO bot_state(key, value) VALUES (?, ?)
            ON CONFLICT(key) DO UPDATE SET value = excluded.value''', (STATE_KEY, json.dumps(saved)))
