-- +goose Up
CREATE TABLE messages (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role TEXT NOT NULL,
    content TEXT NOT NULL CHECK (content ~ '[^[:space:]]')
);

CREATE INDEX messages_user_id_id_idx ON messages (user_id, id);

-- +goose Down
DROP TABLE messages;
