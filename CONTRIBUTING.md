# Contributing

## Branches and releases

Use `develop` for integration and `main` for production releases. Start a short-lived branch from the latest `develop`. Name it after the change, such as `fix/duplicate-signup`. Open a pull request against `develop` and describe what students or administrators will see. Remove the branch after its changes have merged.

Promote tested changes from `develop` to `main` in a release pull request. Keep both histories intact. If an urgent fix lands on `main`, bring it back to `develop` before the next release.

## Local checks

Use Python 3.11 and Node.js 22 to match CI. Install the dependencies in a virtual environment. See [Configuration](docs/CONFIGURATION.md) for runtime settings.

```sh
python -m pip install -r requirements.txt ruff pip-audit
ruff check .
python -m pytest -q --tb=short
node --test tests/mini_app_frontend.test.cjs tests/mini_app_features.test.cjs tests/pwa_install.test.cjs
python -m compileall -q bot.py queue_bot
```

Keep production credentials out of tests. Leave `DATABASE_URL` empty during testing. Use a dedicated PostgreSQL database for `TEST_DATABASE_URL`; its user must be allowed to create databases. Each test runs in its own temporary copy of the schema. CI runs the backend suite on PostgreSQL 16.

Add a regression test for each bug fix. Check both student and administrator permissions on the server. Preserve existing queue entries, grades, and session history across migrations. Do not send release announcements to users.

## Release checks

Back up production data before migrations. Run `python -m queue_bot.check_config`, review the CI results, and confirm the deployed commit on Render. Check `/health`, the Mini App, and polling logs. Avoid running a second polling worker with the production token. If a rollback is necessary, verify database compatibility before restoring the previous build.
