"""Фактичні результати існують окремо від середнього бала за роботи."""
import pytest

from queue_bot.services import admins, journal
from queue_bot.services.errors import BotError, PermissionDenied
from queue_bot.services.journal_image import _journal_rows
from queue_bot.services.journal_layout import attestation_grade
from tests.test_navigation_bans import app  # noqa: F401

PERIOD = '2026-2027:1'
SUBJECTS = [{'id': 1, 'name': 'Тестовий модуль Бета', 'teachers': []}]


def submit(conn, kind='lab', number=1, grade=5, uid=1, **extra):
    return journal.submit(conn, uid, SUBJECTS, {'period': PERIOD, 'subject_key': subject_key(conn),
                                                'kind': kind, 'number': number, 'grade': grade, **extra})


def subject_key(conn):
    return next(s['key'] for s in journal.catalog(SUBJECTS, conn=conn) if s['name'] == SUBJECTS[0]['name'])


def view(conn, uid=1):
    data = journal.view(conn, uid, SUBJECTS, period=PERIOD)
    return data, data['averages'][str(data['viewer_id'])][subject_key(conn)]


def test_actual_attestation_does_not_change_the_average(conn, make_user):
    make_user(1, 'Петренко Іван')
    submit(conn, number=1, grade=4)
    submit(conn, number=2, grade=3)
    before = view(conn)[1]
    submit(conn, 'attestation', 1, 5)
    submit(conn, 'semester', 1, 5)
    after = view(conn)[1]
    assert after['1'] == {**before['1'], 'actual': 5}
    assert after['1']['average'] == 3.5 and after['1']['attestation_grade'] == 4
    assert attestation_grade(after['1']) == 5
    assert after['all'] == before['all']


def test_actual_result_can_exist_without_any_works(conn, make_user):
    make_user(1, 'Петренко Іван')
    submit(conn, 'attestation', 2, 4)
    stats = view(conn)[1]['2']
    assert stats['average'] is None and stats['filled'] == 0 and stats['actual'] == 4


@pytest.mark.parametrize('kind,number,grade', [
    ('attestation', 3, 5), ('semester', 2, 5), ('semester', 1, 4.5), ('credit', 1, 5), ('final', 1, 5)])
def test_invalid_results_are_rejected(conn, make_user, kind, number, grade):
    make_user(1, 'Петренко Іван')
    with pytest.raises(BotError):
        submit(conn, kind, number, grade)


def test_owner_sets_control_type_and_it_limits_new_results(conn, make_user):
    make_user(1, 'Петренко Іван')
    admins.add_admin(conn, 100, 200)
    data = {'period': PERIOD, 'subject_key': subject_key(conn), 'control': 'credit'}
    for uid in (1, 200):
        with pytest.raises(PermissionDenied):
            journal.set_control(conn, uid, SUBJECTS, data)
    journal.set_control(conn, 100, SUBJECTS, data)
    assert view(conn)[0]['controls'] == {subject_key(conn): 'credit'}
    with pytest.raises(BotError, match='інший тип контролю'):
        submit(conn, 'exam', 1, 5)
    submit(conn, 'credit', 1, 1)
    journal.set_control(conn, 100, SUBJECTS, {**data, 'control': None})
    assert view(conn)[0]['controls'] == {}


def test_results_have_readable_names_in_images(conn, make_user):
    make_user(1, 'Петренко Іван')
    submit(conn, 'attestation', 1, 5)
    submit(conn, 'credit', 1, 1)
    data, _ = view(conn)
    subject = next(s for s in data['subjects'] if s['key'] == subject_key(conn))
    rows = {title: values for _, title, values in _journal_rows(subject, data['records'])}
    assert rows['Атестація 1 · фактично'] == (5.0,)
    assert rows['Залік'] == ('✓',)


def test_old_database_accepts_new_result_kinds_after_upgrade(conn, make_user, db_url):
    from queue_bot.storage.database import connect
    make_user(1, 'Петренко Іван')
    submit(conn, 'attestation', 1, 5)
    conn.execute('ALTER TABLE journal_cells DROP CONSTRAINT journal_cells_kind_check')
    conn.execute("ALTER TABLE journal_cells ADD CONSTRAINT journal_cells_kind_check CHECK (kind IN ('lab', 'attestation'))")
    connect(db_url).close()
    submit(conn, 'exam', 1, 4)
    assert conn.execute('SELECT COUNT(*) FROM journal_cells').fetchone()[0] == 2


@pytest.mark.asyncio
async def test_result_saved_in_bot_is_visible_to_the_mini_app(app, conn):
    from tests.test_navigation_bans import click, inline, last, send

    async def choose(label):
        await click(app, next(data for text, data in inline(app).items() if label in text), 1)

    await send(app, '📓 Мої оцінки', 1)
    for label in ('Змінити оцінки', 'Предмет', 'Підсумкові результати', 'Атестація 1 · фактично', '5'):
        await choose(label)
    assert 'збережено' in last(app).text
    await choose('Залік')
    await choose('Не зараховано')
    assert any('Залік · Не зараховано' in text for text in inline(app))
    period = journal.current_period()
    data = journal.view(conn, 1, [{'id': 1, 'name': 'Предмет', 'teachers': []}], period=period)
    assert {(r['kind'], r['number'], r['grade']) for r in data['records']} == {('attestation', 1, 5), ('credit', 1, 0)}
