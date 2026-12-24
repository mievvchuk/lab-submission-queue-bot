"""Ролі адміністраторів: посада в групі, яку призначає лише власник."""
import pytest

from queue_bot.services import admins, group
from queue_bot.services.errors import BotError, PermissionDenied
from tests.test_mini_app import headers
from tests.test_mini_app_admin_features import admin_client  # noqa: F401
from tests.test_navigation_bans import app, click, inline, last, send  # noqa: F401


def test_role_is_a_title_and_does_not_change_rights(conn, make_user):
    make_user(100, 'Власник Тестовий')
    make_user(101, 'Адмін Тестовий')
    make_user(1, 'Студент Тестовий')
    admins.add_admin(conn, 100, 101)
    assert (admins.get_title(conn, 101), admins.get_title(conn, 1)) == ('Адміністратор', None)
    admins.set_role(conn, 100, 101, 'headman')
    admins.set_role(conn, 100, 100, 'deputy')
    assert admins.get_title(conn, 101) == 'Староста'
    assert admins.get_title(conn, 100) == 'Заступник старости, головний адміністратор'
    assert admins.is_owner(conn, 100) and not admins.is_owner(conn, 101)
    roles = {member['name']: member['role'] for member in group.overview(conn, 1)['members']}
    assert roles == {'Власник Тестовий': 'Заступник старости', 'Адмін Тестовий': 'Староста', 'Студент Тестовий': None}
    admins.set_role(conn, 100, 101, None)
    assert admins.get_title(conn, 101) == 'Адміністратор'


def test_only_the_owner_assigns_known_roles_to_administrators(conn):
    admins.add_admin(conn, 100, 101)
    with pytest.raises(PermissionDenied):
        admins.set_role(conn, 101, 101, 'headman')
    with pytest.raises(BotError):
        admins.set_role(conn, 100, 101, 'teacher')
    with pytest.raises(BotError):
        admins.set_role(conn, 100, 1, 'headman')


@pytest.mark.asyncio
async def test_owner_assigns_a_role_in_the_bot(app, conn, make_user):  # noqa: F811
    make_user(2, 'Профорг Тестовий')
    admins.add_admin(conn, 100, 2)
    await send(app, '🎖 Ролі адміністраторів')
    await click(app, 'adminrole:2')
    await click(app, inline(app)['Профорг'])
    assert admins.get_title(conn, 2) == 'Профорг'
    assert '✅ Профорг' in inline(app)
    await click(app, 'adminrole:2:headman', uid=2)
    assert admins.get_title(conn, 2) == 'Профорг'
    await send(app, '👤 Мій профіль', uid=2)
    assert 'Роль: Профорг' in last(app).text


@pytest.mark.asyncio
async def test_owner_assigns_a_role_in_the_mini_app(admin_client, conn):  # noqa: F811
    path, body = '/api/miniapp/admin/manage/admins?mode=admin', {'action': 'role', 'telegram_id': 101, 'role': 'headman'}
    assert (await admin_client.post(path, json=body, headers=headers(101))).status == 403
    assert (await admin_client.post(path, json=body, headers=headers(100))).status == 200
    bootstrap = await (await admin_client.get('/api/miniapp/bootstrap', headers=headers(101))).json()
    assert bootstrap['me']['admin_title'] == 'Староста'
    assert (await admin_client.post(path, json={**body, 'role': ['x']}, headers=headers(100))).status == 400
    assert (await admin_client.post(path, json={**body, 'role': ''}, headers=headers(100))).status == 200
    assert admins.get_title(conn, 101) == 'Адміністратор'
