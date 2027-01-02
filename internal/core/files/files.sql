-- owns: files

-- name: SaveFile :one
INSERT INTO files (id, name, type, size, created_at) VALUES (@id, @name, @type, @size, @now) RETURNING *;

-- name: SizeOfFiles :one
SELECT coalesce(sum(size), 0)::bigint FROM files;

-- name: FilesInUse :many
SELECT id FROM files WHERE id = ANY (@ids::uuid[]);
