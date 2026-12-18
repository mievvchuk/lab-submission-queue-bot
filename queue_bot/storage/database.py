"""З'єднання з PostgreSQL (Supabase) — єдиною базою бота й мініапки.

Запити в сервісах пишуться з плейсхолдерами ``?``: обгортка перекладає їх у ``%s``
для psycopg. Знак ``%`` у тексті запиту (LIKE, остача) екранується автоматично.
"""
import time
from contextlib import contextmanager

import psycopg
from psycopg.rows import dict_row

from queue_bot.storage.schema import SCHEMA, UPGRADES

CONNECT_ATTEMPTS = 5
SCHEMA_ATTEMPTS = 3


class Row(dict):
    """Рядок результату: доступ і за назвою колонки, і за номером (``row[0]``)."""

    def __getitem__(self, item):
        if isinstance(item, int):
            return list(self.values())[item]
        return super().__getitem__(item)


class Cursor:
    def __init__(self, cursor):
        self._cursor = cursor

    @property
    def rowcount(self) -> int:
        """Скільки рядків змінив UPDATE/DELETE/INSERT."""
        return self._cursor.rowcount

    def fetchone(self):
        row = self._cursor.fetchone()
        return None if row is None else Row(row)

    def fetchall(self):
        return [Row(row) for row in self._cursor.fetchall()]

    def __iter__(self):
        for row in self._cursor:
            yield Row(row)


def _open(url: str, delay: float):
    """Відкриває з'єднання з кількома спробами: Supabase буває недоступний кілька секунд."""
    last_error = None
    for _ in range(CONNECT_ATTEMPTS):
        try:
            # prepare_threshold=None: пулер Supabase не тримає підготовлені запити між з'єднаннями.
            return psycopg.connect(url, autocommit=True, prepare_threshold=None)
        except psycopg.OperationalError as error:
            last_error = error
            time.sleep(delay)
    raise last_error


class Database:
    """З'єднання з автоперепідключенням і створенням схеми під час запуску."""

    # Перевірка перед кожним запитом подвоювала затримку до бази в іншому регіоні.
    # Тому перевіряємо лише з'єднання, яке простоювало.
    PING_IDLE_SECONDS = 30

    def __init__(self, raw, url: str, *, init_schema: bool = True):
        self.raw = raw
        self.raw.prepare_threshold = None
        self.url = url
        self._last_used = time.monotonic()
        if init_schema:
            self.init_schema()

    def init_schema(self):
        # Кожна інструкція виконується окремо (autocommit), щоб блокування таблиць були короткими.
        # Якщо інший інстанс саме створює ту саму схему (деплой), повторюємо після нього.
        for attempt in range(SCHEMA_ATTEMPTS):
            try:
                with self.raw.cursor() as cur:
                    cur.execute(SCHEMA)
                    for statement in UPGRADES:
                        cur.execute(statement)
                return
            except (psycopg.errors.UniqueViolation, psycopg.errors.DeadlockDetected):
                if attempt == SCHEMA_ATTEMPTS - 1:
                    raise
                time.sleep(0.5)

    def _ensure_connected(self):
        try:
            if self.raw.closed:
                self.raw = _open(self.url, 1.5)
            elif time.monotonic() - self._last_used >= self.PING_IDLE_SECONDS:
                self.raw.execute('SELECT 1')
        except psycopg.Error:
            self.close()
            self.raw = _open(self.url, 1.5)

    def execute(self, sql: str, params: tuple = ()):
        self._ensure_connected()
        cur = self.raw.cursor(row_factory=dict_row)
        try:
            cur.execute(sql.replace('%', '%%').replace('?', '%s'), params)
        except Exception as error:
            error.add_note('SQL template (without bound parameter values): ' + sql)
            raise
        self._last_used = time.monotonic()
        return Cursor(cur)

    def close(self):
        try:
            self.raw.close()
        except psycopg.Error:
            pass


def connect(url: str, *, init_schema: bool = True) -> Database:
    """Підключається до PostgreSQL за URL або рядком з'єднання (DATABASE_URL).

    Схему створює перше з'єднання процесу; додаткові можна відкривати з init_schema=False."""
    if not url:
        raise RuntimeError('DATABASE_URL is empty: set the PostgreSQL (Supabase) connection string')
    # channel_binding не підтримується пулером Supabase.
    url = url.replace('&channel_binding=require', '')
    return Database(_open(url, 2), url, init_schema=init_schema)


@contextmanager
def transaction(conn: Database):
    with conn.raw.transaction():
        yield
