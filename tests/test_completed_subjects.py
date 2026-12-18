from datetime import datetime, date, timedelta

import pytest

from queue_bot import config
from queue_bot.services import schedule
from tests.test_mini_app import client, headers
@pytest.fixture
def finished_course(conn, monkeypatch):
    monkeypatch.setattr(config, 'SEMESTER_END_DATE', date(2026, 12, 31))
    schedule.replace_schedule_from_backup(conn, {'friday': [
        {'pair': 1, 'subject': 'МН', 'teacher': 'Зразковий Д.С.'},
        {'pair': 2, 'subject': 'МН', 'teacher': 'Зразковий Д.С.'},
        {'pair': 3, 'subject': 'ТБМ'}]})
    start = datetime(2026, 11, 27, 8, 30, tzinfo=schedule.UK_TZ)
    schedule.save_subject_pair_plan(conn, 'Тестовий модуль Гама', 1, now=start-timedelta(hours=1))
    return start, schedule.read_schedule(conn)


def test_upcoming_lesson_skips_completed_subject(conn, finished_course):
    start, data = finished_course
    upcoming = schedule.get_upcoming_lesson(conn, data, now=start.replace(hour=10, minute=5))
    assert upcoming['number'] == 3
    assert [l['subject'] for l in upcoming['lessons']] == ['ТБМ']
