# HTTP API Mini App

Базова адреса — `/api/miniapp`. Потрібен заголовок `Authorization: tma <initData>` або сесія браузера. Тіло POST — JSON. Адміністративні дії потребують `?mode=admin`, і сервер окремо перевіряє роль.

| Метод і шлях | Призначення |
| --- | --- |
| `GET /bootstrap` | Профіль, налаштування, черги, обміни, найближча пара, останні оцінки, прогрес лабораторних, версія |
| `GET /group` | Склад групи: імена й підгрупи |
| `POST /register` | Реєстрація: `full_name` |
| `POST /settings` | `notify_schedule`, `notify_swaps`, `notify_labs`, `share_journal` — лише `true` або `false` |
| `GET /catalog` | Предмети й викладачі, доступні підгрупі |
| `POST /queues` | Створити чергу |
| `GET /queues/{id}` | Черга з учасниками |
| `POST /queues/{id}/{action}` | `join`, `leave`, `edit`, `complete`, `finish-turn`, `not-passed`, `wish`, `swap`, `attendance` |
| `POST /swaps/{token}` | Відповісти на обмін: `accept` |
| `GET /history?page=1` | Власні завершені записи, по 20 |
| `GET /schedule?date=&view=week` | Розклад на день або тиждень |
| `GET /journal?period=&scope=group` | Власний журнал або журнал групи |
| `POST /journal` | `action`: `submit`, `delete`, `date`, `control` |
| `GET`, `POST /bugs`, `/proposals` | Звернення та пропозиції |
| `POST /admin/queues/{id}` | `action`: `pause`, `resume`, `close`, `archive`, `settings` (`description`, `capacity`), `add_students` |
| `/admin/...` | Керування чергами, студентами, розкладом і каталогом |

Дії з власним записом у черзі потребують `entry_id` і `revision` з останньої відповіді. Винятки — `join` і `attendance`.

## Помилки

Відповідь має вигляд `{"error": "Текст українською"}`.

| Код | Причина |
| --- | --- |
| 400 | Некоректні дані або дія неможлива |
| 401 | Підпис відсутній, неправильний або застарів |
| 403 | Немає прав, доступ обмежено або студент не зареєстрований |
| 404 | Чергу або запис не знайдено |
| 409 | Дані змінилися — оновіть екран |
| 429 | Забагато запитів, див. `Retry-After` |
| 500 | Внутрішня помилка; `error_code` допоможе знайти її в журналі |
| 503 | Запуск, перезапуск або технічні роботи |

## Стан сервісу

`GET /health` підтверджує, що вебпроцес працює. `GET /api/health` також перевіряє базу: 200 — готово, 503 — ні. Результат кешується на 10 секунд. Роботу Telegram polling ці адреси не перевіряють.
