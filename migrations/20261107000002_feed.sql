-- +goose Up
ALTER TABLE sites
    ADD COLUMN sitemap_url text NOT NULL DEFAULT '',
    ADD COLUMN feed_title text NOT NULL DEFAULT '',
    ADD COLUMN feed_description text NOT NULL DEFAULT '',
    ADD COLUMN feed_author text NOT NULL DEFAULT '',
    ADD COLUMN feed_image_url text NOT NULL DEFAULT '',
    ADD COLUMN feed_category text NOT NULL DEFAULT '',
    ADD COLUMN feed_explicit boolean NOT NULL DEFAULT false,
    ADD COLUMN feed_owner_email text NOT NULL DEFAULT '';

CREATE INDEX posts_feed ON posts (site_id) WHERE in_feed AND current_revision_id IS NOT NULL;

-- +goose Down
DROP INDEX posts_feed;
ALTER TABLE sites
    DROP COLUMN sitemap_url,
    DROP COLUMN feed_title,
    DROP COLUMN feed_description,
    DROP COLUMN feed_author,
    DROP COLUMN feed_image_url,
    DROP COLUMN feed_category,
    DROP COLUMN feed_explicit,
    DROP COLUMN feed_owner_email;
