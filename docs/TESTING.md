# Тестування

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

Після зміни SQL виконайте `sqlc generate` у `backend`, після зміни контракту — `npm run generate` у `mini-app`. CI відхилить застарілий код.

Telegram у тестах замінено: справжнім студентам нічого не надсилається.

## Ручна перевірка

Mini App перевіряйте в Telegram на телефоні у світлій і темній темах: запис у чергу, вихід, журнал, налаштування. Перемкніть телефон у режим без мережі й переконайтеся, що помилка зрозуміла.
