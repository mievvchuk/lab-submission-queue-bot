# Тестування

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
| Підсумкові результати й оновлення старої бази | `test_journal_results.py` |
| Згода на показ оцінок і сповіщення | `test_preferences.py` |
| Історія черг, команди, останні оцінки | `test_student_history.py` |
| Статуси API, ліміт запитів, `/api/health` | `test_http_contract.py` |

## Ручна перевірка

Mini App перевіряйте в Telegram на телефоні у світлій і темній темах: запис у чергу, вихід, оцінка, вкладка «Підсумки», налаштування. Перемкніть телефон у режим без мережі й переконайтеся, що помилка зрозуміла.
