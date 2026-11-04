-- +goose Up
ALTER TABLE listings RENAME COLUMN district TO locality;
UPDATE listings SET locality = '';

-- +goose Down
ALTER TABLE listings RENAME COLUMN locality TO district;
UPDATE listings SET district = '';
