# База даних

Єдина СУБД — PostgreSQL 16. Джерело правди — `queue_bot/storage/schema.py`: `SCHEMA` створює таблиці, `UPGRADES` доводить старі бази до поточного вигляду. Обидва списки виконуються під час кожного запуску й безпечні для повторення.

| Група | Таблиці |
| --- | --- |
| Користувачі | `users`, `admins`, `browser_sessions`, `admin_log` |
| Черги | `queue_sessions`, `queue_entries`, `swap_requests` |
| Здача на парі | `lesson_runs`, `lesson_attendance`, `lesson_messages` |
| Архів журналу | `journal_cells`, `journal_cell_events`, `journal_dates`, `journal_controls` |
| Розклад | `schedule_lessons`, `schedule_teachers`, `replacements`, `working_saturdays`, `subject_pair_plans` |
| Каталог | таблиці `catalog_*` |
| Інше | `polls`, `poll_instances`, `poll_votes`, `bug_reports`, `bot_state` |

Журнал оцінок вилучено, нових записів немає. Таблиці збережено: оцінки за лабораторні зараховують роботу в прогресі студента. `journal_records` і `journal_events` залишилися від ще старішої версії. Записи з них переносяться в `journal_cells` під час запуску.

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

## Міграції Go

Файли — у `backend/migrations`. Перша повторює схему Python і нічого не змінює в наявній базі. Друга додає таблиці `telegram_updates` (оброблені оновлення Telegram), `bot_dialogs` (незавершені діалоги), `notifications` (черга повідомлень) і два індекси. Python їх не використовує, тому після міграції працює далі.

Сервер сам міграцій не застосовує:

```sh
cd backend
go run ./cmd/migrate status   # лише читає
go run ./cmd/migrate verify   # лише читає
go run ./cmd/migrate up
```

Поки обидві версії живі, зміну схеми вносьте і в `schema.py`, і в нову міграцію. `scripts/check_go_migration.sh` порівнює схеми.
