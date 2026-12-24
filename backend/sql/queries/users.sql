-- name: GetUser :one
SELECT * FROM users WHERE telegram_id = $1 AND deleted_at IS NULL;

-- name: GetUserAny :one
-- Разом із видаленими: обмеження діють і після видалення зі списку групи.
SELECT * FROM users WHERE telegram_id = $1;

-- name: GetUserByID :one
SELECT * FROM users WHERE id = $1 AND deleted_at IS NULL;

-- name: LockUser :one
SELECT * FROM users WHERE id = $1 AND deleted_at IS NULL FOR UPDATE;

-- name: LockRoster :exec
-- Дві одночасні реєстрації з однаковим ім'ям не мають створити двох студентів.
SELECT pg_advisory_xact_lock(hashtext('users.roster'));

-- name: ListUsers :many
SELECT * FROM users WHERE deleted_at IS NULL;

-- name: FindUserByName :one
SELECT * FROM users WHERE deleted_at IS NULL AND lower(full_name) = lower(sqlc.arg(full_name)::text) AND id <> sqlc.arg(except_id)::int
LIMIT 1;

-- name: InsertUser :one
INSERT INTO users (telegram_id, full_name) VALUES ($1, $2) RETURNING *;

-- name: InsertPlaceholder :one
-- Студент без Telegram отримує від'ємний номер, доки не зареєструється сам.
INSERT INTO users (telegram_id, full_name)
SELECT LEAST(COALESCE(MIN(telegram_id), 0), 0) - 1, sqlc.arg(full_name)::text FROM users
RETURNING *;

-- name: LinkTelegram :one
UPDATE users SET telegram_id = $2 WHERE id = $1 RETURNING *;

-- name: RestoreUser :one
UPDATE users SET deleted_at = NULL, full_name = $2 WHERE id = $1 RETURNING *;

-- name: RenameUser :one
UPDATE users SET full_name = $2 WHERE id = $1 AND deleted_at IS NULL RETURNING *;

-- name: SetSubgroup :one
UPDATE users SET subgroup = sqlc.arg(subgroup)::int WHERE telegram_id = sqlc.arg(telegram_id) AND deleted_at IS NULL RETURNING *;

-- name: SetPreferences :one
UPDATE users SET
    notify_schedule = COALESCE(sqlc.narg(notify_schedule), notify_schedule),
    notify_swaps = COALESCE(sqlc.narg(notify_swaps), notify_swaps),
    notify_labs = COALESCE(sqlc.narg(notify_labs), notify_labs)
WHERE telegram_id = sqlc.arg(telegram_id) AND deleted_at IS NULL RETURNING *;

-- name: DeleteUser :exec
UPDATE users SET deleted_at = CURRENT_TIMESTAMP WHERE id = $1;

-- name: BlockUser :exec
UPDATE users SET is_blocked = TRUE, banned_until = sqlc.narg(banned_until) WHERE id = sqlc.arg(id);

-- name: UnblockUser :execrows
UPDATE users SET is_blocked = FALSE, banned_until = NULL WHERE id = $1;

-- name: ExpireBan :exec
-- Умова за banned_until не дає зняти новіше обмеження.
UPDATE users SET is_blocked = FALSE, banned_until = NULL
WHERE id = sqlc.arg(id) AND banned_until = sqlc.arg(banned_until)::text AND is_blocked;

-- name: ListActiveEntriesOfUser :many
SELECT e.id, e.session_id FROM queue_entries e JOIN queue_sessions s ON s.id = e.session_id
WHERE e.user_id = sqlc.arg(user_id)::int AND e.status = 'active' AND s.status <> 'archived' ORDER BY e.session_id;

-- name: GetViewer :one
-- Усе потрібне для перевірки доступу одним запитом: база може бути в іншому регіоні.
SELECT sqlc.embed(u), (a.telegram_id IS NOT NULL)::boolean AS is_admin, a.role,
       (EXISTS (SELECT 1 FROM bot_state b WHERE b.key = 'maintenance_mode' AND b.value = '1'))::boolean AS maintenance
FROM users u LEFT JOIN admins a ON a.telegram_id = u.telegram_id WHERE u.telegram_id = $1;
