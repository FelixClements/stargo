-- owns: sessions

-- name: CreateSession :exec
INSERT INTO sessions (token_hash, user_id, created_at, seen_at, expires_at, proven_at, device)
VALUES (@token_hash, @user_id, @now, @now, @expires_at, @proven_at, @device);

-- name: GetSession :one
SELECT sessions.* FROM sessions JOIN users ON users.id = sessions.user_id
WHERE token_hash = @token_hash AND expires_at > @now AND seen_at > @used_after AND blocked_at IS NULL;

-- name: ListSessions :many
SELECT * FROM sessions WHERE user_id = @user_id AND expires_at > @now AND seen_at > @used_after ORDER BY seen_at DESC, id;

-- Keeps it until the end of the transaction.
-- name: HoldSession :one
SELECT id FROM sessions WHERE token_hash = @token_hash FOR KEY SHARE;

-- name: ProveSession :execrows
UPDATE sessions SET proven_at = @proven_at WHERE token_hash = @token_hash AND user_id = @user_id;

-- name: DeleteSessionByID :execrows
DELETE FROM sessions WHERE id = @id AND user_id = @user_id;

-- name: SeeSession :exec
UPDATE sessions SET seen_at = @now WHERE token_hash = @token_hash;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = @token_hash;

-- name: DeleteUserSessions :execrows
DELETE FROM sessions WHERE user_id = @user_id AND token_hash IS DISTINCT FROM sqlc.narg('except')::bytea;

-- Skips what somebody else is using, so it never waits and cannot be part of a deadlock.
-- name: DeleteExpiredSessions :execrows
DELETE FROM sessions WHERE token_hash IN (
    SELECT old.token_hash FROM sessions AS old WHERE old.expires_at <= @now OR old.seen_at <= @used_after FOR UPDATE SKIP LOCKED
);
