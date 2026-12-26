-- +goose Up
ALTER TABLE messages ADD COLUMN reasoning TEXT NULL;
ALTER TABLE messages ADD COLUMN tool_calls_json TEXT NULL;

-- +goose Down
ALTER TABLE messages DROP COLUMN tool_calls_json;
ALTER TABLE messages DROP COLUMN reasoning;
