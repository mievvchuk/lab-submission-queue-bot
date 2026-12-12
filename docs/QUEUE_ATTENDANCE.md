# Queue positions and attendance

## Queue lifetime

A queue keeps its order between classes. Students can sign up before, during, or after a class. Each entry has a numbered position and a separate attendance record for the current session.

Students can join at the end or select a free position from 1 to 100. For example, if the last occupied position is 7, a student may choose 14 and leave 8 through 13 available. The server rechecks availability at confirmation. Leaving frees the position. A new occupant starts with their own work and attendance.

## Class sessions

The scheduler uses the effective timetable, including substitutions, alternating weeks, and working Saturdays. A matching class starts attendance checks five minutes after the scheduled start. Students receive a private prompt to confirm attendance. The response window is ten minutes.

Students who are late, absent, temporarily unavailable, or silent keep their queue positions. The bot can call the next eligible participant. When called, a student confirms readiness and starts their turn. An unanswered prompt does not move the student to the end.

Students can adjust planned time and lab selections. Marking only some labs as completed keeps the remaining work in the queue. Ending the session stops prompts and reminders. The next class checks attendance again.

## Consultations

Administrators can start a consultation immediately, after a delay, or at a specific date and time in Kyiv. Choose a duration from 10 to 240 minutes. Scheduled starts persist across restarts and can be edited or cancelled. Consultations use the same attendance and calling process as classes.

## Attendance pauses

When configured, the bot checks Alerts.in.ua for Khmelnytskyi Raion. An active alert, a failed request, or data older than 60 seconds pauses attendance. After a successful clear reading, the bot waits five minutes before resuming. Response timers pause while class end times stay fixed. Ended classes do not issue delayed calls.

The normal interval is 20 seconds. HTTP 429 triggers a wait of at least a minute and a reduced polling rate of one check every 45 seconds for an hour. The bot respects longer Retry-After values and persists the next retry time. HTTP 401 and 403 trigger a longer pause. See [Diagnostics](ERROR_DIAGNOSTICS.md).

## Regression checks

Use a test database. Verify simultaneous attempts to reserve the same position, partial completion, late arrival, recovery after an API failure, and a session that ends during a pause. Check that returning to the queue list preserves the student's entry.
