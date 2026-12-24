# Lab Submission Queue Bot

A Telegram bot and Mini App for students to reserve a place in line, choose the labs they are ready to submit, and get notified when it is their turn. Students can also check timetable changes and track finished labs without leaving Telegram.

## Joining a queue

1. Register with your full name and choose your subgroup.
2. Search for an available queue and choose a class or a consultation.
3. Select the labs you plan to submit and estimate how much time you need.
4. Pick an available position or join at the end. The bot checks availability before confirming your entry.

Your entry shows your position and the number of people ahead. When participants have supplied enough timing information, the Mini App also shows an estimated wait.

## Managing your place

- Edit your lab selection or planned time without giving up your position.
- Ask another student to swap places, or signal that you would prefer to move up or down.
- Confirm attendance when class starts. If you are late or unavailable, the bot can call the next student while keeping your place.
- Mark individual labs as complete. Unfinished work stays with your entry for the next session.
- Leave the queue to make your position available to another student.

## Timetable and substitutions

View today's classes, tomorrow's schedule, or the full week. The timetable accounts for alternating weeks, working Saturdays, and substitutions. Exams show their assigned start time and room when available.

The bot can read substitution notices from a Telegram channel, including tables split across multiple images. Administrators can review and correct the extracted entries before publishing them.

## Lab progress and communication

Students can see which labs they have passed and which remain. They can also vote in Telegram polls, suggest changes, and report problems to administrators.

## Administration

Administrators can create queues, manage participants, schedule consultations, edit the timetable, and look up past sessions. The owner manages administrator access and group settings.

## Privacy

The bot does not keep a gradebook. A lab counts as finished when it is marked as passed in a queue.

## Rebuild in progress

A Go server (`backend/`) and a React Mini App (`mini-app/`) are being prepared to replace the Python version on the same database. They are not in production. The new Mini App has a personal gradebook that only its student can read. See the [status](docs/REBUILD_STATUS.md) and [how to run the tests](docs/TESTING.md).

## Development

Python 3.11, aiogram 3, aiohttp, PostgreSQL 16, and a Mini App in plain JavaScript without a build step. The bot and the Mini App share one service layer.

```sh
python -m pip install -r requirements.txt
cp .env.example .env   # use a separate test bot and database
python -m queue_bot.check_config
python bot.py
```

| Topic | Document |
| --- | --- |
| User guides (Ukrainian) | [Student](docs/STUDENT_GUIDE.md), [group coordinator](docs/GROUP_COORDINATOR_GUIDE.md), [owner](docs/OWNER_GUIDE.md) |
| Design | [Architecture](docs/ARCHITECTURE.md), [database](docs/DATABASE.md), [API](docs/API.md), [security](docs/SECURITY.md) |
| Operations | [Configuration](docs/CONFIGURATION.md), [deployment](docs/DEPLOYMENT.md), [migration](docs/MIGRATION_PLAN.md), [testing](docs/TESTING.md) |
| Rebuild | [Status](docs/REBUILD_STATUS.md), [feature matrix](docs/FEATURE_MATRIX.md), [changelog](CHANGELOG.md) |
