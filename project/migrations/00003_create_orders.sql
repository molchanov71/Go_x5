-- +goose Up
CREATE TABLE orders (
    id BIGSERIAL PRIMARY KEY,
    total_price BIGINT CHECK (total_price >= 0),
    status TEXT NOT NULL CHECK (status IN ('new', 'processing', 'completed', 'cancelled')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE order_items (
    order_id BIGSERIAL NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    item_id BIGSERIAL NOT NULL REFERENCES items(id),
    PRIMARY KEY (order_id, item_id)
);


CREATE TABLE order_status_changes (
    order_id BIGSERIAL NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    status_change_id BIGSERIAL NOT NULL REFERENCES status_changes(id),
    PRIMARY KEY (order_id, status_change_id)
);


-- +goose Down
DROP TABLE order_status_changes;
DROP TABLE order_items;
DROP TABLE orders;
