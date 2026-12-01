-- +goose Down
ALTER TABLE messages DROP COLUMN suggestions;
