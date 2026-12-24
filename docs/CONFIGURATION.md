# Налаштування

Сервер читає змінні середовища й перевіряє їх під час запуску. Приклад — [.env.example](../.env.example). Ключі зберігайте лише в налаштуваннях хостингу або в локальному `.env`, який Git ігнорує.

## Обов'язкові

| Змінна | Призначення |
| --- | --- |
| `BOT_TOKEN` | Токен бота з BotFather |
| `DATABASE_URL` | Рядок підключення до PostgreSQL |
| `OWNER_ID` | Telegram ID власника |

## Режим бота

| Змінна | Призначення |
| --- | --- |
| `BOT_MODE` | `disabled` — лише API й Mini App, `polling` — локальний тестовий бот, `webhook` — хостинг |
| `MINI_APP_URL` | Публічна адреса Mini App, закінчується на `/app/`. Обов'язкова для `webhook` |
| `WEBHOOK_SECRET` | Щонайменше 32 символи: літери, цифри, `_`, `-`. Обов'язковий для `webhook` |
| `MIGRATE_ON_START` | `true` — застосувати міграції перед запуском. За замовчуванням `false` |

Один токен — один працюючий бот. Для перевірок створіть окремого бота.

## Група

| Змінна | За замовчуванням | Призначення |
| --- | --- | --- |
| `STUDENT_GROUP` | `ПІ-231` | Назва групи, як у таблицях замін |
| `INITIAL_ADMIN_IDS` | власник | Перші координатори, через кому. Діє, лише поки таблиця координаторів порожня |
| `GROUP_CHAT_ID` | — | Чат групи для опитувань. Команда `/link_group` у чаті має перевагу |
| `SEMESTER_END_DATE` | `2026-12-14` | Кінець семестру. Оновлюйте щосеместру |
| `TZ` | `Europe/Kyiv` | Часовий пояс |

## Додаткові можливості

| Змінна | Призначення |
| --- | --- |
| `NVIDIA_API_KEY`, `NVIDIA_MODEL`, `NVIDIA_API_URL` | Розпізнавання таблиць через NVIDIA. Модель має приймати зображення |
| `RECOGNITION_PROVIDER=gemini`, `GEMINI_API_KEY` | Розпізнавання через Gemini |
| `RECOGNITION_PROVIDER=disabled` | Вимкнути розпізнавання. Без ключа воно вимкнене саме |
| `RECOGNITION_MAX_TOKENS`, `RECOGNITION_TIMEOUT_SECONDS` | Обмеження запиту до моделі |
| `REPLACEMENTS_CHANNEL`, `CHANNEL_POLL_SECONDS` | Публічний канал із таблицями замін і період перевірки, від 60 секунд |
| `ALERTS_API_TOKEN` | Ключ alerts.in.ua. Без нього здача не зупиняється під час тривоги в Хмельницькому районі |
| `TELEGRAM_LOGIN_CLIENT_ID`, `TELEGRAM_LOGIN_CLIENT_SECRET` | Вхід із браузера. У BotFather вкажіть адресу повернення `https://<адреса>/auth/telegram/callback`. Без них Mini App працює лише в Telegram |

## Сервер

`PORT` (8080), `HTTP_HOST` (`0.0.0.0`), `LOG_LEVEL` (`INFO`), `WEB_DIR` — каталог зібраного Mini App.
