-- +goose Up
ALTER TABLE users ADD COLUMN telegram_delivery_blocked BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE users ADD COLUMN telegram_delivery_epoch BIGINT NOT NULL DEFAULT 0;

ALTER TABLE listing_notifications DROP CONSTRAINT listing_notifications_status_check;
ALTER TABLE listing_notifications ADD CONSTRAINT listing_notifications_status_check
    CHECK (status IN ('pending', 'sending', 'sent', 'expired', 'cancelled', 'failed'));
ALTER TABLE listing_notifications ADD COLUMN attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0);
ALTER TABLE listing_notifications ADD COLUMN next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now();
ALTER TABLE listing_notifications ADD COLUMN claim_token UUID;
ALTER TABLE listing_notifications ADD COLUMN lease_until TIMESTAMPTZ;
ALTER TABLE listing_notifications ADD COLUMN sent_at TIMESTAMPTZ;
ALTER TABLE listing_notifications ADD COLUMN telegram_message_id BIGINT;
ALTER TABLE listing_notifications ADD COLUMN last_error_code TEXT NOT NULL DEFAULT '';
ALTER TABLE listing_notifications ADD CONSTRAINT listing_notifications_claim_check
    CHECK ((status = 'sending' AND claim_token IS NOT NULL AND lease_until IS NOT NULL)
        OR (status <> 'sending' AND claim_token IS NULL AND lease_until IS NULL));
ALTER TABLE listing_notifications ADD CONSTRAINT listing_notifications_sent_check
    CHECK (status <> 'sent' OR (sent_at IS NOT NULL AND telegram_message_id IS NOT NULL AND telegram_message_id > 0));

CREATE INDEX listing_notifications_delivery_idx
    ON listing_notifications (next_attempt_at, expires_at, created_at)
    WHERE status IN ('pending', 'sending');

-- +goose Down
ALTER TABLE listing_notifications DROP CONSTRAINT listing_notifications_sent_check;
ALTER TABLE listing_notifications DROP CONSTRAINT listing_notifications_claim_check;
ALTER TABLE listing_notifications DROP CONSTRAINT listing_notifications_status_check;
UPDATE listing_notifications SET status = 'pending';
ALTER TABLE listing_notifications ADD CONSTRAINT listing_notifications_status_check CHECK (status = 'pending');
DROP INDEX listing_notifications_delivery_idx;
ALTER TABLE listing_notifications DROP COLUMN last_error_code;
ALTER TABLE listing_notifications DROP COLUMN telegram_message_id;
ALTER TABLE listing_notifications DROP COLUMN sent_at;
ALTER TABLE listing_notifications DROP COLUMN lease_until;
ALTER TABLE listing_notifications DROP COLUMN claim_token;
ALTER TABLE listing_notifications DROP COLUMN next_attempt_at;
ALTER TABLE listing_notifications DROP COLUMN attempts;
ALTER TABLE users DROP COLUMN telegram_delivery_epoch;
ALTER TABLE users DROP COLUMN telegram_delivery_blocked;
