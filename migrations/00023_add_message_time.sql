-- +goose Up
-- Old messages get the time of this migration, so they stay for one more month.
ALTER TABLE messages ADD COLUMN created_at TIMESTAMPTZ NOT NULL DEFAULT now();
CREATE INDEX messages_created_at_idx ON messages (created_at);

-- +goose Down
ALTER TABLE messages DROP COLUMN created_at;
