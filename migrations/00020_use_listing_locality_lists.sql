-- +goose Up
ALTER TABLE listings ADD COLUMN localities TEXT[] NOT NULL DEFAULT '{}';
UPDATE listings SET localities = ARRAY[locality] WHERE locality <> '';
ALTER TABLE listings DROP COLUMN locality;

COMMENT ON COLUMN listings.localities IS 'Ortsteile of the listing. An empty list means unknown.';

-- +goose Down
ALTER TABLE listings ADD COLUMN locality TEXT NOT NULL DEFAULT '';
UPDATE listings SET locality = localities[1] WHERE cardinality(localities) > 0;
ALTER TABLE listings DROP COLUMN localities;
