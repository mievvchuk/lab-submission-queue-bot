-- name: GetActiveRun :one
SELECT * FROM lesson_runs WHERE session_id = sqlc.arg(session_id) AND active = 1 AND ends_at > sqlc.arg(now)::bigint;

-- name: ListActiveRuns :many
SELECT * FROM lesson_runs WHERE active = 1 ORDER BY session_id;

-- name: InsertRun :one
INSERT INTO lesson_runs (session_id, started_at, ends_at) VALUES ($1, $2, $3) RETURNING *;

-- name: StopRuns :exec
UPDATE lesson_runs SET active = 0 WHERE session_id = $1 AND active = 1;

-- name: ShiftRun :exec
UPDATE lesson_runs SET started_at = started_at + sqlc.arg(delta)::bigint WHERE id = sqlc.arg(id);

-- name: ShiftTurns :exec
UPDATE lesson_attendance SET deadline = deadline + sqlc.arg(delta)::bigint,
    turn_due = CASE WHEN turn_due > 0 THEN turn_due + sqlc.arg(delta)::bigint ELSE turn_due END WHERE run_id = sqlc.arg(run_id);

-- name: DeleteStaleTurns :exec
-- Вільне місце може зайняти інший студент: присутність попередника він не успадковує.
DELETE FROM lesson_attendance a WHERE a.run_id = $1 AND NOT EXISTS (
    SELECT 1 FROM queue_entries e WHERE e.id = a.entry_id AND e.user_id = a.user_id AND e.status = 'active');

-- name: ListEntriesWithoutTurn :many
SELECT e.id, e.user_id::int AS user_id FROM queue_entries e
WHERE e.session_id = sqlc.arg(session_id) AND e.status = 'active' AND e.user_id IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM lesson_attendance a WHERE a.run_id = sqlc.arg(run_id) AND a.entry_id = e.id)
ORDER BY e.position;

-- name: InsertTurn :one
INSERT INTO lesson_attendance (run_id, entry_id, user_id, token) VALUES ($1, $2, $3, $4) RETURNING *;

-- name: ListTurns :many
SELECT a.*, r.session_id, e.position::int AS position, e.planned_minutes, u.telegram_id, u.full_name
FROM lesson_attendance a JOIN lesson_runs r ON r.id = a.run_id
JOIN queue_entries e ON e.id = a.entry_id AND e.user_id = a.user_id AND e.status = 'active'
JOIN users u ON u.id = a.user_id
WHERE a.run_id = ANY (sqlc.arg(run_ids)::int[]) ORDER BY a.run_id, e.position;

-- name: ListActiveRunsOf :many
SELECT r.*, EXISTS (SELECT 1 FROM bot_state b WHERE b.key = 'lesson_checkin:' || r.id::text) AS checked_in
FROM lesson_runs r WHERE r.active = 1 AND r.ends_at > sqlc.arg(now)::bigint AND r.session_id = ANY (sqlc.arg(session_ids)::int[]);

-- name: FindTurnSession :one
SELECT r.session_id FROM lesson_attendance a JOIN lesson_runs r ON r.id = a.run_id WHERE a.token = $1;

-- name: ChangeTurn :one
UPDATE lesson_attendance SET state = sqlc.arg(state), deadline = sqlc.narg(deadline), turn_due = sqlc.narg(turn_due),
    token = sqlc.arg(token), revision = revision + 1 WHERE id = sqlc.arg(id) RETURNING *;

-- name: EndTurn :exec
-- Завершений підхід повертає студента до присутніх, щоб він міг здати решту робіт пізніше.
UPDATE lesson_attendance a SET state = 'present', deadline = NULL, turn_due = NULL, warned = 0,
    revision = revision + 1, token = sqlc.arg(token)
FROM lesson_runs r WHERE r.id = a.run_id AND r.active = 1 AND a.entry_id = sqlc.arg(entry_id) AND a.state IN ('called', 'serving');

-- name: MarkWarned :exec
UPDATE lesson_attendance SET warned = 1 WHERE id = $1;

-- name: QueueTurnMessage :exec
INSERT INTO lesson_messages (attendance_id, revision, kind) VALUES ($1, $2, $3) ON CONFLICT (attendance_id, revision, kind) DO NOTHING;

-- name: ListDueTurnMessages :many
SELECT m.id, r.session_id FROM lesson_messages m JOIN lesson_attendance a ON a.id = m.attendance_id
JOIN lesson_runs r ON r.id = a.run_id JOIN queue_sessions s ON s.id = r.session_id
WHERE m.sent = 0 AND m.retry_at <= sqlc.arg(now)::bigint AND s.status <> 'paused' ORDER BY m.id LIMIT 50;

-- name: ClaimTurnMessage :one
UPDATE lesson_messages SET retry_at = sqlc.arg(retry_at), attempts = attempts + 1
WHERE id = sqlc.arg(id) AND sent = 0 AND retry_at <= sqlc.arg(now)::bigint RETURNING *;

-- name: GetTurnForMessage :one
SELECT a.id, a.revision, a.state, a.token, a.entry_id, u.telegram_id, r.session_id, s.subject_id, s.teacher_id, s.queue_type
FROM lesson_attendance a JOIN lesson_runs r ON r.id = a.run_id AND r.active = 1 AND r.ends_at > sqlc.arg(now)::bigint
JOIN queue_sessions s ON s.id = r.session_id AND s.status <> 'archived'
JOIN queue_entries e ON e.id = a.entry_id AND e.user_id = a.user_id AND e.status = 'active'
JOIN users u ON u.id = a.user_id WHERE a.id = sqlc.arg(id);

-- name: FinishTurnMessage :exec
UPDATE lesson_messages SET sent = 1 WHERE id = $1;

-- name: DelayTurnMessage :exec
UPDATE lesson_messages SET retry_at = $2 WHERE id = $1;

-- name: ArmDeadline :exec
-- Час на відповідь відлічуємо від доставки, а не від постановки повідомлення в чергу.
UPDATE lesson_attendance SET deadline = sqlc.arg(deadline)::bigint
WHERE id = sqlc.arg(id) AND revision = sqlc.arg(revision) AND deadline IS NULL;

-- name: SetRunEnd :exec
UPDATE lesson_runs SET ends_at = $2 WHERE id = $1;

-- name: ShiftTurnsSince :exec
-- Пауза через тривогу: час на відповідь повертається всім поточним здачам, крім призупинених координатором.
UPDATE lesson_attendance a SET deadline = a.deadline + d.delta,
    turn_due = CASE WHEN a.turn_due > 0 THEN a.turn_due + d.delta ELSE a.turn_due END
FROM (SELECT r.id, GREATEST(0, sqlc.arg(now)::bigint - GREATEST(sqlc.arg(since)::bigint, r.started_at)) AS delta
      FROM lesson_runs r JOIN queue_sessions s ON s.id = r.session_id
      WHERE r.active = 1 AND r.ends_at > sqlc.arg(now)::bigint AND s.status <> 'paused') d
WHERE a.run_id = d.id;

-- name: ShiftRunsSince :exec
UPDATE lesson_runs r SET started_at = r.started_at + GREATEST(0, sqlc.arg(now)::bigint - GREATEST(sqlc.arg(since)::bigint, r.started_at))
FROM queue_sessions s
WHERE s.id = r.session_id AND r.active = 1 AND r.ends_at > sqlc.arg(now)::bigint AND s.status <> 'paused';
