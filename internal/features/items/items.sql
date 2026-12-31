-- owns: items

-- name: CreateItem :one
INSERT INTO items (id, owner_id, name, note, version, created_at, updated_at)
VALUES (@id, @owner_id, @name, @note, 1, @now, @now)
RETURNING *;

-- name: ListItems :many
SELECT * FROM items
WHERE owner_id = @owner_id
  AND (created_at, id) < (@before_created_at::timestamptz, @before_id::uuid)
ORDER BY created_at DESC, id DESC
LIMIT @max_rows;

-- name: GetItem :one
SELECT * FROM items WHERE id = @id AND owner_id = @owner_id;

-- name: UpdateItem :one
UPDATE items
SET name = @name, note = @note, version = version + 1, updated_at = @now
WHERE id = @id AND owner_id = @owner_id AND version = @version
RETURNING *;

-- name: DeleteItem :execrows
DELETE FROM items WHERE id = @id AND owner_id = @owner_id;

-- A sortable table: one CASE per column and direction. The id at the end keeps
-- the order stable when values are equal.
-- name: ListAllItems :many
-- for administrators
SELECT sqlc.embed(items), users.email AS owner_email FROM items
JOIN users ON users.id = items.owner_id
ORDER BY
  CASE WHEN @sort::text = 'name' AND NOT @descending::boolean THEN lower(items.name) END ASC,
  CASE WHEN @sort::text = 'name' AND @descending::boolean THEN lower(items.name) END DESC,
  CASE WHEN @sort::text = 'owner' AND NOT @descending::boolean THEN lower(users.email) END ASC,
  CASE WHEN @sort::text = 'owner' AND @descending::boolean THEN lower(users.email) END DESC,
  CASE WHEN @sort::text = 'createdAt' AND NOT @descending::boolean THEN items.created_at END ASC,
  CASE WHEN @sort::text = 'createdAt' AND @descending::boolean THEN items.created_at END DESC,
  items.id
LIMIT @max_rows OFFSET @skip_rows;

-- name: CountAllItems :one
-- for administrators
SELECT count(*) FROM items;
