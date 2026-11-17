-- +goose Up
ALTER TABLE sites ADD COLUMN pending_domains text[] NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE sites DROP COLUMN pending_domains;
