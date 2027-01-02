-- owns: passwords, email_links

-- name: GetPassword :one
SELECT user_id, hash FROM passwords WHERE email = @email;

-- Fails when the password changed in the meantime, and lets a change wait for this sign-in.
-- name: KeepPassword :one
SELECT user_id FROM passwords WHERE user_id = @user_id AND hash = @hash FOR SHARE;

-- name: GetPasswordOf :one
SELECT email, hash FROM passwords WHERE user_id = @user_id;

-- name: CreatePassword :exec
INSERT INTO passwords (user_id, email, hash, changed_at) VALUES (@user_id, @email, @hash, @now);

-- name: ChangePassword :one
UPDATE passwords SET hash = @hash, changed_at = @now WHERE email = @email RETURNING user_id;

-- name: SetPassword :exec
UPDATE passwords SET hash = @hash, changed_at = @now WHERE user_id = @user_id;

-- name: SetPasswordAddress :exec
UPDATE passwords SET email = @email WHERE user_id = @user_id;

-- name: CreateEmailLink :exec
INSERT INTO email_links (id, email, purpose, token_hash, expires_at, user_id) VALUES (@id, @email, @purpose, @token_hash, @expires_at, @user_id);

-- Finds nothing when the user who asked for the link is blocked.
-- name: SetEmailLinkToken :one
UPDATE email_links SET token_hash = @token_hash WHERE email_links.id = @id AND expires_at > @now
    AND NOT EXISTS (SELECT FROM users WHERE users.id = email_links.user_id AND blocked_at IS NOT NULL)
RETURNING email, purpose;

-- name: GetEmailLink :one
SELECT email, purpose, user_id FROM email_links WHERE token_hash = @token_hash AND expires_at > @now;

-- name: UseEmailLink :one
DELETE FROM email_links WHERE token_hash = @token_hash AND expires_at > @now RETURNING purpose;

-- name: DeleteEmailLinks :exec
DELETE FROM email_links WHERE email = @email;

-- Those to choose another password, and those to confirm another address.
-- name: DeleteEmailLinksOf :exec
DELETE FROM email_links WHERE email_links.user_id = @user_id OR email IN (SELECT passwords.email FROM passwords WHERE passwords.user_id = @user_id);

-- Skips what somebody else is using, so it never waits and cannot be part of a deadlock.
-- name: DeleteExpiredEmailLinks :exec
DELETE FROM email_links WHERE id IN (SELECT old.id FROM email_links AS old WHERE old.expires_at <= @now FOR UPDATE SKIP LOCKED);
