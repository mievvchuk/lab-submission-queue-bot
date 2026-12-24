-- name: ListGrades :many
SELECT * FROM journal_cells WHERE user_id = $1 AND period = $2 AND deleted_at IS NULL ORDER BY subject_key, kind, number, part;

-- name: ListGradePeriods :many
SELECT DISTINCT period FROM journal_cells WHERE user_id = $1 AND deleted_at IS NULL ORDER BY period DESC;

-- name: ListRecentGrades :many
SELECT * FROM journal_cells WHERE user_id = $1 AND period = $2 AND deleted_at IS NULL ORDER BY updated_at DESC, id LIMIT $3;

-- name: LockGrade :one
SELECT * FROM journal_cells WHERE user_id = $1 AND period = $2 AND subject_key = $3 AND kind = $4 AND number = $5 AND part = $6 FOR UPDATE;

-- name: InsertGrade :one
INSERT INTO journal_cells (id, user_id, period, subject_key, subject_name, kind, number, part, grade, note)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (user_id, period, subject_key, kind, number, part) DO NOTHING RETURNING *;

-- name: UpdateGrade :one
UPDATE journal_cells SET grade = $2, note = $3, subject_name = $4, deleted_at = NULL,
    revision = revision + 1, updated_at = CURRENT_TIMESTAMP WHERE id = $1 RETURNING *;

-- name: DeleteGrade :one
UPDATE journal_cells SET deleted_at = CURRENT_TIMESTAMP, revision = revision + 1, updated_at = CURRENT_TIMESTAMP
WHERE id = $1 RETURNING *;

-- name: LogGrade :exec
INSERT INTO journal_cell_events (id, record_id, actor_id, action, snapshot) VALUES ($1, $2, $3, $4, $5);

-- name: ListControls :many
SELECT subject_key, control FROM journal_controls WHERE period = $1;

-- name: SetControl :exec
INSERT INTO journal_controls (period, subject_key, control, updated_by) VALUES ($1, $2, $3, $4)
ON CONFLICT (period, subject_key) DO UPDATE SET control = excluded.control, updated_by = excluded.updated_by;

-- name: DeleteControl :exec
DELETE FROM journal_controls WHERE period = $1 AND subject_key = $2;

-- name: ListAttestationDates :many
SELECT subject_key, number, due_date FROM journal_dates WHERE period = $1 AND due_date IS NOT NULL;
