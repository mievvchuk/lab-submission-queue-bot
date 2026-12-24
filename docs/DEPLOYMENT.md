# Розгортання

## Чинна версія на Python

Змінні середовища описано в [CONFIGURATION.md](CONFIGURATION.md).

### Перед релізом

1. CI у pull request зелений.
2. Зроблено й перевірено резервну копію за [MIGRATION_PLAN.md](MIGRATION_PLAN.md).
3. `python -m queue_bot.check_config` завершується без помилок.
4. Студентів попереджено, якщо зміна впливає на них.

Render може розгортати `main` автоматично, тому зливайте релізний pull request лише після цих кроків. Не запускайте другий екземпляр із тим самим `BOT_TOKEN`: Telegram поверне конфлікт polling.

### Після релізу

1. `/api/health` повертає 200 і очікувану версію.
2. У журналі сервера немає повторних помилок polling.
3. `/start` відкриває меню, `/app` — Mini App.
4. Тестовий запис: стати в чергу, вийти, перевірити історію.
5. Оцінка, внесена в боті, видна в Mini App.

### Відкат

Розгорніть попередній коміт у Render. Умови щодо бази — у [MIGRATION_PLAN.md](MIGRATION_PLAN.md). Відновлюйте базу з копії лише тоді, коли пошкоджено дані: зміни після створення копії буде втрачено.

## Локальний запуск Go

Потрібен токен окремого тестового бота. Запишіть `BOT_TOKEN` і `OWNER_ID` у `.env`:

```sh
docker compose up --build
```

`http://localhost:8080/api/health/ready` поверне 200. Mini App потребує підпису Telegram, тому у звичайному браузері покаже прохання відкрити його з бота.

## Перехід на Go

Виконуйте лише після staging і рішення власника. Не робіть цього з 17:00 до 22:00 і в неділю ввечері: версії позначають надіслані нагадування по-різному, тож студенти можуть отримати їх двічі.

1. Зробіть і перевірте резервну копію за [MIGRATION_PLAN.md](MIGRATION_PLAN.md).
2. Створіть на Render **новий** сервіс типу Docker, автоматичне розгортання вимкніть. Задайте змінні з таблиці й `BOT_MODE=disabled`.
3. Виконайте `migrate up` з адресою Production. Python працює далі.
4. Перевірте `/api/health/ready` нового сервісу. У цьому режимі він нічого не надсилає.
5. Зупиніть сервіс Python і дочекайтеся завершення процесу.
6. Задайте новому сервісу `BOT_MODE=webhook` і перезапустіть його. Він сам зареєструє webhook.
7. У BotFather вкажіть нову адресу Mini App.
8. Перевірте `/start`, запис у чергу, вихід, виклик.

| Змінна | Значення |
| --- | --- |
| `BOT_TOKEN`, `DATABASE_URL`, `OWNER_ID` | Ті самі, що в Python |
| `STUDENT_GROUP`, `TZ`, `SEMESTER_END_DATE`, `INITIAL_ADMIN_IDS` | Ті самі, що в Python |
| `MINI_APP_URL` | `https://<новий сервіс>/app/` |
| `WEBHOOK_SECRET` | Щонайменше 32 випадкові символи |
| `RECOGNITION_PROVIDER`, `GEMINI_API_KEY` або `NVIDIA_API_KEY`, `NVIDIA_MODEL`, `NVIDIA_API_URL` | Ті самі, що в Python. Без ключа канал і фото вимкнено |
| `GROUP_CHAT_ID` | Чат групи для опитувань. Команда `/link_group` у чаті має перевагу |
| `TELEGRAM_LOGIN_CLIENT_ID`, `TELEGRAM_LOGIN_CLIENT_SECRET` | Вхід із браузера. Адреса повернення в BotFather: `https://<адреса>/auth/telegram/callback`. Без них Mini App працює лише в Telegram |
| `ALERTS_API_TOKEN` | Ключ alerts.in.ua. Без нього здача не зупиняється під час тривоги |
| `REPLACEMENTS_CHANNEL`, `CHANNEL_POLL_SECONDS` | Необов'язкові: публічний канал і період перевірки, від 60 секунд |

**Повернення до Python:** задайте Go `BOT_MODE=disabled` і перезапустіть, вилучіть webhook командою нижче й запустіть Python. Без цього Telegram не віддаватиме оновлення через polling. Поверніть адресу Mini App у BotFather. Базу відновлювати не треба. Ніколи не запускайте обидві версії з ботом одночасно.

```sh
curl -fsS "https://api.telegram.org/bot$BOT_TOKEN/deleteWebhook"
```
