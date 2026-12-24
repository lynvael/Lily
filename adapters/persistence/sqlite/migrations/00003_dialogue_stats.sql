-- +goose Up

CREATE TABLE message_stats (
    message_id           TEXT    NOT NULL PRIMARY KEY REFERENCES messages (id) ON DELETE CASCADE,
    model                TEXT    NOT NULL,
    profile_id           TEXT    NOT NULL,
    context_window       INTEGER NOT NULL DEFAULT 0 CHECK (context_window >= 0),
    usage_known          INTEGER NOT NULL CHECK (usage_known IN (0, 1)),
    prompt_tokens        INTEGER NOT NULL CHECK (prompt_tokens >= 0),
    completion_tokens    INTEGER NOT NULL CHECK (completion_tokens >= 0),
    total_tokens         INTEGER NOT NULL CHECK (total_tokens >= 0),
    cached_prompt_tokens INTEGER NOT NULL CHECK (cached_prompt_tokens >= 0),
    cache_write_tokens   INTEGER NOT NULL CHECK (cache_write_tokens >= 0),
    reasoning_tokens     INTEGER NOT NULL CHECK (reasoning_tokens >= 0),
    model_ms             INTEGER NOT NULL CHECK (model_ms >= 0),
    tool_ms              INTEGER NOT NULL CHECK (tool_ms >= 0),
    decode_ms            INTEGER NOT NULL CHECK (decode_ms >= 0),
    steps_json           TEXT    NOT NULL
) STRICT;

CREATE TABLE usage_records (
    id              TEXT    NOT NULL PRIMARY KEY,             -- use_<uuidv7>
    conversation_id TEXT    NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    message_id      TEXT    NOT NULL DEFAULT '',              -- llm / tool step
    session_id      TEXT    NOT NULL DEFAULT '',              -- voice session
    kind            TEXT    NOT NULL CHECK (kind IN ('llm', 'tool', 'decision', 'stt', 'tts')),
    profile_id      TEXT    NOT NULL DEFAULT '',
    model           TEXT    NOT NULL DEFAULT '',
    tool            TEXT    NOT NULL DEFAULT '',
    outcome         TEXT    NOT NULL CHECK (outcome IN ('ok', 'failed', 'cancelled')),
    occurred_at     INTEGER NOT NULL,                         -- unix ms UTC
    duration_ms     INTEGER NOT NULL CHECK (duration_ms >= 0),
    ttft_ms         INTEGER     NULL CHECK (ttft_ms IS NULL OR ttft_ms >= 0),
    tokens_known    INTEGER NOT NULL CHECK (tokens_known IN (0, 1)),
    prompt_tokens         INTEGER NOT NULL DEFAULT 0 CHECK (prompt_tokens >= 0),
    completion_tokens     INTEGER NOT NULL DEFAULT 0 CHECK (completion_tokens >= 0),
    total_tokens          INTEGER NOT NULL DEFAULT 0 CHECK (total_tokens >= 0),
    cached_prompt_tokens  INTEGER NOT NULL DEFAULT 0 CHECK (cached_prompt_tokens >= 0),
    cache_write_tokens    INTEGER NOT NULL DEFAULT 0 CHECK (cache_write_tokens >= 0),
    reasoning_tokens      INTEGER NOT NULL DEFAULT 0 CHECK (reasoning_tokens >= 0),
    audio_in_ms     INTEGER NOT NULL DEFAULT 0 CHECK (audio_in_ms >= 0),
    chars_in        INTEGER NOT NULL DEFAULT 0 CHECK (chars_in >= 0),
    audio_out_ms    INTEGER NOT NULL DEFAULT 0 CHECK (audio_out_ms >= 0),
    pricing_json    TEXT        NULL,
    cost_micros     INTEGER     NULL CHECK (cost_micros IS NULL OR cost_micros >= 0)
) STRICT;

CREATE INDEX idx_usage_records_conversation_id ON usage_records (conversation_id, occurred_at);

-- +goose Down
DROP INDEX IF EXISTS idx_usage_records_conversation_id;
DROP TABLE IF EXISTS usage_records;
DROP TABLE IF EXISTS message_stats;
