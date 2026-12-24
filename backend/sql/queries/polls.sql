-- name: InsertPoll :one
INSERT INTO polls (question, options_json, is_anonymous, allows_multiple, target, created_by, closes_at)
VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id;

-- name: ListPolls :many
SELECT * FROM polls ORDER BY (status = 'active') DESC, id DESC LIMIT $1;

-- name: GetPoll :one
SELECT * FROM polls WHERE id = $1;

-- name: LockPoll :one
SELECT * FROM polls WHERE id = $1 FOR UPDATE;

-- name: ListActivePolls :many
SELECT * FROM polls WHERE status = 'active' ORDER BY id;

-- name: ClosePoll :exec
UPDATE polls SET status = 'closed', closed_at = CURRENT_TIMESTAMP WHERE id = $1;

-- name: ListVotes :many
-- Ім'я беремо зі списку групи: студент міг його змінити після голосування.
SELECT DISTINCT v.poll_id, v.voter_telegram_id, v.option_index, COALESCE(u.full_name, v.voter_name)::text AS name
FROM poll_votes v LEFT JOIN users u ON u.telegram_id = v.voter_telegram_id
WHERE v.poll_id = ANY(sqlc.arg(polls)::int[]) ORDER BY v.poll_id, v.option_index, name;

-- name: DeleteVotes :exec
-- option_index NULL прибирає всі голоси студента.
DELETE FROM poll_votes WHERE poll_id = $1 AND voter_telegram_id = $2 AND option_index = COALESCE(sqlc.narg(option_index), option_index);

-- name: InsertVote :exec
INSERT INTO poll_votes (poll_id, voter_telegram_id, voter_name, option_index) VALUES ($1, $2, $3, $4);

-- name: ListPollCounts :many
-- Підсумки анонімних опитувань попередньої версії в чаті групи: окремих голосів там немає.
SELECT poll_id, options_counts_json::text AS counts FROM poll_instances
WHERE options_counts_json IS NOT NULL AND poll_id = ANY(sqlc.arg(polls)::int[]);
