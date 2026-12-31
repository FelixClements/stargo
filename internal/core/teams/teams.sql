-- owns: teams, team_members

-- name: CreateTeam :exec
INSERT INTO teams (id, name, is_shared, created_at) VALUES (@id, @name, false, @now);

-- name: CreateSharedTeam :exec
INSERT INTO teams (id, name, is_shared, created_at) VALUES (@id, @name, true, @now)
ON CONFLICT DO NOTHING;

-- name: LockSharedTeam :one
SELECT id FROM teams WHERE is_shared FOR UPDATE;

-- name: HasMembers :one
SELECT EXISTS (SELECT FROM team_members WHERE team_id = @team_id);

-- name: AddMember :exec
INSERT INTO team_members (team_id, user_id, role, created_at) VALUES (@team_id, @user_id, @role, @now);

-- name: GetRole :one
SELECT role FROM team_members WHERE team_id = @team_id AND user_id = @user_id;

-- name: ListTeamsOfUser :many
SELECT teams.id, teams.name, team_members.role FROM team_members
JOIN teams ON teams.id = team_members.team_id
WHERE team_members.user_id = @user_id
ORDER BY lower(teams.name), teams.id;

-- name: ListTeamIDs :many
SELECT id FROM teams ORDER BY id;

-- name: LockTeam :one
SELECT id FROM teams WHERE id = @id FOR NO KEY UPDATE;

-- name: RenameTeam :exec
UPDATE teams SET name = @name WHERE id = @id;

-- name: DeleteTeam :execrows
DELETE FROM teams WHERE id = @id AND NOT is_shared;

-- name: ListMembers :many
SELECT users.id, users.name, users.email, team_members.role FROM team_members
JOIN users ON users.id = team_members.user_id
WHERE team_members.team_id = @team_id
ORDER BY lower(users.name), users.id;

-- name: SetRole :exec
UPDATE team_members SET role = @role WHERE team_id = @team_id AND user_id = @user_id;

-- name: RemoveMember :exec
DELETE FROM team_members WHERE team_id = @team_id AND user_id = @user_id;
