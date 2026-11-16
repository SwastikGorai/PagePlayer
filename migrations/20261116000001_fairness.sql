-- +goose Up
ALTER TABLE accounts ADD COLUMN served_at timestamptz;

-- +goose Down
ALTER TABLE accounts DROP COLUMN served_at;
