-- owns: teams, team_members

-- name: CreateTeam :exec
INSERT INTO teams (id, name, is_shared, created_at) VALUES (@id, @name, false, @now);

-- Makes the shared team, or locks the one that exists.
-- name: SaveSharedTeam :one
INSERT INTO teams (id, name, is_shared, created_at) VALUES (@id, @name, true, @now)
ON CONFLICT (is_shared) WHERE is_shared DO UPDATE SET name = teams.name
RETURNING id;

-- name: HasMembers :one
SELECT EXISTS (SELECT FROM team_members WHERE team_id = @team_id);

-- name: AddMember :exec
INSERT INTO team_members (team_id, user_id, role, created_at) VALUES (@team_id, @user_id, @role, @now);

-- The role of somebody who does something now. Nobody who is blocked has one.
-- name: GetActiveRole :one
SELECT role FROM team_members JOIN users ON users.id = team_members.user_id
WHERE team_id = @team_id AND user_id = @user_id AND blocked_at IS NULL;

-- name: GetRole :one
SELECT role FROM team_members WHERE team_id = @team_id AND user_id = @user_id;

-- name: ListTeamsOfUser :many
SELECT teams.id, teams.name, team_members.role,
    NOT EXISTS (SELECT FROM team_members AS other WHERE other.team_id = teams.id AND other.user_id <> team_members.user_id) AS is_alone,
    NOT EXISTS (SELECT FROM team_members AS other WHERE other.team_id = teams.id AND other.user_id <> team_members.user_id AND other.role = 'owner') AS is_only_owner
FROM team_members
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

-- For the last person in it, also when it is the shared team.
-- name: DeleteTeamOfOne :exec
DELETE FROM teams WHERE id = @id;

-- name: ListOtherTeams :many
SELECT teams.id, teams.name, teams.created_at,
    (SELECT count(*) FROM team_members WHERE team_members.team_id = teams.id)::integer AS people
FROM teams
WHERE NOT is_shared AND strpos(lower(teams.name), lower(@search::text)) > 0
ORDER BY lower(teams.name), teams.id
LIMIT @max_rows OFFSET @skip_rows;

-- name: CountOtherTeams :one
SELECT count(*) FROM teams WHERE NOT is_shared AND strpos(lower(name), lower(@search::text)) > 0;

-- name: ListMembers :many
SELECT users.id, users.name, users.email, team_members.role FROM team_members
JOIN users ON users.id = team_members.user_id
WHERE team_members.team_id = @team_id
ORDER BY lower(users.name), users.id;

-- name: SetRole :exec
UPDATE team_members SET role = @role WHERE team_id = @team_id AND user_id = @user_id;

-- name: RemoveMember :exec
DELETE FROM team_members WHERE team_id = @team_id AND user_id = @user_id;
