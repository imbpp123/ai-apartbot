-- +goose Up
ALTER TABLE listing_parse_results ALTER COLUMN id DROP DEFAULT;
ALTER TABLE listings ALTER COLUMN id DROP DEFAULT;

-- +goose Down
ALTER TABLE listing_parse_results ALTER COLUMN id SET DEFAULT gen_random_uuid();
ALTER TABLE listings ALTER COLUMN id SET DEFAULT gen_random_uuid();
