-- owns: sessions

-- name: CreateSession :exec
-- all users: part of signing in, for the user itself
INSERT INTO sessions (token_hash, user_id, created_at, expires_at)
VALUES (@token_hash, @user_id, @created_at, @expires_at);

-- name: GetSessionUser :one
-- all users: the secret in the cookie decides whose session it is
SELECT users.* FROM sessions
JOIN users ON users.id = sessions.user_id
WHERE sessions.token_hash = @token_hash AND sessions.expires_at > @now;

-- name: DeleteSession :exec
-- all users: the secret in the cookie decides whose session it is
DELETE FROM sessions WHERE token_hash = @token_hash;

-- name: DeleteUserSessions :execrows
-- all users: only the command line tool for administrators uses it
DELETE FROM sessions WHERE user_id = @user_id;

-- name: DeleteExpiredSessions :execrows
-- all users: the cleanup job deletes sessions that no longer work
DELETE FROM sessions WHERE expires_at <= @now;
