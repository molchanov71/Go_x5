-- +goose Up
CREATE TABLE status_changes (
    id BIGSERIAL PRIMARY KEY,
    status TEXT NOT NULL CHECK (status IN ('new', 'processing', 'completed', 'cancelled')),
    changed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS status_changes;
