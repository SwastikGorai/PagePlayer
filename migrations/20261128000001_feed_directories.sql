-- +goose Up
ALTER TABLE sites
    ADD COLUMN feed_language text NOT NULL DEFAULT '',
    ADD COLUMN feed_owner_name text NOT NULL DEFAULT '',
    ADD COLUMN feed_copyright text NOT NULL DEFAULT '',
    ADD COLUMN feed_new_url text NOT NULL DEFAULT '',
    ADD COLUMN feed_block boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE sites
    DROP COLUMN feed_language,
    DROP COLUMN feed_owner_name,
    DROP COLUMN feed_copyright,
    DROP COLUMN feed_new_url,
    DROP COLUMN feed_block;
