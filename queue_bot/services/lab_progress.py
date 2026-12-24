"""Прогрес студента за лабораторними семестру — одне джерело для бота й Mini App.

Роботу зараховано, якщо її позначено зданою в черзі. Оцінки з колишнього журналу теж зараховують роботу."""
from collections import Counter, defaultdict
from datetime import datetime

from queue_bot.services import lab_catalog, schedule, users
from queue_bot.services.catalog_settings import settings
from queue_bot.services.errors import PermissionDenied
from queue_bot.services.lesson_scheduler import subject_name

STATUS_LABELS = {'done': 'Здано', 'missing': 'Не здано'}


def current_period():
    today = schedule.get_current_date()
    start = today.year if today.month >= 9 else today.year - 1
    return f'{start}-{start + 1}:{1 if today.month >= 9 or today.month == 1 else 2}'


def view(conn, telegram_id, subjects):
    user = users.get_user(conn, telegram_id)
    if not user:
        raise PermissionDenied('Спочатку зареєструйтесь у боті.')
    period = current_period()
    grades = _saved_grades(conn, user['id'], period)
    passed = _passed_in_queues(conn, user['id'], period)
    result = []
    for subject in sorted(subjects, key=lambda item: users.ukrainian_name_key(item['name'])):
        key, parts = subject_name(subject['name']), _graded_parts(subject['name'])
        works = []
        for lab in lab_catalog.labs_for_session({'subject_id': subject['id']}, conn=conn):
            number = lab['number']
            done = number in passed[subject['id']] or grades[key, number] >= parts.get(number, 1)
            status = 'done' if done else 'missing'
            works.append({'number': number, 'title': f"ЛР {number}" + (f". {lab['title']}" if lab.get('title') else ''),
                          'status': status, 'status_label': STATUS_LABELS[status]})
        if works:
            result.append({'key': key, 'name': subject['name'], 'works': works, **_count(works)})
    return {'period': period, 'subjects': result, **_count([work for subject in result for work in subject['works']])}


def _count(works):
    return {'done': sum(work['status'] == 'done' for work in works), 'total': len(works)}


def _graded_parts(name):
    """Скільки оцінок колись закривало роботу: у деяких предметах їх було кілька."""
    conf = next((item for label, item in settings.get('structure', {}).items()
                 if subject_name(label) == subject_name(name)), {})
    return {number: max(1, parts - bool(conf.get('optional'))) for number, parts in enumerate(conf.get('parts', []), 1)}


def _saved_grades(conn, user_id, period):
    rows = conn.execute("""SELECT subject_key, number, COUNT(*) AS grades FROM journal_cells WHERE user_id = ?
            AND period = ? AND kind = 'lab' AND deleted_at IS NULL GROUP BY subject_key, number""", (user_id, period)).fetchall()
    return Counter({(row['subject_key'], row['number']): row['grades'] for row in rows})


def _passed_in_queues(conn, user_id, period):
    passed = defaultdict(set)
    for row in conn.execute("""SELECT s.subject_id, e.passed_labs FROM queue_entries e
            JOIN queue_sessions s ON s.id = e.session_id
            WHERE e.user_id = ? AND e.created_at >= ?""", (user_id, _period_start(period))).fetchall():
        passed[row['subject_id']].update(lab_catalog.read_numbers(row['passed_labs']) or [])
    return passed


def _period_start(period):
    year = int(period[:4])
    return datetime(year, 9, 1, tzinfo=schedule.UK_TZ) if period.endswith('1') else datetime(year + 1, 2, 1, tzinfo=schedule.UK_TZ)
