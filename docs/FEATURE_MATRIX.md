# Матриця функцій

«Готово» означає, що є код і автоматичні тести. У Production працює Python-версія.

| Функція | Python | Go і TypeScript | Критерій | Тести |
| --- | --- | --- | --- | --- |
| Реєстрація, ім'я, підгрупа | `services/users.py` | `internal/students` | Без імені доступне лише знайомство | `students`, `api`, `app.spec.ts` |
| Створення черги, запис, вихід | `services/queues.py` | `internal/queue` | Запис одним дотиком; місце займає один студент навіть за одночасних запитів | `queue`, `api`, `bot`, `app.spec.ts` |
| План робіт і часу, часткова здача | `services/queues.py` | `internal/queue`, `PlanDialog.tsx` | Нездані роботи лишаються у плані | `queue`, `components.test.tsx` |
| Обмін місцями, бажання | `services/swap_requests.py` | `internal/queue` | Обмін підтверджує другий студент | `queue`, `app.spec.ts` |
| Виклик, пропуск, повернення, у кінець | `services/attendance.py` | `internal/queue` | Одночасно викликано одного студента | `queue`, `api`, `bot` |
| Пауза, закриття, архів, ліміт | `services/queue_lifecycle.py` | `internal/queue` | Архів не змінюється | `queue`, `api` |
| Нагадати й викликати наступного за розкладом | `services/attendance.py` | `internal/jobs` | Відповідь очікується 10 хвилин | `queue`, `jobs` |
| Власний журнал оцінок | Вилучено з інтерфейсу, дані збережено | `internal/grades`, `JournalPage.tsx` | Видно лише власні оцінки; 4,49 → 4, 4,50 → 5 | `grades`, `api`, `app.spec.ts` |
| Прогрес лабораторних | `services/lab_progress.py` | `internal/grades` | Здане в черзі одразу видно | `grades`, `app.spec.ts` |
| Розклад із чергуванням тижнів і замінами | `services/schedule.py` | `internal/schedule` | Показує заміни, які є в базі | `schedule` |
| Редагування розкладу, замін, екзаменів і робочих субот | `services/{schedule,replacements,working_days}.py` | `internal/schedule/edit.go`, `ScheduleEditPage.tsx` | Застарілий екран не перезаписує чужу зміну; група отримує повідомлення лише після кнопки | `schedule`, `api`, `app.spec.ts` |
| Імпорт замін із каналу та з фото | `services/{channel_import,recognition,schedule_notes}.py` | `internal/imports`, `internal/recognition`, `ImportReview.tsx` | Без підтвердження людини розклад не змінюється; нечітка таблиця дає помилку, а не «замін немає» | `recognition`, `imports`, `api`, `bot`, `app.spec.ts` |
| Сповіщення та їх вимкнення | розсилки в `services` | `internal/notifications`, `internal/jobs` | Кожне надходить один раз | `notifications`, `jobs` |
| Студенти, координатори, блокування | `services/admins.py` | `internal/admin`, `AdminPage.tsx` | Власника не можна обмежити | `api` |
| Лабораторні каталогу, звернення, журнал дій | `services` | `internal/admin` | Доступ лише координаторам | `api` |
| Автономний режим | `sw.js` | Останні дані з повідомленням | Помилку можна повторити | `app.spec.ts` |
| Пауза під час повітряної тривоги | `services/air_alerts.py` | `internal/alerts` | Час на відповідь не спливає; без зв'язку з сервісом тривог виклики зупинено | `alerts`, `queue` |
| Час початку консультації | `services/consultations.py` | `internal/queue/consultation.go` | Здача починається сама; прострочений план скасовується | `queue`, `app.spec.ts` |
| Вибір місця під час запису | `handlers/queue.py` | `internal/bot`, `QueuePage.tsx` | Пропонуються лише вільні місця | `bot`, `app.spec.ts` |
| Предмети й викладачі, архів предметів | `services/subjects.py` | `internal/catalog/edit.go`, `SubjectsEditor.tsx` | Після перейменування оцінки лишаються; архів закриває черги, але не чіпає журнал | `catalog`, `api`, `app.spec.ts` |
| Пропозиції студентів | `services/subjects.py` | `internal/admin/subjects.go` | Рішення приймає лише власник | `api`, `bot` |
| Скільки пар лишилося, `/remaining` | `services/schedule.py` | `internal/schedule/remaining.go` | Скасовані пари не рахуються | `schedule`, `app.spec.ts` |
| Опитування, `/polls`, `/link_group` | `services/polls.py` | `internal/polls`, `PollsPage.tsx` | Кнопки бота замість вбудованих опитувань Telegram: голоси з бота, групи й Mini App потрапляють в один підсумок | `polls`, `bot`, `app.spec.ts` |

## Лишилося в Python

| Функція | Наслідок, якщо перейти зараз |
| --- | --- |
| Текстові оголошення про заміни («завтра 4 пара за розкладом…») | Заміни вносять у Mini App або з фото |
| Завантаження фото таблиці з Mini App | Фото надсилають боту |
| Завантаження розкладу файлом JSON | Кожну пару вносять у Mini App |
| Вхід із браузера без Telegram | Mini App працює лише в Telegram |
| Фото у зверненнях | Лише текстові звернення |
| Діагностика помилок для власника | Лише журнал сервера |
| Час завершення технічних робіт і розсилка про них | Лише вмикання та вимикання |
