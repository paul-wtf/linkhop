-- +goose Up
-- IF NOT EXISTS: databases set up by the Python backend's Alembic migration already have these tables.
CREATE TABLE IF NOT EXISTS conversions (
    short_id        varchar(12)     PRIMARY KEY,
    source_url      text            NOT NULL,
    source_service  varchar(32)     NOT NULL,
    source_type     varchar(16)     NOT NULL,
    source_id       varchar(128)    NOT NULL,
    created_at      timestamptz     NOT NULL DEFAULT now(),
    access_count    integer         NOT NULL DEFAULT 0,
    last_access_at  timestamptz,
    CONSTRAINT uq_conversion_source UNIQUE (source_service, source_type, source_id)
);

CREATE TABLE IF NOT EXISTS api_keys (
    id                  varchar(36) PRIMARY KEY,
    key_prefix          varchar(12) NOT NULL UNIQUE,
    key_hash            text        NOT NULL,
    note                text,
    created_at          timestamptz NOT NULL DEFAULT now(),
    revoked_at          timestamptz,
    rate_limit_override integer
);

-- No Down section: rolling back would drop tables that may predate goose.
