-- +goose Up
ALTER TABLE usage_records ADD COLUMN detail_json TEXT NULL;

-- +goose Down
ALTER TABLE usage_records DROP COLUMN detail_json;
