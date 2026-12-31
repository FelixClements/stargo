-- owns: users, identities, administrators

-- name: CreateUser :exec
INSERT INTO users (id, email, name, created_at, updated_at) VALUES (@id, @email, @name, @now, @now);

-- name: GetUser :one
SELECT * FROM users WHERE id = @id;

-- name: FindUsersByEmail :many
SELECT * FROM users WHERE lower(email) = lower(@email) ORDER BY created_at LIMIT 10;

-- name: LockText :exec
SELECT pg_advisory_xact_lock(hashtextextended(@text, 0));

-- name: UpdateIdentity :one
UPDATE identities SET email = @email, email_verified = @email_verified, is_admin = @is_admin
WHERE issuer = @issuer AND subject = @subject
RETURNING user_id;

-- name: CreateIdentity :exec
INSERT INTO identities (issuer, subject, user_id, email, email_verified, is_admin)
VALUES (@issuer, @subject, @user_id, @email, @email_verified, @is_admin);

-- The provider decides about the name and address, unless the user also has a password here.
-- name: UpdateUserFromIdentity :exec
UPDATE users SET email = @email, name = @name, updated_at = @now
WHERE id = @id AND NOT EXISTS (SELECT FROM passwords WHERE user_id = users.id);

-- name: IsAdministrator :one
SELECT (EXISTS (SELECT FROM administrators WHERE administrators.user_id = @user_id)
    OR EXISTS (SELECT FROM identities WHERE identities.user_id = @user_id AND is_admin))::boolean;

-- name: AddAdministrator :exec
INSERT INTO administrators (user_id, created_at) VALUES (@user_id, @now) ON CONFLICT DO NOTHING;

-- name: HasAddress :one
SELECT (EXISTS (SELECT FROM passwords WHERE passwords.user_id = @user_id AND passwords.email = @email)
    OR EXISTS (SELECT FROM identities WHERE identities.user_id = @user_id AND lower(identities.email) = @email AND email_verified))::boolean;
