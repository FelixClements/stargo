-- owns: sign_in_starts

-- name: CreateStart :exec
INSERT INTO sign_in_starts (token_hash, purpose, session_hash, nonce, verifier, next, expires_at)
VALUES (@token_hash, @purpose, @session_hash, @nonce, @verifier, @next, @expires_at)
ON CONFLICT (session_hash) DO UPDATE SET token_hash = excluded.token_hash, nonce = excluded.nonce, verifier = excluded.verifier, expires_at = excluded.expires_at;

-- Uses it up, whatever happens next.
-- name: TakeStart :one
DELETE FROM sign_in_starts WHERE token_hash = @token_hash AND expires_at > @now RETURNING *;

-- Skips what somebody else is using, so it never waits and cannot be part of a deadlock.
-- name: DeleteExpiredStarts :exec
DELETE FROM sign_in_starts WHERE token_hash IN (
    SELECT old.token_hash FROM sign_in_starts AS old WHERE old.expires_at <= @now FOR UPDATE SKIP LOCKED
);
