-- owns: notices

-- name: CreateNotice :exec
INSERT INTO notices (id, email, about, user_id, created_at) VALUES (@id, @email, @about, @user_id, @now);

-- name: GetNotice :one
SELECT * FROM notices WHERE id = @id;

-- name: DeleteNotice :exec
DELETE FROM notices WHERE id = @id;

-- name: DeleteOldNotices :exec
DELETE FROM notices WHERE id IN (SELECT old.id FROM notices AS old WHERE old.created_at <= @before FOR UPDATE SKIP LOCKED);
