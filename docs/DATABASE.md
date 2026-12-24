# База даних

СУБД — PostgreSQL 16. Схему задають міграції в `backend/migrations`.

| Група | Таблиці |
| --- | --- |
| Користувачі | `users`, `admins`, `browser_sessions`, `admin_log` |
| Черги | `queue_sessions`, `queue_entries`, `swap_requests` |
| Здача на парі | `lesson_runs`, `lesson_attendance`, `lesson_messages` |
| Журнал оцінок | `journal_cells`, `journal_cell_events`, `journal_dates`, `journal_controls` |
| Розклад | `schedule_lessons`, `schedule_teachers`, `replacements`, `working_saturdays`, `subject_pair_plans` |
| Каталог | таблиці `catalog_*` |
| Сервер | `telegram_updates`, `bot_dialogs`, `notifications` |
| Інше | `polls`, `poll_instances`, `poll_votes`, `bug_reports`, `bot_state` |

`journal_records` і `journal_events` лишилися від давньої версії; сервер їх не використовує.

## Правила цілісності

- `ux_active_user_in_session`: студент має не більше одного активного запису в черзі.
- `ux_active_position`: місце в черзі займає один запис.
- `ux_one_lesson_turn`: одночасно викликано або здає не більше одного студента.
- `UNIQUE(user_id, period, subject_key, kind, number, part)`: одна оцінка на клітинку.
- Видалення студента й оцінки м'яке: заповнюється `deleted_at`.

## Стани черги

`queue_sessions.status`: `open` — запис і виклики; `paused` — нічого, місця збережено, час паузи в `paused_at`; `closed` — без запису, виклики тривають; `archived` — завершено. `capacity` обмежує кількість активних записів.

## Оцінки

`journal_cells.kind` визначає тип запису:

| `kind` | Зміст | Входить до середнього |
| --- | --- | --- |
| `lab` | Оцінка за роботу | Так |
| `attestation` | Фактично виставлена атестація 1 або 2 | Ні |
| `semester`, `exam` | Семестрова оцінка, екзамен | Ні |
| `credit` | Залік: 1 — зараховано, 0 — не зараховано | Ні |

Атестація за роботами округлюється до цілого, половина — вгору: 3,49 → 3; 3,50 → 4; 4,49 → 4; 4,50 → 5. Порожня клітинка не дорівнює нулю й у середньому не враховується.

## Міграції

| Файл | Зміст |
| --- | --- |
| `00001_baseline.sql` | Базова схема. У наявній базі нічого не змінює |
| `00002_go_runtime.sql` | Таблиці `telegram_updates` (оброблені оновлення), `bot_dialogs` (незавершені діалоги), `notifications` (черга повідомлень) та індекси |
| `00003_subject_archive.sql` | Колонка `catalog_subjects.is_archived` |

```sh
cd backend
go run ./cmd/migrate status   # лише читає
go run ./cmd/migrate verify   # лише читає: кількість рядків і порушення цілісності
go run ./cmd/migrate up
```

Сервер застосовує міграції сам, лише якщо `MIGRATE_ON_START=true`. Міграції тільки додають, тому попередня версія працює й на новій схемі. Тест `TestPreviousVersionSurvivesMigration` перевіряє, що рядки бази попередньої версії не змінюються, а схема збігається з новою.
