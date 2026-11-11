-- +goose Up
CREATE TABLE sites (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    slug text NOT NULL UNIQUE,
    name text NOT NULL,
    site_key text NOT NULL UNIQUE,
    secret_hash text NOT NULL,
    domains text[] NOT NULL,
    content_selector text NOT NULL DEFAULT '',
    exclude_selectors text[] NOT NULL DEFAULT '{}',
    engine text NOT NULL DEFAULT 'kokoro',
    voice text NOT NULL DEFAULT '',
    speed double precision NOT NULL DEFAULT 1,
    quota_chars_per_day bigint NOT NULL DEFAULT 0,
    max_new_posts_per_day integer NOT NULL DEFAULT 0,
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended')),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE posts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id uuid NOT NULL REFERENCES sites ON DELETE CASCADE,
    url text NOT NULL,
    title text NOT NULL DEFAULT '',
    published_at timestamptz,
    status text NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'ok', 'rejected', 'redirected')),
    reject_reason text NOT NULL DEFAULT '',
    canonical_post_id uuid REFERENCES posts ON DELETE SET NULL,
    current_revision_id uuid,
    etag text NOT NULL DEFAULT '',
    last_modified text NOT NULL DEFAULT '',
    last_fetched_at timestamptz,
    dirty boolean NOT NULL DEFAULT false,
    in_feed boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (site_id, url)
);

CREATE INDEX posts_site_created ON posts (site_id, created_at);

CREATE TABLE revisions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id uuid NOT NULL REFERENCES sites ON DELETE CASCADE,
    post_id uuid NOT NULL REFERENCES posts ON DELETE CASCADE,
    content_hash text NOT NULL,
    voice_profile text NOT NULL,
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'ready', 'failed')),
    error text NOT NULL DEFAULT '',
    chunk_hashes text[] NOT NULL DEFAULT '{}',
    audio_key text NOT NULL DEFAULT '',
    audio_bytes bigint NOT NULL DEFAULT 0,
    duration_ms integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    ready_at timestamptz,
    superseded_at timestamptz,
    UNIQUE (post_id, content_hash, voice_profile)
);

ALTER TABLE posts
    ADD CONSTRAINT posts_current_revision_fk FOREIGN KEY (current_revision_id) REFERENCES revisions ON DELETE SET NULL;

CREATE TABLE segments (
    site_id uuid NOT NULL REFERENCES sites ON DELETE CASCADE,
    voice_profile text NOT NULL,
    chunk_hash text NOT NULL,
    blob_key text NOT NULL,
    bytes bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (site_id, voice_profile, chunk_hash)
);

CREATE TABLE usage (
    site_id uuid NOT NULL REFERENCES sites ON DELETE CASCADE,
    day date NOT NULL,
    chars bigint NOT NULL DEFAULT 0,
    PRIMARY KEY (site_id, day)
);

CREATE TABLE jobs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id uuid NOT NULL REFERENCES sites ON DELETE CASCADE,
    post_id uuid NOT NULL REFERENCES posts ON DELETE CASCADE,
    voice_profile text NOT NULL,
    engine text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('generate', 'revalidate')),
    priority integer NOT NULL DEFAULT 0,
    status text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'done', 'failed')),
    error text NOT NULL DEFAULT '',
    revision_id uuid REFERENCES revisions ON DELETE SET NULL,
    attempts integer NOT NULL DEFAULT 0,
    run_after timestamptz NOT NULL DEFAULT now(),
    lease_until timestamptz,
    worker_id text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz
);

CREATE UNIQUE INDEX jobs_active ON jobs (post_id, voice_profile) WHERE status IN ('queued', 'running');
CREATE INDEX jobs_queued ON jobs (priority, created_at) WHERE status = 'queued';
CREATE INDEX jobs_site_created ON jobs (site_id, created_at);

-- +goose Down
ALTER TABLE posts DROP CONSTRAINT posts_current_revision_fk;
DROP TABLE jobs;
DROP TABLE usage;
DROP TABLE segments;
DROP TABLE revisions;
DROP TABLE posts;
DROP TABLE sites;
