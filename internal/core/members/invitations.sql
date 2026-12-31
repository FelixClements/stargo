-- owns: invitations

-- A new invitation for the same address replaces the earlier one.
-- name: SaveInvitation :exec
INSERT INTO invitations (id, team_id, email, role, invited_by, token_hash, created_at, expires_at)
VALUES (@id, @team_id, @email, @role, @invited_by, NULL, @now, @expires_at)
ON CONFLICT (team_id, email) DO UPDATE SET id = excluded.id, role = excluded.role, invited_by = excluded.invited_by,
    token_hash = NULL, created_at = excluded.created_at, expires_at = excluded.expires_at;

-- name: ListInvitations :many
SELECT invitations.id, invitations.email, invitations.role, invitations.expires_at, users.name AS invited_by FROM invitations
JOIN users ON users.id = invitations.invited_by
WHERE invitations.team_id = @team_id AND expires_at > @now
ORDER BY invitations.email;

-- name: GetInvitationRole :one
SELECT role FROM invitations WHERE team_id = @team_id AND id = @id;

-- name: GetInvitationRoleByEmail :one
SELECT role FROM invitations WHERE team_id = @team_id AND email = @email AND expires_at > @now;

-- name: DeleteInvitation :exec
DELETE FROM invitations WHERE team_id = @team_id AND id = @id;

-- name: DeleteInvitationsOf :exec
DELETE FROM invitations WHERE team_id = @team_id AND invited_by = @invited_by AND NOT role = ANY (@allowed_roles::text[]);

-- name: DeleteInvitationsFrom :exec
DELETE FROM invitations WHERE invited_by = @invited_by;

-- name: DeleteInvitationsFor :exec
DELETE FROM invitations WHERE email = @email;

-- name: SetInvitationToken :one
UPDATE invitations SET token_hash = @token_hash WHERE id = @id AND expires_at > @now RETURNING email;

-- name: GetInvitation :one
SELECT invitations.team_id, invitations.email, invitations.role, teams.name AS team, users.name AS invited_by FROM invitations
JOIN teams ON teams.id = invitations.team_id
JOIN users ON users.id = invitations.invited_by
WHERE token_hash = @token_hash AND expires_at > @now;

-- name: UseInvitation :one
DELETE FROM invitations WHERE token_hash = @token_hash AND expires_at > @now RETURNING role;

-- Skips what somebody else is using, so it never waits and cannot be part of a deadlock.
-- name: DeleteExpiredInvitations :exec
DELETE FROM invitations WHERE id IN (SELECT old.id FROM invitations AS old WHERE old.expires_at <= @now FOR UPDATE SKIP LOCKED);
