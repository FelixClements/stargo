-- owns: passwords, email_links

-- name: GetPassword :one
SELECT user_id, hash FROM passwords WHERE email = @email;

-- Fails when the password changed in the meantime, and lets a change wait for this sign-in.
-- name: KeepPassword :one
SELECT user_id FROM passwords WHERE user_id = @user_id AND hash = @hash FOR SHARE;

-- name: CreatePassword :execrows
INSERT INTO passwords (user_id, email, hash, changed_at) VALUES (@user_id, @email, @hash, @now)
ON CONFLICT (email) DO NOTHING;

-- name: ChangePassword :one
UPDATE passwords SET hash = @hash, changed_at = @now WHERE email = @email RETURNING user_id;

-- name: CreateEmailLink :exec
INSERT INTO email_links (id, email, purpose, token_hash, expires_at) VALUES (@id, @email, @purpose, @token_hash, @expires_at);

-- name: SetEmailLinkToken :one
UPDATE email_links SET token_hash = @token_hash WHERE id = @id AND expires_at > @now RETURNING email, purpose;

-- name: GetEmailLink :one
SELECT email, purpose FROM email_links WHERE token_hash = @token_hash AND expires_at > @now;

-- name: UseEmailLink :one
DELETE FROM email_links WHERE token_hash = @token_hash AND expires_at > @now RETURNING purpose;

-- name: DeleteEmailLinks :exec
DELETE FROM email_links WHERE email = @email;

-- Skips what somebody else is using, so it never waits and cannot be part of a deadlock.
-- name: DeleteExpiredEmailLinks :exec
DELETE FROM email_links WHERE id IN (SELECT old.id FROM email_links AS old WHERE old.expires_at <= @now FOR UPDATE SKIP LOCKED);
