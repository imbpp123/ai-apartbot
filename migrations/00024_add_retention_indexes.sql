-- +goose Up
-- Reading new messages and deleting old ones use these columns.
CREATE INDEX source_messages_sent_at_idx ON source_messages (account_id, source, sent_at);
CREATE INDEX listing_notifications_listing_id_idx ON listing_notifications (listing_id);
CREATE INDEX listing_notifications_source_message_id_idx ON listing_notifications (source_message_id);

-- +goose Down
DROP INDEX listing_notifications_source_message_id_idx;
DROP INDEX listing_notifications_listing_id_idx;
DROP INDEX source_messages_sent_at_idx;
