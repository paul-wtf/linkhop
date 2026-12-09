-- name: GetOrCreateConversion :one
INSERT INTO conversions (short_id, source_url, source_service, source_type, source_id) VALUES ($1, $2, $3, $4, $5) ON CONFLICT ON CONSTRAINT uq_conversion_source DO UPDATE SET source_service = EXCLUDED.source_service RETURNING short_id;

-- name: LookupConversion :one
UPDATE conversions SET access_count = access_count + 1, last_access_at = now() WHERE short_id = @short_id RETURNING *;

-- name: PeekConversion :one
SELECT * FROM conversions WHERE short_id = @short_id;
