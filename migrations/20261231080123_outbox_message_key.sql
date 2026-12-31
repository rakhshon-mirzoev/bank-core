-- +goose Up
ALTER TABLE outbox ADD COLUMN message_key VARCHAR(100) NOT NULL DEFAULT '';
ALTER TABLE outbox ALTER COLUMN message_key DROP DEFAULT;

-- +goose Down
ALTER TABLE outbox DROP COLUMN message_key;
