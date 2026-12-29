-- owns: users

-- name: UpsertUser :one
INSERT INTO users (id, issuer, subject, email, name, is_admin, created_at, updated_at)
VALUES (@id, @issuer, @subject, @email, @name, @is_admin, @now, @now)
ON CONFLICT (issuer, subject) DO UPDATE
SET email = excluded.email, name = excluded.name, is_admin = excluded.is_admin, updated_at = excluded.updated_at
RETURNING *;

-- name: GetUser :one
SELECT * FROM users WHERE id = @id;

-- name: FindUsersByEmail :many
SELECT * FROM users WHERE lower(email) = lower(@email) ORDER BY created_at LIMIT 10;
