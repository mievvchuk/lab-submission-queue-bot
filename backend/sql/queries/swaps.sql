-- name: ExpireSwaps :exec
UPDATE swap_requests SET status = 'expired' WHERE status = 'pending' AND expires_at <= sqlc.arg(now)::text;

-- name: InsertSwap :one
INSERT INTO swap_requests (token, session_id, sender_entry_id, target_entry_id, sender_user_id, target_user_id,
    sender_revision, target_revision, sender_position, target_position, pair_left, pair_right, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
ON CONFLICT (session_id, pair_left, pair_right) WHERE status = 'pending' DO NOTHING RETURNING *;

-- name: GetSwap :one
SELECT * FROM swap_requests WHERE token = $1;

-- name: SetSwapStatus :exec
UPDATE swap_requests SET status = $2 WHERE id = $1;

-- name: CancelSwaps :exec
UPDATE swap_requests SET status = 'cancelled' WHERE session_id = $1 AND status = 'pending';

-- name: ListPendingSwaps :many
SELECT r.token, r.session_id, r.expires_at, r.sender_position, r.target_position,
       sender.full_name AS sender_name, target.full_name AS target_name,
       (sender.telegram_id = sqlc.arg(telegram_id))::bool AS outgoing
FROM swap_requests r
JOIN users sender ON sender.id = r.sender_user_id JOIN users target ON target.id = r.target_user_id
JOIN queue_entries a ON a.id = r.sender_entry_id AND a.status = 'active' AND a.user_id = r.sender_user_id
    AND a.entry_revision = r.sender_revision AND a.position = r.sender_position
JOIN queue_entries b ON b.id = r.target_entry_id AND b.status = 'active' AND b.user_id = r.target_user_id
    AND b.entry_revision = r.target_revision AND b.position = r.target_position
JOIN queue_sessions s ON s.id = r.session_id AND s.status <> 'archived'
WHERE (sender.telegram_id = sqlc.arg(telegram_id) OR target.telegram_id = sqlc.arg(telegram_id))
  AND r.status = 'pending' AND r.expires_at > sqlc.arg(now)::text ORDER BY r.id DESC LIMIT 30;
