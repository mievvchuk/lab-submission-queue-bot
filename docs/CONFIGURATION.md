# Configuration and startup

Use Python 3.11. Install dependencies with `python -m pip install -r requirements.txt`. For local development, copy `.env.example` to `.env` and supply credentials for a separate test bot. Hosting environment variables override file values. Set `ENV_FILE` before startup to select another file.

## Required settings

| Variable | Purpose |
| --- | --- |
| `BOT_TOKEN` | Telegram bot token from BotFather. |
| `DATABASE_URL` | PostgreSQL connection string (Supabase). PostgreSQL is the only supported database. Keep the same database across releases to preserve user records, queues, and history. |
| `OWNER_ID` | Numeric Telegram user ID for the owner. |

Never commit secrets, share connection strings in issues, or point `TEST_DATABASE_URL` at production.

## Optional settings

- `INITIAL_ADMIN_IDS` seeds an empty administrator table from a comma-separated list. Existing administrators are preserved.
- `GROUP_CHAT_ID` supplies the initial group chat. A saved database setting takes priority. Set `STUDENT_GROUP` to the exact group label used in timetable notices.
- `TZ`, `NOTIFICATION_TIME`, and `SEMESTER_END_DATE` control local times, scheduled messages, and the semester boundary. Review the date each term.
- Manage the catalog through the administrator menu. The database stores the catalog, assignments, lab limits, proposals, aliases, subgroup rules and gradebook layouts in relational tables prefixed with `catalog_`. Startup verifies the migrated rows in a transaction before deleting legacy records from `bot_state`. Back up the database before migration. Older releases require the corresponding pre-migration database state. Keep all exports outside the repository.
- `ALERTS_API_TOKEN` enables the [attendance pause](QUEUE_ATTENDANCE.md). The district filter is specific to Khmelnytskyi Raion.
- See [Mini App](MINI_APP.md) for HTTPS, browser login, and callback settings.

## Substitution recognition

Choose one provider. Use `RECOGNITION_PROVIDER=gemini` with `GEMINI_API_KEY`, or `RECOGNITION_PROVIDER=nvidia` with `NVIDIA_API_KEY` and an image-capable `NVIDIA_MODEL`. The NVIDIA integration also accepts a compatible `RECOGNITION_API_KEY`. Set `RECOGNITION_PROVIDER=disabled` to disable recognition.

Review the group label, date, subject, instructor, and room before publishing a notice. An album can contain a heading on one page and matching rows on another. Use the exam's stated start time when reviewing an exam entry. Check the source manually when recognition is uncertain.

## Startup and deployment

```sh
python -m queue_bot.check_config
python bot.py
```

The configuration check runs without contacting Telegram or the database. On startup the bot creates missing tables and columns (`queue_bot/storage/schema.py`); this is idempotent and safe to repeat. The second command starts the application. An alternative entry point is `python -m queue_bot`. Run one polling instance per bot token.

Render builds the release branch and supplies `PORT`. Keep the HTTP listener on `0.0.0.0`. A successful `/health` response confirms the web process is reachable. Check Telegram polling and external APIs separately in the [diagnostic logs](ERROR_DIAGNOSTICS.md).

## Tests

Tests run against PostgreSQL, the same database as production. Point `TEST_DATABASE_URL` at a separate database whose user may create databases; each test gets a fresh copy of the schema.

```sh
TEST_DATABASE_URL=postgresql://queue_test:local_ci_only@localhost:5432/queue_test python -m pytest -q
```
