# Error diagnostics

Unexpected errors in Telegram messages, callbacks, Mini App requests, and background jobs go through `queue_bot/services/diagnostics.py`. An incident includes its ID, UTC time, error type, context, and traceback. The server logs each failure. Only the owner receives the technical JSON report. Repeated errors in the same context are grouped for five minutes.

Students can report a problem through the support screen. Include the screen name, steps, expected result, and approximate time. The recent incident buffer covers up to 200 users for 24 hours and resets on restart. Already delivered reports remain available to the owner.

## Reading the logs

- If two Telegram polling workers overlap during deployment, compare instance IDs and shutdown timestamps. Persistent conflicts warrant checking for another process using the same bot token.
- For Alerts API failures, inspect the HTTP status, exception class, attempt number, and retry delay. HTTP 429 indicates rate limiting. Check credentials for 401 and service access for 403. A recovery message confirms a valid response. Attendance follows its own [resume rules](QUEUE_ATTENDANCE.md).
- If Telegram or the database is unavailable, inspect server logs directly. A healthy web endpoint alone cannot confirm background jobs are running.

Keep secrets out of tickets. The diagnostic layer masks credentials and omits SQL values, request bodies, authorization headers, and private form data. The PostgreSQL adapter records the query template only. See [psycopg parameter handling](https://www.psycopg.org/psycopg3/docs/basic/params.html).
