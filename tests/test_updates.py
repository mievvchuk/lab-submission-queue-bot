import pytest
from unittest.mock import AsyncMock, MagicMock
from queue_bot.services.updates import (
    check_and_broadcast_updates,
)


@pytest.mark.asyncio
async def test_check_and_broadcast_updates(conn, make_user):
    make_user(1001, "Іван Іванов")
    bot = MagicMock()
    bot.send_message = AsyncMock()

    # First run sends updates
    await check_and_broadcast_updates(bot, conn)
    assert bot.send_message.call_count > 0

    # Second run does not resend
    bot.send_message.reset_mock()
    await check_and_broadcast_updates(bot, conn)
    assert bot.send_message.call_count == 0
