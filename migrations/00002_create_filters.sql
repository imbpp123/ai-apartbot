-- +goose Up
CREATE TABLE filters (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    state TEXT NOT NULL,
    rental_period TEXT,
    rooms_min BIGINT CHECK (rooms_min >= 1),
    rooms_max BIGINT CHECK (rooms_max >= 1),
    price_min BIGINT CHECK (price_min >= 0),
    price_max BIGINT CHECK (price_max >= 0),
    location TEXT[],
    space_min BIGINT CHECK (space_min >= 1),
    space_max BIGINT CHECK (space_max >= 1),
    UNIQUE (user_id, state),
    CONSTRAINT filters_rooms_order CHECK (rooms_min <= rooms_max),
    CONSTRAINT filters_price_order CHECK (price_min <= price_max),
    CONSTRAINT filters_space_order CHECK (space_min <= space_max)
);

-- +goose Down
DROP TABLE filters;
