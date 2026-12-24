"""Прогрес студента за роботами семестру — одне джерело для бота й Mini App.

Стан роботи визначаємо за журналом, а якщо оцінки ще немає — за позначкою здачі в черзі."""
from collections import defaultdict
from datetime import datetime

from queue_bot.services import journal, lab_catalog, schedule, users
from queue_bot.services.errors import PermissionDenied
from queue_bot.services.journal_layout import DEFAULT
from queue_bot.services.lesson_scheduler import subject_name

STATUS_LABELS = {'graded': 'Оцінено', 'partial': 'Частково оцінено', 'passed': 'Здано, оцінки немає',
                 'missing': 'Не здано'}


def view(conn, telegram_id, subjects, *, schedule_data=None):
    user = users.get_user(conn, telegram_id)
    if not user:
        raise PermissionDenied('Спочатку зареєструйтесь у боті.')
    period = journal.current_period()
    grades = _grades(conn, user['id'], period)
    passed = _passed_in_queues(conn, user['id'], period, subjects)
    result = []
    for subject in journal.catalog(subjects, schedule_data, conn=conn):
        if subject.get('coursework_for'):
            continue
        works = [_work(work, grades[subject['key'], work['number']], work['number'] in passed[subject['key']])
                 for work in _works(conn, subject, subjects)]
        if works:
            result.append({'key': subject['key'], 'name': subject['name'], 'works': works, **_count(works)})
    everything = [work for subject in result for work in subject['works']]
    return {'period': period, 'subjects': result, **_count(everything)}


def _count(works):
    return {'done': sum(work['status'] in ('graded', 'passed') for work in works), 'total': len(works)}


def _works(conn, subject, subjects):
    """Роботи з журналу; якщо його структури немає — перелік лабораторних із черги."""
    if [work['title'] for work in subject['labs']] != [DEFAULT['title']]:
        return subject['labs']
    own = next((row for row in subjects if subject_name(row['name']) == subject['key']), None)
    labs = lab_catalog.labs_for_session({'subject_id': own['id']}, conn=conn) if own else ()
    return [{'number': lab['number'], 'title': f"ЛР {lab['number']}", 'parts': 1, 'optional_last': False} for lab in labs]


def _work(work, grades, passed):
    required = max(1, work['parts'] - work['optional_last'])
    status = 'graded' if len(grades) >= required else 'passed' if passed else 'partial' if grades else 'missing'
    return {'number': work['number'], 'title': work['title'], 'grades': grades,
            'status': status, 'status_label': STATUS_LABELS[status]}


def _grades(conn, user_id, period):
    found = defaultdict(list)
    for row in conn.execute("""SELECT subject_key, number, grade FROM journal_cells WHERE user_id = ? AND period = ?
            AND kind = 'lab' AND deleted_at IS NULL ORDER BY number, part""", (user_id, period)).fetchall():
        found[row['subject_key'], row['number']].append(row['grade'])
    return found


def _passed_in_queues(conn, user_id, period, subjects):
    names = {row['id']: subject_name(row['name']) for row in subjects}
    passed = defaultdict(set)
    for row in conn.execute("""SELECT s.subject_id, e.passed_labs FROM queue_entries e
            JOIN queue_sessions s ON s.id = e.session_id
            WHERE e.user_id = ? AND e.created_at >= ?""", (user_id, _period_start(period))).fetchall():
        passed[names.get(row['subject_id'])].update(lab_catalog.read_numbers(row['passed_labs']) or [])
    return passed


def _period_start(period):
    year = int(period[:4])
    return datetime(year, 9, 1, tzinfo=schedule.UK_TZ) if period.endswith('1') else datetime(year + 1, 2, 1, tzinfo=schedule.UK_TZ)
