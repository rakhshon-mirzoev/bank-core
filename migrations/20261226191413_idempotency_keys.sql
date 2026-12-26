-- +goose Up
CREATE TABLE idempotency_keys (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    key VARCHAR(255) NOT NULL CHECK (key <> ''),
    operation_id BIGINT UNIQUE REFERENCES financial_operations(id) ON DELETE RESTRICT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, key)
);


-- +goose Down
DROP TABLE idempotency_keys;