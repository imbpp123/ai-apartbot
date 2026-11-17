-- +goose Up
ALTER TABLE filters ADD COLUMN rooms_exact DOUBLE PRECISION,
    ADD CONSTRAINT filters_exact_rooms CHECK (
        rooms_exact IS NULL OR
        (rooms_exact > 0 AND rooms_exact < 'Infinity'::float8 AND rooms_min IS NULL AND rooms_max IS NULL)
    );

COMMENT ON COLUMN filters.rooms_exact IS 'Exact number of rooms, including fractional counts.';

-- +goose Down
-- Dropping a saved exact count would turn it into an unrestricted room filter.
ALTER TABLE filters ADD CONSTRAINT filters_no_exact_rooms CHECK (rooms_exact IS NULL);
ALTER TABLE filters DROP COLUMN rooms_exact;
