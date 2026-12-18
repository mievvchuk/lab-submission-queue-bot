
import pytest

from tests import queue_fixtures
from queue_bot.services import admins, journal, queues, users
from queue_bot.services.errors import BotError, PermissionDenied
from tests.test_mini_app import client, headers
SUBJECTS = [{'id':1,'name':'Програмування','teachers':[]}]


def payload(**values):
    return {'period':'2026-2027:1','subject_key':'програмування','kind':'lab','number':1,
            'grade':5,'note':'Захистив на парі',**values}


def test_duplicate_and_stale_edits_are_safe(conn, make_user):
    make_user(1,'Петренко Іван')
    rid = journal.submit(conn,1,SUBJECTS,payload())
    with pytest.raises(BotError):
        journal.submit(conn,1,SUBJECTS,payload())
    journal.submit(conn,1,SUBJECTS,payload(record_id=rid,revision=0,grade=3))
    with pytest.raises(BotError):
        journal.submit(conn,1,SUBJECTS,payload(record_id=rid,revision=0,grade=2))
    journal.submit(conn,1,SUBJECTS,payload(record_id=rid,revision=1,grade=2,number=2,kind='attestation'))
    updated = journal.view(conn,1,SUBJECTS,period='2026-2027:1')['records'][0]
    assert updated['grade'] == 2 and updated['number'] == 2


def test_dates_are_explicit_owner_only_and_journal_covers_schedule_subjects(conn, make_user):
    make_user(1,'Петренко Іван')
    admins.add_admin(conn,100,200)
    values = payload(number=1,due_date='2026-11-20')
    for uid in (1,200):
        with pytest.raises(PermissionDenied):
            journal.set_date(conn,uid,SUBJECTS,values)
    journal.set_date(conn,100,SUBJECTS,values)
    assert journal.view(conn,1,SUBJECTS,period='2026-2027:1')['dates'][0]['due_date'] == '2026-11-20'
    journal.set_date(conn,100,SUBJECTS,{**values,'due_date':''})
    assert journal.view(conn,1,SUBJECTS,period='2026-2027:1')['dates'][0]['due_date'] is None
    with pytest.raises(BotError):
        journal.set_date(conn,100,SUBJECTS,{**values,'due_date':'2026-02-30'})
    names = {s['name'] for s in journal.catalog(SUBJECTS, {'monday': [{'subject':'Тестовий модуль Ета'}]})}
    assert 'Тестовий модуль Ета' in names  # comes from the timetable only


def test_removed_user_disappears_but_retains_queue_and_journal_history(conn, make_user):
    make_user(1,'Петренко Іван')
    uid = users.get_user(conn,1)['id']
    rid = journal.submit(conn,1,SUBJECTS,payload())
    sid = queues.create_session(conn,100,1,1)
    queues.join_queue(conn,1,sid,position=14)
    with pytest.raises(BotError):
        users.admin_delete_user(conn,100,uid)
    queues.leave_queue(conn,1,sid)
    history = [dict(r) for r in queue_fixtures.get_history(conn,sid)]
    users.admin_delete_user(conn,100,uid)
    assert users.get_user(conn,1) is None and users.get_user_by_id(conn,uid) is None
    assert users.list_users(conn) == []
    assert [dict(r) for r in queue_fixtures.get_history(conn,sid)] == history
    assert conn.execute('SELECT user_id FROM journal_cells WHERE id = ?', (rid,)).fetchone()[0] == uid
    with pytest.raises(BotError):
        queues.join_queue(conn,1,sid,position=14)
    restored = users.register_user(conn,1,'Петренко Іван')
    assert restored['id'] == uid
    assert journal.view(conn,1,SUBJECTS,period='2026-2027:1')['records'][0]['id'] == rid


def test_kpz_coursework_is_one_grade_counted_only_in_second_attestation_and_semester(conn, make_user):
    from queue_bot.services.lesson_scheduler import subject_name

    make_user(1, 'Петренко Іван')
    kpz, coursework = 'Тестовий модуль Епсилон', 'Курсова робота з ТЕХ'
    subjects = [{'id': 5, 'name': kpz}, {'id': 7, 'name': coursework}]
    first = payload(subject_key=subject_name(kpz), number=1, grade=5)
    second = payload(subject_key=subject_name(kpz), number=8, grade=3)
    course = payload(subject_key=subject_name(coursework), grade=2)
    for row in (first, second, course):
        journal.submit(conn, 1, subjects, row)
    view = journal.view(conn, 1, subjects, period=course['period'])
    averages = view['averages'][str(view['viewer_id'])]
    assert {key: value['average'] for key, value in averages[subject_name(kpz)].items()} == {
        '1': 5, '2': 2.5, 'all': 3.33,
    }
    assert averages[subject_name(coursework)] == {'all': {'average': 2, 'filled': 1, 'total': 1}}
    with pytest.raises(BotError, match='одна оцінка'):
        journal.submit(conn, 1, subjects, {**course, 'kind': 'attestation'})
    with pytest.raises(BotError, match='немає атестацій'):
        journal.set_date(conn, 100, subjects, {**course, 'due_date': '2026-12-01'})
    record = next(r for r in view['records'] if r['subject_key'] == course['subject_key'])
    journal.delete_grade(conn, 1, {'record_id': record['id'], 'revision': record['revision']})
    updated = journal.view(conn, 1, subjects, period=course['period'])['averages'][str(view['viewer_id'])]
    assert {key: value['average'] for key, value in updated[subject_name(kpz)].items()} == {
        '1': 5, '2': 3, 'all': 4,
    }
    assert updated[subject_name(coursework)]['all']['average'] is None
