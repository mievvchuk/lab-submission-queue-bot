"""Прогрес за лабораторними та склад групи."""
import pytest

from queue_bot.services import group, journal, lab_progress, queues
from queue_bot.services.errors import PermissionDenied
from tests.test_mini_app import client, headers  # noqa: F401


@pytest.fixture
def subjects():
    from tests.sample_catalog import SUBJECTS
    return SUBJECTS


def row(data, name):
    return next(item for item in data['subjects'] if item['name'] == name)


def test_progress_combines_journal_and_queue_marks(conn, make_user, subjects):
    make_user(1, 'Петренко Іван')
    make_user(2, 'Коваль Андрій')
    before = lab_progress.view(conn, 1, subjects)
    assert before['done'] == 0 and before['total'] == sum(item['total'] for item in before['subjects'])
    target = next(item for item in before['subjects'] if len(item['works']) >= 3)
    subject = next(item for item in subjects if item['name'] == target['name'])
    works = [work for work in target['works'] if work['number'] < 50]
    layout = next(item for item in journal.catalog(subjects, conn=conn) if item['key'] == target['key'])
    parts = {work['number']: work['parts'] for work in layout['labs']}
    if works[0]['number'] in parts and layout['labs'][0]['title'] != 'Оцінка':
        for part in range(1, parts[works[0]['number']] + 1):
            journal.submit(conn, 1, subjects, {'subject_key': target['key'], 'kind': 'lab',
                                               'number': works[0]['number'], 'part': part, 'grade': 5})
    sid = queues.create_session(conn, 100, subject['id'], subject['teachers'][0]['id'])
    queues.join_queue(conn, 1, sid, lab_numbers=[works[1]['number']])
    entry = queues.get_entries(conn, sid)[0]
    queues.record_own_passed_lab_numbers(conn, 1, sid, [works[1]['number']], entry_id=entry['id'],
                                         expected_revision=entry['entry_revision'])
    states = {work['number']: work['status'] for work in row(lab_progress.view(conn, 1, subjects), target['name'])['works']}
    assert states[works[1]['number']] == 'passed' and states[works[2]['number']] == 'missing'
    assert lab_progress.view(conn, 2, subjects)['done'] == 0


def test_group_overview_has_names_and_subgroups_only(conn, make_user):
    make_user(1, 'Петренко Іван')
    make_user(2, 'Коваль Андрій')
    data = group.overview(conn, 1)
    assert [set(member) for member in data['members']] == [{'name', 'subgroup', 'is_me'}] * len(data['members'])
    assert [member['name'] for member in data['members'] if member['is_me']] == ['Петренко Іван']
    with pytest.raises(PermissionDenied):
        group.overview(conn, 999)


@pytest.mark.asyncio
async def test_bootstrap_returns_progress_group_and_version(client):  # noqa: F811
    data = await (await client.get('/api/miniapp/bootstrap', headers=headers(1))).json()
    assert {'done', 'total', 'subjects'} <= set(data['labs']) and data['version'] and data['group']
    members = await (await client.get('/api/miniapp/group', headers=headers(1))).json()
    assert 'telegram_id' not in str(members)
    assert (await client.get('/api/miniapp/group')).status == 401
