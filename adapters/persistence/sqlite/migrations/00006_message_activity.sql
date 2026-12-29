-- +goose Up
ALTER TABLE messages ADD COLUMN activity_version INTEGER NULL
    CHECK (activity_version IS NULL OR activity_version >= 1);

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

CREATE TEMP TABLE v6_tool_call_messages (
    message_id TEXT    NOT NULL PRIMARY KEY,
    is_valid   INTEGER NOT NULL CHECK (is_valid = 1),
    type_name  TEXT    NOT NULL CHECK (type_name = 'array')
) STRICT;

INSERT INTO v6_tool_call_messages (message_id, is_valid, type_name)
SELECT id,
       json_valid(tool_calls_json),
       CASE WHEN json_valid(tool_calls_json) = 1 THEN json_type(tool_calls_json) ELSE 'invalid' END
  FROM messages
 WHERE tool_calls_json IS NOT NULL;

CREATE TEMP TABLE v6_tool_call_stage (
    message_id     TEXT    NOT NULL,
    position       INTEGER NOT NULL CHECK (position >= 0),
    element_type   TEXT    NOT NULL CHECK (element_type = 'object'),
    raw_element    TEXT    NOT NULL,
    id_type        TEXT    NOT NULL CHECK (id_type = 'text'),
    id             TEXT    NOT NULL CHECK (length(id) > 0),
    name_type      TEXT    NOT NULL CHECK (name_type = 'text'),
    name           TEXT    NOT NULL CHECK (length(name) > 0),
    arguments_type TEXT    NOT NULL CHECK (arguments_type = 'text'),
    arguments      TEXT    NOT NULL,
    result_type    TEXT    NOT NULL CHECK (result_type = 'text'),
    result         TEXT    NOT NULL,
    status_type    TEXT    NOT NULL CHECK (status_type = 'text'),
    status         TEXT    NOT NULL CHECK (status IN ('running', 'completed', 'failed', 'cancelled')),
    is_error_type  TEXT    NOT NULL CHECK (is_error_type IN ('missing', 'null', 'true', 'false')),
    is_error       INTEGER NOT NULL CHECK (is_error IN (0, 1)),
    duration_type  TEXT    NOT NULL CHECK (duration_type = 'integer'),
    duration_ms    INTEGER NOT NULL CHECK (duration_ms >= 0 AND duration_ms <= 9223372036854),
    truncated_type TEXT    NOT NULL CHECK (truncated_type IN ('missing', 'null', 'true', 'false')),
    truncated      INTEGER NOT NULL CHECK (truncated IN (0, 1)),
    UNIQUE (message_id, position),
    UNIQUE (message_id, id)
) STRICT;

INSERT INTO v6_tool_call_stage (
    message_id,
    position,
    element_type,
    raw_element,
    id_type,
    id,
    name_type,
    name,
    arguments_type,
    arguments,
    result_type,
    result,
    status_type,
    status,
    is_error_type,
    is_error,
    duration_type,
    duration_ms,
    truncated_type,
    truncated
)
SELECT
    m.id,
    CAST(je.key AS INTEGER),
    je.type,
    CASE WHEN je.type = 'object' THEN je.value ELSE '' END,
    COALESCE(json_type(je.value, '$.id'), 'missing'),
    json_extract(je.value, '$.id'),
    COALESCE(json_type(je.value, '$.name'), 'missing'),
    json_extract(je.value, '$.name'),
    COALESCE(json_type(je.value, '$.arguments'), 'missing'),
    json_extract(je.value, '$.arguments'),
    COALESCE(json_type(je.value, '$.result'), 'missing'),
    json_extract(je.value, '$.result'),
    COALESCE(json_type(je.value, '$.status'), 'missing'),
    json_extract(je.value, '$.status'),
    COALESCE(json_type(je.value, '$.isError'), 'missing'),
    CASE WHEN json_type(je.value, '$.isError') = 'true' THEN 1 ELSE 0 END,
    COALESCE(json_type(je.value, '$.durationMs'), 'missing'),
    json_extract(je.value, '$.durationMs'),
    COALESCE(json_type(je.value, '$.truncated'), 'missing'),
    CASE WHEN json_type(je.value, '$.truncated') = 'true' THEN 1 ELSE 0 END
FROM messages m
JOIN v6_tool_call_messages mc ON mc.message_id = m.id
JOIN json_each(m.tool_calls_json) je;

CREATE TEMP TABLE v6_tool_call_keys (
    message_id   TEXT    NOT NULL,
    position     INTEGER NOT NULL,
    key_name     TEXT    NOT NULL,
    occurrences  INTEGER NOT NULL CHECK (occurrences = 1),
    allowlisted  INTEGER NOT NULL CHECK (allowlisted = 1)
) STRICT;

INSERT INTO v6_tool_call_keys (message_id, position, key_name, occurrences, allowlisted)
SELECT s.message_id,
       s.position,
       k.key,
       COUNT(*) OVER (PARTITION BY s.message_id, s.position, k.key),
       CASE WHEN k.key IN (
           'id', 'name', 'arguments', 'result', 'status', 'isError', 'durationMs', 'truncated'
       ) THEN 1 ELSE 0 END
  FROM v6_tool_call_stage s
  JOIN json_each(s.raw_element) k;

CREATE TEMP TABLE v6_tool_call_context (
    message_id      TEXT NOT NULL,
    role            TEXT NOT NULL CHECK (role = 'assistant'),
    message_status  TEXT NOT NULL,
    call_status     TEXT NOT NULL,
    CHECK (message_status NOT IN ('completed', 'failed', 'cancelled') OR call_status <> 'running')
) STRICT;

INSERT INTO v6_tool_call_context (message_id, role, message_status, call_status)
SELECT s.message_id, m.role, m.status, s.status
  FROM v6_tool_call_stage s
  JOIN messages m ON m.id = s.message_id;

INSERT INTO message_tool_calls (
    message_id,
    position,
    id,
    name,
    arguments,
    result,
    status,
    is_error,
    duration_ms,
    truncated
)
SELECT
    message_id,
    position,
    id,
    name,
    arguments,
    result,
    status,
    is_error,
    duration_ms,
    truncated
  FROM v6_tool_call_stage
 ORDER BY message_id, position;

DROP TABLE v6_tool_call_context;
DROP TABLE v6_tool_call_keys;
DROP TABLE v6_tool_call_stage;
DROP TABLE v6_tool_call_messages;

ALTER TABLE messages DROP COLUMN tool_calls_json;

-- +goose Down
ALTER TABLE messages ADD COLUMN tool_calls_json TEXT NULL;

UPDATE messages
   SET tool_calls_json = (
       SELECT json_group_array(
           json_object(
               'id', tc.id,
               'name', tc.name,
               'arguments', tc.arguments,
               'result', tc.result,
               'status', tc.status,
               'isError', CASE WHEN tc.is_error = 1 THEN json('true') ELSE json('false') END,
               'durationMs', tc.duration_ms,
               'truncated', CASE WHEN tc.truncated = 1 THEN json('true') ELSE json('false') END
           ) ORDER BY tc.position
       )
         FROM message_tool_calls tc
        WHERE tc.message_id = messages.id
   )
 WHERE EXISTS (
       SELECT 1 FROM message_tool_calls tc WHERE tc.message_id = messages.id
   );

DROP TABLE message_activity_entries;
DROP TABLE message_activity_rounds;
DROP TABLE message_tool_calls;
ALTER TABLE messages DROP COLUMN activity_version;
