
import pytest

from queue_bot.services import journal
from queue_bot.services.errors import BotError, PermissionDenied


SUBJECTS = [{'id':1,'name':'Тестовий модуль Епсилон','teachers':[]}]
KEY = 'тестовиймодульепсилон'


def values(**extra):
    return {'period':'2026-2027:1','subject_key':KEY,'kind':'lab','number':1,'part':1,'grade':5,**extra}


def test_each_grade_is_independent_and_only_the_owners_grade_is_editable(conn,make_user):
    make_user(1,'Петренко Іван');make_user(2,'Коваль Андрій')
    first = journal.submit(conn,1,SUBJECTS,values(part=1,note='Особиста примітка'))
    second = journal.submit(conn,1,SUBJECTS,values(part=2,grade=2))
    fifth = journal.submit(conn,1,SUBJECTS,values(part=5,grade=4))
    assert len({first,second,fifth}) == 3
    public = journal.view(conn,2,SUBJECTS,period='2026-2027:1')
    assert public['records'] == []
    assert [student['name'] for student in public['students']] == ['Коваль Андрій']
    assert set(public['averages']) == {str(public['viewer_id'])}
    with pytest.raises(PermissionDenied):
        journal.submit(conn,2,SUBJECTS,values(part=2,record_id=second,revision=0))
    journal.submit(conn,1,SUBJECTS,values(part=2,record_id=second,revision=0,grade=3))
    own = journal.view(conn,1,SUBJECTS,period='2026-2027:1')
    assert next(r for r in own['records'] if r['id']==second)['grade'] == 3
    assert next(r for r in own['records'] if r['id']==first)['note'] == 'Особиста примітка'
    assert next(r for r in own['records'] if r['id']==fifth)['grade'] == 4


@pytest.mark.parametrize('extra',[{'part':6},{'part':0},{'part':True},{'number':2,'part':2},{'number':12}])
def test_invalid_cell_is_rejected_without_creating_a_grade(conn,make_user,extra):
    make_user(1,'Петренко Іван')
    with pytest.raises(BotError):
        journal.submit(conn,1,SUBJECTS,values(**extra))
    assert conn.execute('SELECT COUNT(*) FROM journal_cells').fetchone()[0] == 0
