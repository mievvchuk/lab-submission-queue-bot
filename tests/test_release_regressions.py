from queue_bot.services import queues


def test_consultation_renewal_preserves_type_with_parallel_lesson(conn):
    lesson = queues.create_session(conn, 100, 1, 1, queue_type='lesson')
    consultation = queues.create_session(conn, 100, 1, 1, queue_type='consultation')
    renewed = queues.finish_session(conn, 100, consultation, create_new=True)
    assert queues.get_session(conn, renewed)['queue_type'] == 'consultation'
    assert queues.get_session(conn, lesson)['status'] == 'open'


def test_startup_rejects_missing_database_before_health_server(monkeypatch):
    import asyncio
    from unittest.mock import AsyncMock
    from queue_bot import application as bot
    monkeypatch.setattr(bot.config, 'DATABASE_URL', '')
    server = AsyncMock()
    monkeypatch.setattr(bot, 'run_web_server', server)
    import pytest
    with pytest.raises(RuntimeError, match='DATABASE_URL'):
        asyncio.run(bot.main())
    server.assert_not_awaited()
