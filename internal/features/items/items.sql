-- owns: items, item_files

-- name: CreateItem :one
INSERT INTO items (id, name, note, quantity, unit_price_cents, discount_percent, version, created_at, updated_at)
VALUES (@id, @name, @note, @quantity, @unit_price_cents, @discount_percent, 1, @now, @now)
RETURNING *;

-- LEFT JOIN, because Postgres hides authors who left the team.
-- name: GetItem :one
SELECT sqlc.embed(items), users.name AS author_name FROM items
LEFT JOIN users ON users.id = items.created_by
WHERE items.id = @id;

-- One CASE per column and direction. The id at the end keeps the order stable when values
-- are equal.
-- name: ListItems :many
SELECT sqlc.embed(items), users.name AS author_name FROM items
LEFT JOIN users ON users.id = items.created_by
WHERE strpos(lower(items.name), lower(coalesce(sqlc.narg('search')::text, ''))) > 0
ORDER BY
  CASE WHEN @sort::text = 'name' AND NOT @descending::boolean THEN lower(items.name) END ASC,
  CASE WHEN @sort::text = 'name' AND @descending::boolean THEN lower(items.name) END DESC,
  CASE WHEN @sort::text = 'author' AND NOT @descending::boolean THEN lower(users.name) END ASC,
  CASE WHEN @sort::text = 'author' AND @descending::boolean THEN lower(users.name) END DESC,
  CASE WHEN @sort::text = 'createdAt' AND NOT @descending::boolean THEN items.created_at END ASC,
  CASE WHEN @sort::text = 'createdAt' AND @descending::boolean THEN items.created_at END DESC,
  items.id
LIMIT @max_rows OFFSET @skip_rows;

-- name: CountItems :one
SELECT count(*) FROM items WHERE strpos(lower(name), lower(coalesce(sqlc.narg('search')::text, ''))) > 0;

-- name: UpdateItem :execrows
UPDATE items
SET name = @name, note = @note, quantity = @quantity, unit_price_cents = @unit_price_cents,
  discount_percent = @discount_percent, version = version + 1, updated_at = @now
WHERE id = @id AND version = @version;

-- name: DeleteItem :execrows
DELETE FROM items WHERE id = @id;

-- Nothing when somebody else deletes the item at this moment.
-- name: AddItemFile :execrows
INSERT INTO item_files (item_id, file_id) SELECT id, @file_id::uuid FROM items WHERE id = @item_id FOR KEY SHARE;

-- name: ListItemFiles :many
SELECT sqlc.embed(files) FROM item_files JOIN files ON files.id = item_files.file_id
WHERE item_id = @item_id ORDER BY files.id;

-- name: GetItemFile :one
SELECT sqlc.embed(files) FROM item_files JOIN files ON files.id = item_files.file_id
WHERE item_id = @item_id AND file_id = @file_id;

-- name: DeleteItemFile :execrows
DELETE FROM item_files WHERE item_id = @item_id AND file_id = @file_id;
