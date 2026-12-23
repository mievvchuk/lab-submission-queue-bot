from types import SimpleNamespace
from unittest.mock import AsyncMock

import pytest

from queue_bot.handlers import start
from queue_bot.services import bugs, users


@pytest.mark.asyncio
async def test_bug_reply_escapes_text_for_telegram_html(conn, make_user):
    make_user(1, 'Петренко Іван')
    report = bugs.create_bug_report(conn, 1, 'Не працює')
    state = AsyncMock()
    state.get_data.return_value = {'reply_bug_id': report}
    message = SimpleNamespace(from_user=SimpleNamespace(id=100), text='Оцінка < 5 & ок', bot=AsyncMock(), answer=AsyncMock())
    await start.admin_send_bug_reply(message, state, conn)
    assert 'Оцінка &lt; 5 &amp; ок' in message.bot.send_message.await_args.args[1]


def test_user_search_treats_wildcards_literally(conn, make_user):
    make_user(1, 'Петренко Іван')
    assert users.search_users(conn, '%') == []
    assert users.search_users(conn, '_') == []
    assert [row['telegram_id'] for row in users.search_users(conn, 'петр')] == [1]
