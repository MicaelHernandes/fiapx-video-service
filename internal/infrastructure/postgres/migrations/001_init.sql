CREATE TABLE IF NOT EXISTS videos (
    id             UUID PRIMARY KEY,
    user_id        TEXT        NOT NULL,
    user_email     TEXT        NOT NULL,
    original_name  TEXT        NOT NULL,
    object_key     TEXT        NOT NULL,
    zip_key        TEXT        NOT NULL DEFAULT '',
    frame_count    INTEGER     NOT NULL DEFAULT 0,
    status         TEXT        NOT NULL CHECK (status IN ('PENDING', 'PROCESSING', 'DONE', 'FAILED')),
    failure_reason TEXT        NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL,
    updated_at     TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_videos_user_created ON videos (user_id, created_at DESC);

CREATE TABLE IF NOT EXISTS outbox (
    id           UUID PRIMARY KEY,
    routing_key  TEXT        NOT NULL,
    payload      JSONB       NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL,
    published_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_outbox_pending ON outbox (created_at) WHERE published_at IS NULL;
