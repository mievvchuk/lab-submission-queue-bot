-- name: InsertBug :one
INSERT INTO bug_reports (user_telegram_id, user_name, text, photo_file_id) VALUES ($1, $2, $3, $4) RETURNING *;

-- name: ListBugs :many
SELECT * FROM bug_reports WHERE status = 'open' ORDER BY id DESC LIMIT 50;

-- name: GetBugPhoto :one
SELECT photo_file_id FROM bug_reports WHERE id = $1;

-- name: ResolveBug :one
UPDATE bug_reports SET status = 'resolved', admin_reply = sqlc.narg(reply) WHERE id = sqlc.arg(id) AND status = 'open' RETURNING *;

-- name: CountRecentBugs :one
SELECT count(*) FROM bug_reports WHERE user_telegram_id = $1 AND created_at > now() - interval '1 hour';
