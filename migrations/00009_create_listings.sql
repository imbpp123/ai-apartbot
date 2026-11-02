-- +goose Up
CREATE TABLE listing_parse_results (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    source_message_id UUID NOT NULL UNIQUE REFERENCES source_messages(id),
    parser TEXT NOT NULL CHECK (parser <> ''),
    version TEXT NOT NULL CHECK (version <> ''),
    status TEXT NOT NULL CHECK (status IN ('parsed', 'review', 'pending')),
    reason_code TEXT NOT NULL DEFAULT '',
    reason TEXT NOT NULL DEFAULT '',
    processed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (status <> 'review' OR (reason_code <> '' AND reason <> ''))
);

CREATE TABLE listings (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    source_message_id UUID NOT NULL UNIQUE REFERENCES source_messages(id),
    rental_period TEXT NOT NULL CHECK (rental_period IN ('long', 'short')),
    rooms NUMERIC(6, 2) NOT NULL CHECK (rooms > 0),
    price_eur BIGINT NOT NULL CHECK (price_eur >= 0),
    address TEXT NOT NULL CHECK (btrim(address) <> ''),
    url TEXT NOT NULL CHECK (url <> ''),
    external_id TEXT NOT NULL CHECK (external_id <> ''),
    area NUMERIC(10, 2) CHECK (area > 0),
    paywall BOOLEAN NOT NULL
);

-- +goose Down
DROP TABLE listings;
DROP TABLE listing_parse_results;
