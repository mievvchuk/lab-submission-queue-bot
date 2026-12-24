# Тестування

## Go і Mini App

Потрібні Go 1.27, Node.js 22 і окрема PostgreSQL 16, користувач якої може створювати бази. Playwright створює базу `queue_e2e` заново під час кожного запуску.

```sh
export TEST_DATABASE_URL=postgresql://queue_test:local_ci_only@localhost:5432/queue_test

cd backend
go vet ./... && go test -race ./...

cd ../mini-app
npm ci
npm run lint && npm run typecheck && npm test && npm run build
npx playwright install chromium
npm run e2e          # знімки екранів — у test-results/screens
```

Після зміни SQL виконайте `sqlc generate` у `backend`, після зміни контракту — `npm run generate` у `mini-app`. CI відхилить застарілий код. `scripts/check_go_migration.sh` перевіряє перехід з бази Python і повернення.

Telegram у тестах замінено: справжнім студентам нічого не надсилається.

## Python

Потрібні Python 3.11, Node.js 22 і окрема PostgreSQL. Користувач бази має право створювати бази. Ніколи не вказуйте Production у `TEST_DATABASE_URL`.

```sh
python -m pip install -r requirements.txt ruff pip-audit
export TEST_DATABASE_URL=postgresql://queue_test:local_ci_only@localhost:5432/queue_test
ruff check .
python -m pytest -q
node --test tests/mini_app_frontend.test.cjs tests/mini_app_features.test.cjs tests/pwa_install.test.cjs
pip-audit -r requirements.txt --ignore-vuln CVE-2026-137940
```

Кожен тест отримує власну копію схеми. Telegram замінено заглушкою, тому повідомлення нікому не надсилаються. CI виконує ті самі команди для кожного pull request.

| Що перевіряється | Файли |
| --- | --- |
| Захист власника | `test_owner_protection.py` |
| Сповіщення | `test_preferences.py` |
| Історія черг, команди | `test_student_history.py` |
| Статуси API, ліміт запитів, `/api/health` | `test_http_contract.py` |

### Ручна перевірка

Mini App перевіряйте в Telegram на телефоні у світлій і темній темах: запис у чергу, вихід, вкладка «Лабораторні», налаштування. Перемкніть телефон у режим без мережі й переконайтеся, що помилка зрозуміла.
