-- +goose Up

CREATE TABLE messages (
    seq              INTEGER PRIMARY KEY AUTOINCREMENT,
    id               TEXT    NOT NULL UNIQUE CHECK (length(id) > 0),
    role             TEXT    NOT NULL CHECK (role IN ('user', 'assistant', 'system')),
    content          TEXT    NOT NULL,
    status           TEXT    NOT NULL CHECK (status IN ('pending', 'streaming', 'completed', 'failed', 'cancelled')),
    created_at       INTEGER NOT NULL,
    updated_at       INTEGER NOT NULL,
    reasoning        TEXT    NULL CHECK (reasoning IS NULL OR role = 'assistant'),
    activity_version INTEGER NULL CHECK (activity_version IS NULL OR activity_version >= 1),
    CHECK (status NOT IN ('pending', 'streaming') OR role = 'assistant')
) STRICT;

CREATE UNIQUE INDEX idx_messages_single_active_reply
    ON messages (role)
 WHERE role = 'assistant' AND status IN ('pending', 'streaming');

CREATE INDEX idx_messages_context
    ON messages (seq)
 WHERE role IN ('user', 'assistant') AND status = 'completed';

CREATE INDEX idx_messages_assistant_seq
    ON messages (seq)
 WHERE role = 'assistant';

CREATE TABLE message_tool_calls (
    message_id  TEXT    NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    position    INTEGER NOT NULL CHECK (position >= 0),
    id          TEXT    NOT NULL CHECK (length(id) > 0),
    name        TEXT    NOT NULL CHECK (length(name) > 0),
    arguments   TEXT    NOT NULL,
    result      TEXT    NOT NULL,
    status      TEXT    NOT NULL CHECK (status IN ('running', 'completed', 'failed', 'cancelled')),
    is_error    INTEGER NOT NULL CHECK (is_error IN (0, 1)),
    duration_ms INTEGER NOT NULL CHECK (duration_ms >= 0 AND duration_ms <= 9223372036854),
    truncated   INTEGER NOT NULL CHECK (truncated IN (0, 1)),
    PRIMARY KEY (message_id, position),
    UNIQUE (message_id, id)
) STRICT;

CREATE TABLE message_activity_rounds (
    message_id    TEXT    NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    round_number  INTEGER NOT NULL CHECK (round_number >= 1),
    boundary      TEXT    NOT NULL CHECK (boundary IN ('open', 'tool_calls', 'completed', 'failed', 'cancelled', 'unknown')),
    started_at_ns INTEGER NULL,
    ended_at_ns   INTEGER NULL,
    duration_ns   INTEGER NULL CHECK (duration_ns IS NULL OR duration_ns >= 0),
    PRIMARY KEY (message_id, round_number),
    CHECK (started_at_ns IS NULL OR ended_at_ns IS NULL OR ended_at_ns >= started_at_ns)
) STRICT;

CREATE TABLE message_activity_entries (
    message_id     TEXT    NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    position       INTEGER NOT NULL CHECK (position >= 0),
    entry_id       TEXT    NOT NULL CHECK (length(entry_id) > 0),
    kind           TEXT    NOT NULL CHECK (kind IN ('reasoning', 'commentary', 'final', 'action', 'generic')),
    placement      TEXT    NOT NULL CHECK (placement IN ('round', 'tool_boundary', 'unknown')),
    round_number   INTEGER NULL CHECK (round_number IS NULL OR round_number >= 1),
    range_source   TEXT    NULL CHECK (range_source IS NULL OR range_source IN ('text', 'reasoning')),
    range_start    INTEGER NULL,
    range_end      INTEGER NULL,
    started_at_ns  INTEGER NULL,
    ended_at_ns    INTEGER NULL,
    duration_ns    INTEGER NULL CHECK (duration_ns IS NULL OR duration_ns >= 0),
    metadata_kind  TEXT    NULL,
    metadata_label TEXT    NULL,
    metadata_icon  TEXT    NULL,
    metadata_group TEXT    NULL,
    tool_call_id   TEXT    NULL,
    PRIMARY KEY (message_id, position),
    UNIQUE (message_id, entry_id),
    CHECK (
        (range_source IS NULL AND range_start IS NULL AND range_end IS NULL)
        OR (
            range_source IS NOT NULL
            AND range_source IN ('text', 'reasoning')
            AND range_start IS NOT NULL
            AND range_end IS NOT NULL
            AND range_start >= 0
            AND range_end > range_start
        )
    ),
    CHECK (
        (kind = 'reasoning' AND range_source IS NOT NULL AND range_source = 'reasoning'
            AND placement = 'round' AND tool_call_id IS NULL)
        OR (kind = 'commentary' AND range_source IS NOT NULL AND range_source = 'text'
            AND placement = 'round' AND tool_call_id IS NULL)
        OR (kind = 'final' AND range_source IS NOT NULL AND range_source = 'text'
            AND placement = 'round' AND tool_call_id IS NULL)
        OR (
            kind = 'action'
            AND range_source IS NULL
            AND placement = 'tool_boundary'
            AND tool_call_id IS NOT NULL
            AND tool_call_id = entry_id
        )
        OR (kind = 'generic' AND tool_call_id IS NULL)
    ),
    CHECK (
        (metadata_kind IS NULL AND metadata_label IS NULL AND metadata_icon IS NULL AND metadata_group IS NULL)
        OR (
            metadata_kind IS NOT NULL
            AND metadata_label IS NOT NULL
            AND metadata_icon IS NOT NULL
            AND metadata_group IS NOT NULL
        )
    ),
    CHECK (round_number IS NOT NULL OR kind = 'generic'),
    CHECK (started_at_ns IS NULL OR ended_at_ns IS NULL OR ended_at_ns >= started_at_ns),
    FOREIGN KEY (message_id, round_number)
        REFERENCES message_activity_rounds (message_id, round_number) ON DELETE CASCADE,
    FOREIGN KEY (message_id, tool_call_id)
        REFERENCES message_tool_calls (message_id, id) ON DELETE CASCADE
) STRICT;

CREATE INDEX idx_message_activity_entries_round
    ON message_activity_entries (message_id, round_number);
CREATE INDEX idx_message_activity_entries_tool
    ON message_activity_entries (message_id, tool_call_id);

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
    id                    TEXT    NOT NULL PRIMARY KEY,       -- use_<uuidv7>
    message_id            TEXT    NOT NULL DEFAULT '',        -- llm / tool / decision / stt / tts
    session_id            TEXT    NOT NULL DEFAULT '',        -- voice session
    kind                  TEXT    NOT NULL CHECK (kind IN ('llm', 'tool', 'decision', 'stt', 'tts')),
    profile_id            TEXT    NOT NULL DEFAULT '',
    model                 TEXT    NOT NULL DEFAULT '',
    tool                  TEXT    NOT NULL DEFAULT '',
    outcome               TEXT    NOT NULL CHECK (outcome IN ('ok', 'failed', 'cancelled')),
    occurred_at           INTEGER NOT NULL,                   -- unix ms UTC
    duration_ms           INTEGER NOT NULL CHECK (duration_ms >= 0),
    ttft_ms               INTEGER     NULL CHECK (ttft_ms IS NULL OR ttft_ms >= 0),
    tokens_known          INTEGER NOT NULL CHECK (tokens_known IN (0, 1)),
    prompt_tokens         INTEGER NOT NULL DEFAULT 0 CHECK (prompt_tokens >= 0),
    completion_tokens     INTEGER NOT NULL DEFAULT 0 CHECK (completion_tokens >= 0),
    total_tokens          INTEGER NOT NULL DEFAULT 0 CHECK (total_tokens >= 0),
    cached_prompt_tokens  INTEGER NOT NULL DEFAULT 0 CHECK (cached_prompt_tokens >= 0),
    cache_write_tokens    INTEGER NOT NULL DEFAULT 0 CHECK (cache_write_tokens >= 0),
    reasoning_tokens      INTEGER NOT NULL DEFAULT 0 CHECK (reasoning_tokens >= 0),
    audio_in_ms           INTEGER NOT NULL DEFAULT 0 CHECK (audio_in_ms >= 0),
    chars_in              INTEGER NOT NULL DEFAULT 0 CHECK (chars_in >= 0),
    audio_out_ms          INTEGER NOT NULL DEFAULT 0 CHECK (audio_out_ms >= 0),
    pricing_json          TEXT        NULL,
    cost_micros           INTEGER     NULL CHECK (cost_micros IS NULL OR cost_micros >= 0),
    detail_json           TEXT        NULL
) STRICT;

CREATE INDEX idx_usage_records_occurred_id ON usage_records (occurred_at, id);
CREATE INDEX idx_usage_records_message_id ON usage_records (message_id, occurred_at, id);

CREATE TABLE voice_event_spool (
    seq      INTEGER PRIMARY KEY AUTOINCREMENT,
    priority INTEGER NOT NULL CHECK (priority IN (0, 1)),
    payload  BLOB    NOT NULL
) STRICT;

-- +goose Down

DROP INDEX IF EXISTS idx_usage_records_message_id;
DROP INDEX IF EXISTS idx_usage_records_occurred_id;
DROP TABLE IF EXISTS voice_event_spool;
DROP TABLE IF EXISTS usage_records;
DROP TABLE IF EXISTS message_stats;
DROP TABLE IF EXISTS message_activity_entries;
DROP TABLE IF EXISTS message_activity_rounds;
DROP TABLE IF EXISTS message_tool_calls;
DROP INDEX IF EXISTS idx_messages_assistant_seq;
DROP INDEX IF EXISTS idx_messages_context;
DROP INDEX IF EXISTS idx_messages_single_active_reply;
DROP TABLE IF EXISTS messages;
