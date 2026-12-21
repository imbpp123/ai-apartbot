-- +goose Up
CREATE TABLE ai_daily_usage (
    id UUID PRIMARY KEY,
    day DATE NOT NULL UNIQUE,
    turns INTEGER NOT NULL DEFAULT 0 CHECK (turns >= 0),
    alerted BOOLEAN NOT NULL DEFAULT false
);

COMMENT ON TABLE ai_daily_usage IS 'Model turns of all users per Berlin calendar day.';

CREATE TABLE ai_user_daily_usage (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    day DATE NOT NULL,
    turns INTEGER NOT NULL DEFAULT 0 CHECK (turns >= 0),
    notified BOOLEAN NOT NULL DEFAULT false,
    UNIQUE (user_id, day)
);

CREATE INDEX ai_user_daily_usage_day_idx ON ai_user_daily_usage (day);

COMMENT ON TABLE ai_user_daily_usage IS 'Model turns of one user per Berlin calendar day. No message text.';

-- +goose Down
DROP TABLE ai_user_daily_usage;
DROP TABLE ai_daily_usage;
