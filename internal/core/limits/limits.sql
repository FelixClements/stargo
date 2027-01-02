-- owns: attempts

-- name: CountAttempt :one
INSERT INTO attempts (key, count, resets_at) VALUES (@key, @times, @resets_at)
ON CONFLICT (key) DO UPDATE SET
    count = CASE WHEN attempts.resets_at <= @now THEN excluded.count ELSE attempts.count + excluded.count END,
    resets_at = CASE WHEN attempts.resets_at <= @now THEN excluded.resets_at ELSE attempts.resets_at END
RETURNING count, resets_at;

-- name: ForgetAttempts :exec
DELETE FROM attempts WHERE key = @key;

-- One less, because this attempt succeeded.
-- name: TakeBackAttempt :exec
UPDATE attempts SET count = count - 1 WHERE key = @key AND count > 0;

-- Skips what somebody else is using, so it never waits and cannot be part of a deadlock.
-- name: DeleteOldAttempts :exec
DELETE FROM attempts WHERE key IN (SELECT old.key FROM attempts AS old WHERE old.resets_at <= @now FOR UPDATE SKIP LOCKED);
