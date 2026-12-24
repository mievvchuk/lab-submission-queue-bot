-- name: SaveSession :exec
INSERT INTO browser_sessions (token_hash, uid, csrf, expires) VALUES ($1, $2, $3, $4);

-- name: GetBrowserSession :one
SELECT * FROM browser_sessions WHERE token_hash = $1 AND expires > sqlc.arg(now)::bigint;

-- name: DeleteBrowserSession :exec
DELETE FROM browser_sessions WHERE token_hash = $1;

-- name: DeleteUserSessions :exec
DELETE FROM browser_sessions WHERE uid = $1;

-- name: DeleteExpiredSessions :exec
DELETE FROM browser_sessions WHERE expires <= sqlc.arg(now)::bigint;

-- name: ClaimUpdate :execrows
INSERT INTO telegram_updates (update_id) VALUES ($1) ON CONFLICT DO NOTHING;

-- name: DeleteOldUpdates :exec
DELETE FROM telegram_updates WHERE received_at < sqlc.arg(before);

-- name: GetDialog :one
SELECT step, data FROM bot_dialogs WHERE telegram_id = $1;

-- name: SaveDialog :exec
INSERT INTO bot_dialogs (telegram_id, step, data) VALUES ($1, $2, $3)
ON CONFLICT (telegram_id) DO UPDATE SET step = excluded.step, data = excluded.data, updated_at = now();

-- name: DeleteDialog :exec
DELETE FROM bot_dialogs WHERE telegram_id = $1;

-- name: QueueNotification :exec
INSERT INTO notifications (telegram_id, dedupe_key, body, buttons) VALUES ($1, $2, $3, $4) ON CONFLICT (dedupe_key) DO NOTHING;

-- name: ClaimNotifications :many
-- Відкладення send_after повертає повідомлення в роботу, якщо процес зупинився під час надсилання.
-- Повідомлення, які пролежали пів доби (наприклад, бота було вимкнено), уже нікому не потрібні.
UPDATE notifications SET attempts = attempts + 1, send_after = now() + interval '2 minutes'
WHERE id IN (SELECT n.id FROM notifications n WHERE n.status = 'pending' AND n.send_after <= now()
             AND n.created_at > now() - interval '12 hours'
             ORDER BY n.id LIMIT $1 FOR UPDATE SKIP LOCKED) RETURNING *;

-- name: FinishNotification :exec
UPDATE notifications SET status = $2, sent_at = CASE WHEN $2 = 'sent' THEN now() END WHERE id = $1;

-- name: DelayNotification :exec
UPDATE notifications SET send_after = $2 WHERE id = $1;

-- name: DeleteOldNotifications :exec
DELETE FROM notifications WHERE status <> 'pending' AND created_at < sqlc.arg(before);
