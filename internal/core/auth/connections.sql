-- owns: waiting_identities, notices

-- name: SaveWaitingIdentity :exec
INSERT INTO waiting_identities (session_hash, issuer, subject, email, email_verified, is_admin, shown_as, expires_at)
VALUES (@session_hash, @issuer, @subject, @email, @email_verified, @is_admin, @shown_as, @expires_at)
ON CONFLICT (session_hash) DO UPDATE SET issuer = excluded.issuer, subject = excluded.subject, email = excluded.email,
    email_verified = excluded.email_verified, is_admin = excluded.is_admin, shown_as = excluded.shown_as, expires_at = excluded.expires_at;

-- name: GetWaitingIdentity :one
SELECT shown_as FROM waiting_identities WHERE session_hash = @session_hash AND expires_at > @now;

-- name: TakeWaitingIdentity :one
DELETE FROM waiting_identities WHERE session_hash = @session_hash AND expires_at > @now RETURNING *;

-- Skips what somebody else is using, so it never waits and cannot be part of a deadlock.
-- name: DeleteExpiredWaitingIdentities :exec
DELETE FROM waiting_identities WHERE session_hash IN (
    SELECT old.session_hash FROM waiting_identities AS old WHERE old.expires_at <= @now FOR UPDATE SKIP LOCKED
);

-- name: CreateNotice :exec
INSERT INTO notices (id, email, about, user_id, created_at) VALUES (@id, @email, @about, @user_id, @now);

-- name: GetNotice :one
SELECT * FROM notices WHERE id = @id;

-- name: DeleteNotice :exec
DELETE FROM notices WHERE id = @id;

-- name: DeleteOldNotices :exec
DELETE FROM notices WHERE id IN (SELECT old.id FROM notices AS old WHERE old.created_at <= @before FOR UPDATE SKIP LOCKED);
