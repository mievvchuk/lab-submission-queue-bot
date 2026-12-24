-- name: GetSession :one
SELECT * FROM queue_sessions WHERE id = $1;

-- name: LockSession :one
-- Усі зміни черги беруть це блокування першим, тому порядок блокувань однаковий.
SELECT * FROM queue_sessions WHERE id = $1 FOR UPDATE;

-- name: ListSessions :many
SELECT * FROM queue_sessions WHERE status <> 'archived' ORDER BY id DESC;

-- name: InsertSession :one
INSERT INTO queue_sessions (subject_id, teacher_id, lesson_title, queue_type, description, capacity)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (subject_id, teacher_id, queue_type) WHERE status <> 'archived' DO NOTHING RETURNING *;

-- name: FindUnfinishedSession :one
SELECT * FROM queue_sessions WHERE subject_id = $1 AND teacher_id = $2 AND queue_type = $3 AND status <> 'archived';

-- name: SetSessionState :exec
UPDATE queue_sessions SET status = $2, paused_at = sqlc.narg(paused_at) WHERE id = $1;

-- name: UpdateSessionSettings :exec
UPDATE queue_sessions SET description = $2, capacity = $3 WHERE id = $1;

-- name: ArchiveSession :exec
UPDATE queue_sessions SET status = 'archived', closed_at = CURRENT_TIMESTAMP, paused_at = NULL WHERE id = $1;

-- name: ArchiveEntries :exec
UPDATE queue_entries SET status = 'removed', position = NULL, completed_at = CURRENT_TIMESTAMP
WHERE session_id = $1 AND status = 'active' AND user_id IS NOT NULL;

-- name: DeleteVacantEntries :exec
DELETE FROM queue_entries WHERE session_id = $1 AND status = 'active' AND user_id IS NULL;

-- name: ListEntries :many
SELECT e.*, u.full_name, u.telegram_id,
       EXISTS (SELECT 1 FROM lesson_attendance a JOIN lesson_runs r ON r.id = a.run_id AND r.active = 1
               WHERE a.entry_id = e.id AND a.state IN ('called', 'serving')) AS at_teacher
FROM queue_entries e LEFT JOIN users u ON u.id = e.user_id
WHERE e.session_id = ANY (sqlc.arg(session_ids)::int[]) AND e.status = 'active'
ORDER BY e.session_id, e.position, e.id;

-- name: GetEntry :one
SELECT * FROM queue_entries WHERE id = $1;

-- name: GetOwnEntry :one
SELECT e.* FROM queue_entries e JOIN users u ON u.id = e.user_id
WHERE e.session_id = sqlc.arg(session_id) AND u.telegram_id = sqlc.arg(telegram_id) AND e.status = 'active';

-- name: InsertEntry :one
INSERT INTO queue_entries (session_id, user_id, position, coursework_priority) VALUES ($1, $2, $3, $4) RETURNING *;

-- name: InsertVacantEntries :exec
INSERT INTO queue_entries (session_id, user_id, position)
SELECT sqlc.arg(session_id)::int, NULL, place FROM generate_series(sqlc.arg(first)::int, sqlc.arg(last)::int) AS place;

-- name: TakeVacantEntry :one
UPDATE queue_entries SET user_id = sqlc.arg(user_id)::int, lab_count = NULL, planned_minutes = NULL, labs_passed = 0,
    selected_labs = NULL, passed_labs = '[]', entry_revision = entry_revision + 1, ready_to_swap = FALSE,
    swap_wish = NULL, coursework_priority = FALSE, created_at = CURRENT_TIMESTAMP
WHERE id = sqlc.arg(id) AND user_id IS NULL RETURNING *;

-- name: SetEntryPlan :exec
UPDATE queue_entries SET selected_labs = $2, lab_count = $3, planned_minutes = $4, entry_revision = entry_revision + 1 WHERE id = $1;

-- name: SetEntryProgress :exec
UPDATE queue_entries SET selected_labs = $2, passed_labs = $3, lab_count = $4, planned_minutes = $5,
    labs_passed = labs_passed + sqlc.arg(newly_passed)::int, entry_revision = entry_revision + 1 WHERE id = $1;

-- name: ClearPositions :exec
UPDATE queue_entries SET position = NULL WHERE session_id = $1 AND status = 'active';

-- name: SetPositions :exec
-- Позиції 1..N за порядком масиву. Перед цим ClearPositions звільняє унікальний індекс.
UPDATE queue_entries e SET position = o.place
FROM unnest(sqlc.arg(ids)::int[]) WITH ORDINALITY AS o(id, place) WHERE e.id = o.id;

-- name: CloseEntry :exec
UPDATE queue_entries SET status = $2, position = NULL, ready_to_swap = FALSE, swap_wish = NULL,
    entry_revision = entry_revision + 1, completed_at = CURRENT_TIMESTAMP WHERE id = $1;

-- name: CopyLeftEntry :exec
-- Історія виходу зберігається окремим рядком, а саме місце лишається вільним.
INSERT INTO queue_entries (session_id, user_id, position, status, completed_at, lab_count, planned_minutes, labs_passed, selected_labs, passed_labs)
SELECT session_id, user_id, NULL, 'left', CURRENT_TIMESTAMP, lab_count, planned_minutes, labs_passed, selected_labs, passed_labs
FROM queue_entries WHERE queue_entries.id = $1;

-- name: VacateEntry :exec
UPDATE queue_entries SET user_id = NULL, lab_count = NULL, planned_minutes = NULL, labs_passed = 0, selected_labs = NULL,
    passed_labs = '[]', entry_revision = entry_revision + 1, ready_to_swap = FALSE, swap_wish = NULL, coursework_priority = FALSE
WHERE id = $1;

-- name: ResetEntryPriority :exec
UPDATE queue_entries SET ready_to_swap = FALSE, swap_wish = NULL, coursework_priority = FALSE,
    entry_revision = entry_revision + 1 WHERE id = $1;

-- name: BumpEntry :exec
UPDATE queue_entries SET entry_revision = entry_revision + 1 WHERE id = $1;

-- name: SetSwapWish :exec
UPDATE queue_entries SET swap_wish = sqlc.narg(swap_wish), ready_to_swap = (sqlc.narg(swap_wish)::text IS NOT NULL) WHERE id = sqlc.arg(id);

-- name: ListHistory :many
SELECT e.id, e.status, e.created_at, e.completed_at, e.passed_labs, s.subject_id, s.teacher_id, s.queue_type
FROM queue_entries e JOIN queue_sessions s ON s.id = e.session_id JOIN users u ON u.id = e.user_id
WHERE u.telegram_id = sqlc.arg(telegram_id) AND u.deleted_at IS NULL AND e.status <> 'active'
ORDER BY COALESCE(e.completed_at, e.created_at) DESC, e.id DESC LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(skip);

-- name: ListPassedLabs :many
SELECT s.subject_id, e.passed_labs FROM queue_entries e JOIN queue_sessions s ON s.id = e.session_id
WHERE e.user_id = sqlc.arg(user_id)::int AND e.created_at >= sqlc.arg(since) AND e.passed_labs <> '[]';

-- name: SetCourseworkPriority :exec
UPDATE queue_entries SET coursework_priority = TRUE WHERE id = $1;
