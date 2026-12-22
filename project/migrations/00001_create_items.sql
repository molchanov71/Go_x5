-- +goose Up
CREATE TABLE items (
    id BIGSERIAL PRIMARY KEY,
    name TEXT NOT NULL,
    quantity INTEGER NOT NULL CHECK (quantity > 0),
    price BIGSERIAL NOT NULL CHECK (price > 0)
);


-- +goose Down
DROP TABLE items;
