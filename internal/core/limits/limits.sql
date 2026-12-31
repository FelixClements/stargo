-- owns: attempts

-- name: CountAttempt :one
INSERT INTO attempts (key, count, resets_at) VALUES (@key, 1, @resets_at)
ON CONFLICT (key) DO UPDATE SET
    count = CASE WHEN attempts.resets_at <= @now THEN 1 ELSE attempts.count + 1 END,
    resets_at = CASE WHEN attempts.resets_at <= @now THEN excluded.resets_at ELSE attempts.resets_at END
RETURNING count, resets_at;

-- name: ForgetAttempts :exec
DELETE FROM attempts WHERE key = @key;

-- name: DeleteOldAttempts :exec
DELETE FROM attempts WHERE resets_at <= @now;
