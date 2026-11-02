-- +goose Up
ALTER TABLE listing_notifications ADD COLUMN kind TEXT NOT NULL DEFAULT 'listing' CHECK (kind IN ('listing', 'acceptance'));
ALTER TABLE listing_notifications ADD COLUMN source_message_id UUID REFERENCES source_messages(id) ON DELETE CASCADE;
ALTER TABLE listing_notifications ADD COLUMN acceptance_status TEXT NOT NULL DEFAULT '';
ALTER TABLE listing_notifications ADD COLUMN acceptance_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE listing_notifications ALTER COLUMN listing_id DROP NOT NULL;
ALTER TABLE listing_notifications DROP CONSTRAINT listing_notifications_url_check;
ALTER TABLE listing_notifications DROP CONSTRAINT listing_notifications_user_id_url_key;
ALTER TABLE listing_notifications ADD CONSTRAINT listing_notifications_kind_fields_check
    CHECK ((kind = 'listing' AND listing_id IS NOT NULL AND url <> '' AND source_message_id IS NULL)
        OR (kind = 'acceptance' AND source_message_id IS NOT NULL));
CREATE UNIQUE INDEX listing_notifications_listing_url_idx ON listing_notifications (user_id, url) WHERE kind = 'listing';
CREATE UNIQUE INDEX listing_notifications_acceptance_idx ON listing_notifications (user_id, source_message_id) WHERE kind = 'acceptance';

-- +goose Down
DELETE FROM listing_notifications WHERE kind = 'acceptance';
DROP INDEX listing_notifications_acceptance_idx;
DROP INDEX listing_notifications_listing_url_idx;
ALTER TABLE listing_notifications DROP CONSTRAINT listing_notifications_kind_fields_check;
ALTER TABLE listing_notifications ADD CONSTRAINT listing_notifications_user_id_url_key UNIQUE (user_id, url);
ALTER TABLE listing_notifications ADD CONSTRAINT listing_notifications_url_check CHECK (url <> '');
ALTER TABLE listing_notifications ALTER COLUMN listing_id SET NOT NULL;
ALTER TABLE listing_notifications DROP COLUMN acceptance_reason;
ALTER TABLE listing_notifications DROP COLUMN acceptance_status;
ALTER TABLE listing_notifications DROP COLUMN source_message_id;
ALTER TABLE listing_notifications DROP COLUMN kind;
