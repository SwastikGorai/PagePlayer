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
