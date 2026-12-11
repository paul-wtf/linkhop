-- name: GetShortIDBySource :one
SELECT short_id FROM conversions
WHERE source_service = @source_service AND source_type = @source_type AND source_id = @source_id;

-- name: UpsertConversion :one
-- DO UPDATE instead of DO NOTHING so that RETURNING also yields the row a concurrent request inserted.
INSERT INTO conversions (short_id, source_url, source_service, source_type, source_id)
VALUES (@short_id, @source_url, @source_service, @source_type, @source_id)
ON CONFLICT ON CONSTRAINT uq_conversion_source
DO UPDATE SET source_service = EXCLUDED.source_service
RETURNING short_id;

-- name: LookupConversion :one
UPDATE conversions SET access_count = access_count + 1, last_access_at = now()
WHERE short_id = @short_id
RETURNING *;

-- name: PeekConversion :one
SELECT * FROM conversions WHERE short_id = @short_id;

-- name: CreateAPIKey :one
INSERT INTO api_keys (id, key_prefix, key_hash, note, rate_limit_override)
VALUES (@id, @key_prefix, @key_hash, @note, @rate_limit_override)
RETURNING *;

-- name: GetActiveAPIKeyByPrefix :one
SELECT * FROM api_keys WHERE key_prefix = @key_prefix AND revoked_at IS NULL;

-- name: RevokeAPIKey :execrows
UPDATE api_keys SET revoked_at = now() WHERE id = @id;

-- name: ListAPIKeys :many
SELECT * FROM api_keys ORDER BY created_at;
