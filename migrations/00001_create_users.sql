-- +goose Up
CREATE TABLE users (
    id UUID PRIMARY KEY,
    telegram_id TEXT
);

CREATE UNIQUE INDEX users_telegram_id_unique_idx ON users (telegram_id)
    WHERE telegram_id IS NOT NULL AND telegram_id <> '';

-- +goose Down
DROP TABLE users;
