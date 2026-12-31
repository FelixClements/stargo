-- owns: users

-- name: UpsertUser :one
-- all users: sign-in creates the user itself
INSERT INTO users (id, issuer, subject, email, name, is_admin, created_at, updated_at)
VALUES (@id, @issuer, @subject, @email, @name, @is_admin, @now, @now)
ON CONFLICT (issuer, subject) DO UPDATE
SET email = excluded.email, name = excluded.name, is_admin = excluded.is_admin, updated_at = excluded.updated_at
RETURNING *;

-- name: GetUser :one
-- all users: jobs look up the user for whom they work
SELECT * FROM users WHERE id = @id;

-- name: FindUsersByEmail :many
-- all users: only the command line tool for administrators uses it
SELECT * FROM users WHERE lower(email) = lower(@email) ORDER BY created_at LIMIT 10;
