-- owns: history

-- LEFT JOIN, because Postgres hides people who left the team.
-- name: ListHistory :many
SELECT sqlc.embed(history), users.name AS person FROM history
LEFT JOIN users ON users.id = history.user_id
WHERE (sqlc.narg('record_id')::uuid IS NULL OR record_id = sqlc.narg('record_id')) AND history.id < @before
ORDER BY history.id DESC LIMIT @max_rows;

-- name: ForgetHistory :exec
SELECT forget_history();
