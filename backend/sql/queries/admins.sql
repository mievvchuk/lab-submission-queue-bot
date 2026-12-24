-- name: IsAdmin :one
SELECT EXISTS (SELECT 1 FROM admins WHERE telegram_id = $1);

-- name: ListAdmins :many
SELECT a.telegram_id, a.role, u.full_name FROM admins a
LEFT JOIN users u ON u.telegram_id = a.telegram_id ORDER BY a.id;

-- name: GetAdminRole :one
SELECT role FROM admins WHERE telegram_id = $1;

-- name: InsertAdmin :execrows
INSERT INTO admins (telegram_id, added_by) VALUES (sqlc.arg(telegram_id), sqlc.narg(added_by))
ON CONFLICT (telegram_id) DO NOTHING;

-- name: InsertInitialAdmins :exec
INSERT INTO admins (telegram_id)
SELECT unnest(sqlc.arg(telegram_ids)::bigint[]) WHERE NOT EXISTS (SELECT 1 FROM admins)
ON CONFLICT (telegram_id) DO NOTHING;

-- name: DeleteAdmin :execrows
DELETE FROM admins WHERE telegram_id = $1;

-- name: SetAdminRole :execrows
UPDATE admins SET role = sqlc.narg(role) WHERE telegram_id = sqlc.arg(telegram_id);

-- name: UnblockOwner :execrows
UPDATE users SET is_blocked = FALSE, banned_until = NULL WHERE telegram_id = $1 AND is_blocked;

-- name: LogAction :exec
INSERT INTO admin_log (admin_telegram_id, action, details) VALUES ($1, $2, $3);

-- name: ListAdminLog :many
SELECT * FROM admin_log ORDER BY id DESC LIMIT $1;

-- name: GetState :one
SELECT value FROM bot_state WHERE key = $1;

-- name: SetState :exec
INSERT INTO bot_state (key, value) VALUES ($1, $2)
ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP;

-- name: ClaimState :execrows
-- Перший, хто записав значення, виконує роботу; повторна спроба нічого не змінює.
INSERT INTO bot_state (key, value) VALUES ($1, $2)
ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP
WHERE bot_state.value <> excluded.value;

-- name: ListStates :many
SELECT key, value FROM bot_state WHERE starts_with(key, sqlc.arg(prefix)::text) ORDER BY key;

-- name: DeleteOldStates :exec
DELETE FROM bot_state WHERE starts_with(key, sqlc.arg(prefix)::text) AND updated_at < now() - interval '7 days';

-- name: DeleteState :execrows
DELETE FROM bot_state WHERE key = $1;
