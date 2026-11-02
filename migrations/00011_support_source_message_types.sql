-- +goose Up
ALTER TABLE listings ADD COLUMN exchange_required BOOLEAN NOT NULL DEFAULT false;

ALTER TABLE listing_parse_results DROP CONSTRAINT listing_parse_results_status_check;
ALTER TABLE listing_parse_results ADD CONSTRAINT listing_parse_results_status_check
    CHECK (status IN ('parsed', 'review', 'pending', 'ignored'));
ALTER TABLE listing_parse_results ADD CONSTRAINT listing_parse_results_ignored_reason_check
    CHECK (status <> 'ignored' OR (reason_code <> '' AND reason <> ''));

-- +goose Down
UPDATE listing_parse_results SET status = 'review' WHERE status = 'ignored';
ALTER TABLE listing_parse_results DROP CONSTRAINT listing_parse_results_ignored_reason_check;
ALTER TABLE listing_parse_results DROP CONSTRAINT listing_parse_results_status_check;
ALTER TABLE listing_parse_results ADD CONSTRAINT listing_parse_results_status_check
    CHECK (status IN ('parsed', 'review', 'pending'));

ALTER TABLE listings DROP COLUMN exchange_required;
