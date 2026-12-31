-- owns: sessions

-- name: CreateSession :exec
INSERT INTO sessions (token_hash, user_id, created_at, seen_at, expires_at)
VALUES (@token_hash, @user_id, @now, @now, @expires_at);

-- name: GetSession :one
SELECT user_id, seen_at FROM sessions
WHERE token_hash = @token_hash AND expires_at > @now AND seen_at > @used_after;

-- name: SeeSession :exec
UPDATE sessions SET seen_at = @now WHERE token_hash = @token_hash;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = @token_hash;

-- name: DeleteUserSessions :execrows
DELETE FROM sessions WHERE user_id = @user_id;

-- Skips what somebody else is using, so it never waits and cannot be part of a deadlock.
-- name: DeleteExpiredSessions :execrows
DELETE FROM sessions WHERE token_hash IN (
    SELECT old.token_hash FROM sessions AS old WHERE old.expires_at <= @now OR old.seen_at <= @used_after FOR UPDATE SKIP LOCKED
);
