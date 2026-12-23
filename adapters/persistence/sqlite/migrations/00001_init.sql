-- +goose Up

CREATE TABLE conversations (
    id         TEXT    NOT NULL PRIMARY KEY, -- conv_<uuidv7>
    title      TEXT    NOT NULL,
    created_at INTEGER NOT NULL,             -- unix millis, UTC
    updated_at INTEGER NOT NULL              -- unix millis, UTC
) STRICT;

CREATE TABLE messages (
    id              TEXT    NOT NULL PRIMARY KEY, -- msg_<uuidv7>
    conversation_id TEXT    NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    position        INTEGER NOT NULL CHECK (position >= 0), -- index in Conversation.Messages()
    role            TEXT    NOT NULL CHECK (role IN ('user', 'assistant', 'system')),
    content         TEXT    NOT NULL,
    status          TEXT    NOT NULL CHECK (status IN ('pending', 'streaming', 'completed', 'failed', 'cancelled')),
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL,
    UNIQUE (conversation_id, position)
) STRICT;

CREATE TABLE channel_bindings (
    id              TEXT    NOT NULL PRIMARY KEY, -- bind_<uuidv7>
    channel         TEXT    NOT NULL CHECK (channel IN ('discord', 'opencode')),
    external_ref    TEXT    NOT NULL,
    conversation_id TEXT    NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    created_at      INTEGER NOT NULL,
    UNIQUE (channel, external_ref)
) STRICT;

CREATE INDEX idx_channel_bindings_conversation_id ON channel_bindings (conversation_id);

-- +goose Down

DROP INDEX IF EXISTS idx_channel_bindings_conversation_id;
DROP TABLE IF EXISTS channel_bindings;
DROP TABLE IF EXISTS messages;
DROP TABLE IF EXISTS conversations;
