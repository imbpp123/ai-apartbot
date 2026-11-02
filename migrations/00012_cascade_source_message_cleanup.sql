-- +goose Up
ALTER TABLE listings DROP CONSTRAINT listings_source_message_id_fkey;
ALTER TABLE listings ADD CONSTRAINT listings_source_message_id_fkey
    FOREIGN KEY (source_message_id) REFERENCES source_messages(id) ON DELETE CASCADE;

ALTER TABLE listing_parse_results DROP CONSTRAINT listing_parse_results_source_message_id_fkey;
ALTER TABLE listing_parse_results ADD CONSTRAINT listing_parse_results_source_message_id_fkey
    FOREIGN KEY (source_message_id) REFERENCES source_messages(id) ON DELETE CASCADE;

-- +goose Down
ALTER TABLE listing_parse_results DROP CONSTRAINT listing_parse_results_source_message_id_fkey;
ALTER TABLE listing_parse_results ADD CONSTRAINT listing_parse_results_source_message_id_fkey
    FOREIGN KEY (source_message_id) REFERENCES source_messages(id);

ALTER TABLE listings DROP CONSTRAINT listings_source_message_id_fkey;
ALTER TABLE listings ADD CONSTRAINT listings_source_message_id_fkey
    FOREIGN KEY (source_message_id) REFERENCES source_messages(id);
