-- +goose Up
ALTER TABLE listings ADD COLUMN district TEXT NOT NULL DEFAULT '';
ALTER TABLE listings ADD COLUMN matched_parse_at TIMESTAMPTZ;
ALTER TABLE filters ADD COLUMN notification_language TEXT NOT NULL DEFAULT 'en'
    CHECK (notification_language IN ('en', 'ru', 'de'));

CREATE TABLE listing_notifications (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    listing_id UUID NOT NULL REFERENCES listings(id) ON DELETE CASCADE,
    telegram_id TEXT NOT NULL CHECK (telegram_id <> ''),
    url TEXT NOT NULL CHECK (url <> ''),
    filter_snapshot JSONB NOT NULL,
    text TEXT NOT NULL CHECK (btrim(text) <> ''),
    created_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    status TEXT NOT NULL CHECK (status = 'pending'),
    UNIQUE (user_id, url),
    CHECK (expires_at >= created_at)
);

CREATE INDEX listing_notifications_pending_idx ON listing_notifications (expires_at, created_at);

-- +goose Down
DROP TABLE listing_notifications;
ALTER TABLE filters DROP COLUMN notification_language;
ALTER TABLE listings DROP COLUMN matched_parse_at;
ALTER TABLE listings DROP COLUMN district;
