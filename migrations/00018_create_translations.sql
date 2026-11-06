-- +goose Up
CREATE TABLE translations (
    id UUID PRIMARY KEY,
    language TEXT NOT NULL CHECK (length(language) <= 63 AND language ~ '^[a-z]{2,3}(-[a-z0-9]{2,8})*$'),
    version TEXT NOT NULL CHECK (btrim(version) <> ''),
    texts JSONB NOT NULL CHECK (jsonb_typeof(texts) = 'object'),
    UNIQUE (language, version)
);
ALTER TABLE filters DROP CONSTRAINT filters_notification_language_check;
ALTER TABLE filters ADD CONSTRAINT filters_notification_language_check
    CHECK (length(notification_language) <= 63 AND notification_language ~ '^[a-z]{2,3}(-[a-z0-9]{2,8})*$');

-- +goose Down
UPDATE filters SET notification_language = 'en' WHERE notification_language NOT IN ('en', 'ru', 'de');
ALTER TABLE filters DROP CONSTRAINT filters_notification_language_check;
ALTER TABLE filters ADD CONSTRAINT filters_notification_language_check CHECK (notification_language IN ('en', 'ru', 'de'));
DROP TABLE translations;
