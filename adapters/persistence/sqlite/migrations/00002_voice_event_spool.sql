-- +goose Up

CREATE TABLE voice_event_spool (
    seq      INTEGER PRIMARY KEY AUTOINCREMENT,
    priority INTEGER NOT NULL CHECK (priority IN (0, 1)),
    payload  BLOB    NOT NULL
) STRICT;

-- +goose Down

DROP TABLE IF EXISTS voice_event_spool;
