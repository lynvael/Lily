-- +goose Up

CREATE TABLE background_receipts (
    id            TEXT    NOT NULL PRIMARY KEY CHECK (length(id) > 0),
    instance      TEXT    NOT NULL CHECK (length(instance) > 0),
    project       TEXT    NOT NULL CHECK (length(project) > 0),
    location      TEXT    NOT NULL CHECK (length(location) > 0),
    session_id    TEXT    NOT NULL CHECK (length(session_id) > 0),
    prompt_id     TEXT    NOT NULL CHECK (length(prompt_id) > 0),
    server_msg_id TEXT    NULL CHECK (server_msg_id IS NULL OR length(server_msg_id) > 0),
    state         TEXT    NOT NULL CHECK (state IN (
                      'prepared', 'submitted', 'completed', 'unverified', 'linked', 'failed', 'cancelled'
                  )),
    outcome       TEXT    NULL CHECK (outcome IS NULL OR outcome IN ('succeeded', 'failed')),
    queue_seq     INTEGER NULL CHECK (queue_seq IS NULL OR queue_seq >= 1),
    created_at    INTEGER NOT NULL,
    submitted_at  INTEGER NULL,
    completed_at  INTEGER NULL,
    closed_at     INTEGER NULL,
    CHECK (
        (state = 'prepared'
            AND server_msg_id IS NULL AND submitted_at IS NULL
            AND outcome IS NULL AND queue_seq IS NULL
            AND completed_at IS NULL AND closed_at IS NULL)
        OR (state = 'submitted'
            AND server_msg_id IS NOT NULL AND submitted_at IS NOT NULL
            AND outcome IS NULL AND queue_seq IS NULL
            AND completed_at IS NULL AND closed_at IS NULL)
        OR (state = 'completed'
            AND server_msg_id IS NOT NULL AND submitted_at IS NOT NULL
            AND outcome IS NOT NULL AND queue_seq IS NOT NULL
            AND completed_at IS NOT NULL AND closed_at IS NULL)
        OR (state = 'linked'
            AND server_msg_id IS NOT NULL AND submitted_at IS NOT NULL
            AND outcome IS NOT NULL AND queue_seq IS NOT NULL
            AND completed_at IS NOT NULL AND closed_at IS NOT NULL)
        OR (state = 'unverified'
            AND outcome IS NULL AND queue_seq IS NULL
            AND completed_at IS NULL AND closed_at IS NULL)
        OR (state IN ('failed', 'cancelled')
            AND outcome IS NULL AND queue_seq IS NULL
            AND completed_at IS NULL AND closed_at IS NOT NULL)
    )
) STRICT;

CREATE UNIQUE INDEX idx_background_receipts_outstanding
    ON background_receipts (instance, session_id)
 WHERE state IN ('prepared', 'submitted', 'completed', 'unverified');

CREATE UNIQUE INDEX idx_background_receipts_identity_prompt
    ON background_receipts (instance, session_id, prompt_id);

CREATE UNIQUE INDEX idx_background_receipts_queue
    ON background_receipts (queue_seq)
 WHERE queue_seq IS NOT NULL;

CREATE TABLE background_report_links (
    receipt_id TEXT    NOT NULL PRIMARY KEY REFERENCES background_receipts (id) ON DELETE CASCADE,
    reply_id   TEXT    NOT NULL UNIQUE REFERENCES messages (id) ON DELETE CASCADE,
    created_at INTEGER NOT NULL
) STRICT;

-- +goose Down

DROP TABLE IF EXISTS background_report_links;
DROP INDEX IF EXISTS idx_background_receipts_queue;
DROP INDEX IF EXISTS idx_background_receipts_identity_prompt;
DROP INDEX IF EXISTS idx_background_receipts_outstanding;
DROP TABLE IF EXISTS background_receipts;
