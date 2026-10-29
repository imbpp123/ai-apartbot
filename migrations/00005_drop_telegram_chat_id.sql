-- +goose Up
ALTER TABLE users DROP COLUMN telegram_chat_id;

-- +goose Down
ALTER TABLE users ADD COLUMN telegram_chat_id BIGINT;
