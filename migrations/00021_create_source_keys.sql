-- +goose Up
-- Web sources have no Telegram account and use account ID 0.
ALTER TABLE source_cursors DROP CONSTRAINT source_cursors_account_id_check,
    ADD CONSTRAINT source_cursors_account_id_check CHECK (account_id >= 0);
ALTER TABLE source_messages DROP CONSTRAINT source_messages_account_id_check,
    ADD CONSTRAINT source_messages_account_id_check CHECK (account_id >= 0);
ALTER TABLE source_messages ADD COLUMN external_key TEXT CHECK (external_key <> '');

CREATE TABLE source_keys (
    id UUID PRIMARY KEY,
    account_id BIGINT NOT NULL CHECK (account_id >= 0),
    source TEXT NOT NULL CHECK (source <> ''),
    external_key TEXT NOT NULL CHECK (external_key <> ''),
    first_seen_at TIMESTAMPTZ NOT NULL,
    last_seen_at TIMESTAMPTZ NOT NULL CHECK (last_seen_at >= first_seen_at),
    UNIQUE (account_id, source, external_key)
);

COMMENT ON TABLE source_keys IS 'Offer keys that a web source has already delivered. No offer data.';

-- +goose Down
-- Rollback fails while web source messages or cursors with account ID 0 exist.
DROP TABLE source_keys;
ALTER TABLE source_messages DROP COLUMN external_key;
ALTER TABLE source_messages DROP CONSTRAINT source_messages_account_id_check,
    ADD CONSTRAINT source_messages_account_id_check CHECK (account_id > 0);
ALTER TABLE source_cursors DROP CONSTRAINT source_cursors_account_id_check,
    ADD CONSTRAINT source_cursors_account_id_check CHECK (account_id > 0);
