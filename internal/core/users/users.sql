-- owns: users, identities, administrators

-- name: CreateUser :exec
INSERT INTO users (id, email, name, signs_in_with, created_at, updated_at) VALUES (@id, @email, @name, @signs_in_with, @now, @now);

-- name: GetUser :one
SELECT * FROM users WHERE id = @id;

-- For the commands on the server. The address of a contact is found only when it is exactly the same.
-- name: FindUsersByEmail :many
SELECT * FROM users WHERE users.email = @typed
    OR id IN (SELECT user_id FROM passwords WHERE passwords.email = @email)
    OR id IN (SELECT user_id FROM identities WHERE identities.email = @email)
ORDER BY created_at LIMIT 10;

-- name: LockText :exec
SELECT pg_advisory_xact_lock(hashtextextended(@text, 0));

-- name: GetOwnerOfIdentity :one
SELECT user_id, email FROM identities WHERE issuer = @issuer AND subject = @subject;

-- name: UpdateIdentity :exec
UPDATE identities SET email = @email, email_verified = @email_verified, is_admin = @is_admin WHERE user_id = @user_id;

-- name: CreateIdentity :exec
INSERT INTO identities (issuer, subject, user_id, email, email_verified, is_admin)
VALUES (@issuer, @subject, @user_id, @email, @email_verified, @is_admin);

-- The provider decides about the name and address.
-- name: UpdateUserFromIdentity :exec
UPDATE users SET email = @email, name = @name, updated_at = @now WHERE id = @id;

-- name: GetRights :one
SELECT EXISTS (SELECT FROM administrators WHERE administrators.user_id = @user_id) AS of_app,
    (@admin_by_sso::boolean AND EXISTS (SELECT FROM identities WHERE identities.user_id = @user_id AND issuer = @issuer AND is_admin))::boolean AS of_sso;

-- Only somebody who is not blocked and can sign in.
-- name: HasOtherAdministrator :one
SELECT EXISTS (
    SELECT FROM users LEFT JOIN identities ON identities.user_id = users.id AND identities.issuer = @issuer
    WHERE users.id <> @user_id AND blocked_at IS NULL
        AND (users.signs_in_with = 'password' AND @by_password::boolean OR identities.user_id IS NOT NULL)
        AND (EXISTS (SELECT FROM administrators WHERE administrators.user_id = users.id)
            OR identities.is_admin AND @admin_by_sso::boolean AND NOT @only_of_app::boolean)
);

-- name: AddAdministrator :exec
INSERT INTO administrators (user_id, created_at) VALUES (@user_id, @now) ON CONFLICT DO NOTHING;

-- name: RemoveAdministrator :exec
DELETE FROM administrators WHERE user_id = @user_id;

-- Until the provider says it again.
-- name: ForgetAdminBySSO :exec
UPDATE identities SET is_admin = false WHERE user_id = @user_id;

-- The users to whom an address belongs. A provider that says nothing about the address is enough for
-- an invitation, because its secret was also sent to that address. For more rights it is not.
-- name: UsersWithAddress :many
SELECT user_id FROM passwords WHERE passwords.email = @email
UNION SELECT user_id FROM identities
WHERE identities.email = @email AND (email_verified OR email_verified IS NULL AND NOT @surely::boolean);

-- Whether somebody has a password with this address, whether that account is blocked, and whether any
-- account with this address is.
-- name: GetUseOfAddress :one
SELECT EXISTS (SELECT FROM passwords WHERE passwords.email = @email) AS has_password,
    EXISTS (SELECT FROM passwords JOIN users ON users.id = user_id WHERE passwords.email = @email AND blocked_at IS NOT NULL) AS is_password_blocked, EXISTS (
    SELECT FROM users WHERE blocked_at IS NOT NULL
        AND (id IN (SELECT user_id FROM passwords WHERE passwords.email = @email)
            OR id IN (SELECT user_id FROM identities WHERE identities.email = @email AND email_verified IS DISTINCT FROM false))
) AS is_blocked;

-- The address with which others can find this account. Empty when the one of the provider has a strange form.
-- name: GetAddressOf :one
SELECT coalesce((SELECT passwords.email FROM passwords WHERE passwords.user_id = @user_id),
    (SELECT identities.email FROM identities WHERE identities.user_id = @user_id), '')::text AS address;

-- After waiting, Postgres looks at the record again, so this is true as soon as the block is saved.
-- name: HoldUser :one
SELECT (blocked_at IS NOT NULL)::boolean AS is_blocked FROM users WHERE id = @id FOR SHARE;

-- name: HoldUserForChange :one
SELECT (blocked_at IS NOT NULL)::boolean AS is_blocked FROM users WHERE id = @id FOR NO KEY UPDATE;

-- name: BlockUser :one
UPDATE users SET blocked_at = coalesce(blocked_at, @now) WHERE id = @id RETURNING id;

-- name: UnblockUser :one
UPDATE users SET blocked_at = NULL WHERE id = @id RETURNING id;

-- name: RenameUser :exec
UPDATE users SET name = @name, updated_at = @now WHERE id = @id;

-- name: SetUserEmail :exec
UPDATE users SET email = @email, updated_at = @now WHERE id = @id;

-- name: DeleteUser :exec
DELETE FROM users WHERE id = @id;

-- name: ListUsers :many
SELECT sqlc.embed(users), (EXISTS (SELECT FROM administrators WHERE administrators.user_id = users.id)
    OR @admin_by_sso::boolean AND EXISTS (SELECT FROM identities WHERE identities.user_id = users.id AND issuer = @issuer AND is_admin))::boolean AS is_admin FROM users
WHERE strpos(lower(users.name), lower(@search::text)) > 0 OR strpos(lower(users.email), lower(@search::text)) > 0 OR users.id::text = lower(@search::text)
ORDER BY lower(users.name), users.id
LIMIT @max_rows OFFSET @skip_rows;

-- name: CountUsers :one
SELECT count(*) FROM users
WHERE strpos(lower(name), lower(@search::text)) > 0 OR strpos(lower(email), lower(@search::text)) > 0 OR id::text = lower(@search::text);

-- name: DescribeUser :one
SELECT users.*, (SELECT count(*) FROM sessions WHERE sessions.user_id = users.id AND expires_at > now())::integer AS sessions
FROM users WHERE users.id = @id;
