-- +goose Up
CREATE TABLE introductions (
    language TEXT PRIMARY KEY CHECK (btrim(language) <> ''),
    version TEXT NOT NULL CHECK (btrim(version) <> ''),
    content TEXT NOT NULL CHECK (content ~ '[^[:space:]]')
);

-- +goose Down
DROP TABLE introductions;
