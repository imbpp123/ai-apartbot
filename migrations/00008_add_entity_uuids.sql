-- +goose Up
ALTER TABLE messages RENAME COLUMN id TO sequence;
ALTER TABLE messages DROP CONSTRAINT messages_pkey;
ALTER TABLE messages ADD COLUMN id UUID NOT NULL DEFAULT gen_random_uuid();
ALTER TABLE messages ADD PRIMARY KEY (id);
ALTER TABLE messages ADD UNIQUE (sequence);

ALTER TABLE introductions DROP CONSTRAINT introductions_pkey;
ALTER TABLE introductions ADD COLUMN id UUID NOT NULL DEFAULT gen_random_uuid();
ALTER TABLE introductions ADD PRIMARY KEY (id);
ALTER TABLE introductions ADD UNIQUE (language);

ALTER TABLE source_cursors DROP CONSTRAINT source_cursors_pkey;
ALTER TABLE source_cursors ADD COLUMN id UUID NOT NULL DEFAULT gen_random_uuid();
ALTER TABLE source_cursors ADD PRIMARY KEY (id);
ALTER TABLE source_cursors ADD UNIQUE (account_id, source);

ALTER TABLE source_messages DROP CONSTRAINT source_messages_pkey;
ALTER TABLE source_messages ADD COLUMN id UUID NOT NULL DEFAULT gen_random_uuid();
ALTER TABLE source_messages ADD PRIMARY KEY (id);
ALTER TABLE source_messages ADD UNIQUE (account_id, source, message_id);

-- +goose Down
ALTER TABLE source_messages DROP CONSTRAINT source_messages_pkey;
ALTER TABLE source_messages DROP COLUMN id;
ALTER TABLE source_messages DROP CONSTRAINT source_messages_account_id_source_message_id_key;
ALTER TABLE source_messages ADD PRIMARY KEY (account_id, source, message_id);

ALTER TABLE source_cursors DROP CONSTRAINT source_cursors_pkey;
ALTER TABLE source_cursors DROP COLUMN id;
ALTER TABLE source_cursors DROP CONSTRAINT source_cursors_account_id_source_key;
ALTER TABLE source_cursors ADD PRIMARY KEY (account_id, source);

ALTER TABLE introductions DROP CONSTRAINT introductions_pkey;
ALTER TABLE introductions DROP COLUMN id;
ALTER TABLE introductions DROP CONSTRAINT introductions_language_key;
ALTER TABLE introductions ADD PRIMARY KEY (language);

ALTER TABLE messages DROP CONSTRAINT messages_pkey;
ALTER TABLE messages DROP COLUMN id;
ALTER TABLE messages DROP CONSTRAINT messages_sequence_key;
ALTER TABLE messages ADD PRIMARY KEY (sequence);
ALTER TABLE messages RENAME COLUMN sequence TO id;
