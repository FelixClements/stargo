-- owns: [[.Table]]

-- name: Create[[.Type]] :one
INSERT INTO [[.Table]] (id, owner_id, name, version, created_at, updated_at)
VALUES (@id, @owner_id, @name, 1, @now, @now)
RETURNING *;

-- name: List[[.Types]] :many
SELECT * FROM [[.Table]]
WHERE owner_id = @owner_id
  AND (created_at, id) < (@before_created_at::timestamptz, @before_id::uuid)
ORDER BY created_at DESC, id DESC
LIMIT @max_rows;

-- name: Get[[.Type]] :one
SELECT * FROM [[.Table]] WHERE id = @id AND owner_id = @owner_id;

-- name: Update[[.Type]] :one
UPDATE [[.Table]]
SET name = @name, version = version + 1, updated_at = @now
WHERE id = @id AND owner_id = @owner_id AND version = @version
RETURNING *;

-- name: Delete[[.Type]] :execrows
DELETE FROM [[.Table]] WHERE id = @id AND owner_id = @owner_id;
