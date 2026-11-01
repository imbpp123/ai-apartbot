-- +goose Up
CREATE TABLE source_cursors (
    account_id BIGINT NOT NULL CHECK (account_id > 0),
    source TEXT NOT NULL CHECK (source <> ''),
    message_id INTEGER NOT NULL CHECK (message_id >= 0),
    PRIMARY KEY (account_id, source)
);

CREATE TABLE source_messages (
    account_id BIGINT NOT NULL CHECK (account_id > 0),
    source TEXT NOT NULL CHECK (source <> ''),
    message_id INTEGER NOT NULL CHECK (message_id > 0),
    sent_at TIMESTAMPTZ NOT NULL,
    text TEXT NOT NULL,
    payload JSONB NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id, source, message_id)
);

-- +goose Down
DROP TABLE source_messages;
DROP TABLE source_cursors;
