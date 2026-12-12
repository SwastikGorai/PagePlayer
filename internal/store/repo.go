package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type Site struct {
	ID                string    `db:"id" json:"id"`
	Slug              string    `db:"slug" json:"slug"`
	Name              string    `db:"name" json:"name"`
	SiteKey           string    `db:"site_key" json:"site_key"`
	SecretHash        string    `db:"secret_hash" json:"-"`
	Domains           []string  `db:"domains" json:"domains"`
	ContentSelector   string    `db:"content_selector" json:"content_selector"`
	ExcludeSelectors  []string  `db:"exclude_selectors" json:"exclude_selectors"`
	Engine            string    `db:"engine" json:"engine"`
	Voice             string    `db:"voice" json:"voice"`
	Speed             float64   `db:"speed" json:"speed"`
	QuotaCharsPerDay  int64     `db:"quota_chars_per_day" json:"quota_chars_per_day"`
	MaxNewPostsPerDay int       `db:"max_new_posts_per_day" json:"max_new_posts_per_day"`
	Status            string    `db:"status" json:"status"`
	CreatedAt         time.Time `db:"created_at" json:"created_at"`
	SitemapURL        string    `db:"sitemap_url" json:"sitemap_url"`
	FeedTitle         string    `db:"feed_title" json:"feed_title"`
	FeedDescription   string    `db:"feed_description" json:"feed_description"`
	FeedAuthor        string    `db:"feed_author" json:"feed_author"`
	FeedImageURL      string    `db:"feed_image_url" json:"feed_image_url"`
	FeedCategory      string    `db:"feed_category" json:"feed_category"`
	FeedExplicit      bool      `db:"feed_explicit" json:"feed_explicit"`
	FeedOwnerEmail    string    `db:"feed_owner_email" json:"feed_owner_email"`
	FeedLanguage      string    `db:"feed_language" json:"feed_language"`
	FeedOwnerName     string    `db:"feed_owner_name" json:"feed_owner_name"`
	FeedCopyright     string    `db:"feed_copyright" json:"feed_copyright"`
	FeedNewURL        string    `db:"feed_new_url" json:"feed_new_url"`
	FeedBlock         bool      `db:"feed_block" json:"feed_block"`
	AccountID         *string   `db:"account_id" json:"account_id"`
	PendingDomains    []string  `db:"pending_domains" json:"pending_domains"`
}

type FeedItem struct {
	PostID      string     `db:"post_id"`
	URL         string     `db:"url"`
	Title       string     `db:"title"`
	PublishedAt *time.Time `db:"published_at"`
	ReadyAt     time.Time  `db:"ready_at"`
	AudioKey    string     `db:"audio_key"`
	AudioBytes  int64      `db:"audio_bytes"`
	DurationMS  int        `db:"duration_ms"`
}

type Post struct {
	ID                string     `db:"id" json:"id"`
	SiteID            string     `db:"site_id" json:"site_id"`
	URL               string     `db:"url" json:"url"`
	Title             string     `db:"title" json:"title"`
	PublishedAt       *time.Time `db:"published_at" json:"published_at"`
	Status            string     `db:"status" json:"status"`
	RejectReason      string     `db:"reject_reason" json:"reject_reason"`
	CanonicalPostID   *string    `db:"canonical_post_id" json:"canonical_post_id"`
	CurrentRevisionID *string    `db:"current_revision_id" json:"current_revision_id"`
	ETag              string     `db:"etag" json:"-"`
	LastModified      string     `db:"last_modified" json:"-"`
	LastFetchedAt     *time.Time `db:"last_fetched_at" json:"last_fetched_at"`
	Dirty             bool       `db:"dirty" json:"dirty"`
	InFeed            bool       `db:"in_feed" json:"in_feed"`
	CreatedAt         time.Time  `db:"created_at" json:"created_at"`
}

type Revision struct {
	ID           string     `db:"id" json:"id"`
	SiteID       string     `db:"site_id" json:"site_id"`
	PostID       string     `db:"post_id" json:"post_id"`
	ContentHash  string     `db:"content_hash" json:"content_hash"`
	VoiceProfile string     `db:"voice_profile" json:"voice_profile"`
	Status       string     `db:"status" json:"status"`
	Error        string     `db:"error" json:"error"`
	ChunkHashes  []string   `db:"chunk_hashes" json:"-"`
	AudioKey     string     `db:"audio_key" json:"audio_key"`
	AudioBytes   int64      `db:"audio_bytes" json:"audio_bytes"`
	DurationMS   int        `db:"duration_ms" json:"duration_ms"`
	CreatedAt    time.Time  `db:"created_at" json:"created_at"`
	ReadyAt      *time.Time `db:"ready_at" json:"ready_at"`
	SupersededAt *time.Time `db:"superseded_at" json:"superseded_at"`
}

type Segment struct {
	SiteID       string    `db:"site_id"`
	VoiceProfile string    `db:"voice_profile"`
	ChunkHash    string    `db:"chunk_hash"`
	BlobKey      string    `db:"blob_key"`
	Bytes        int64     `db:"bytes"`
	CreatedAt    time.Time `db:"created_at"`
}

type ReadySegment struct {
	Index   int    `db:"index"`
	BlobKey string `db:"blob_key"`
	Bytes   int64  `db:"bytes"`
}

const (
	SiteActive    = "active"
	SiteSuspended = "suspended"

	PostNew        = "new"
	PostOK         = "ok"
	PostRejected   = "rejected"
	PostRedirected = "redirected"

	RevisionPending = "pending"
	RevisionReady   = "ready"
	RevisionFailed  = "failed"
)

func (db *DB) CreateSite(ctx context.Context, s Site) (Site, error) {
	return one[Site](ctx, db, `
		INSERT INTO sites (slug, name, site_key, secret_hash, domains, content_selector, exclude_selectors,
			engine, voice, speed, quota_chars_per_day, max_new_posts_per_day, sitemap_url, feed_title,
			feed_description, feed_author, feed_image_url, feed_category, feed_explicit, feed_owner_email, account_id,
			pending_domains, feed_language, feed_owner_name, feed_copyright, feed_new_url, feed_block)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22,
			$23, $24, $25, $26, $27) RETURNING *`,
		s.Slug, s.Name, s.SiteKey, s.SecretHash, orEmpty(s.Domains), s.ContentSelector, orEmpty(s.ExcludeSelectors),
		s.Engine, s.Voice, s.Speed, s.QuotaCharsPerDay, s.MaxNewPostsPerDay, s.SitemapURL, s.FeedTitle,
		s.FeedDescription, s.FeedAuthor, s.FeedImageURL, s.FeedCategory, s.FeedExplicit, s.FeedOwnerEmail, s.AccountID,
		orEmpty(s.PendingDomains), s.FeedLanguage, s.FeedOwnerName, s.FeedCopyright, s.FeedNewURL, s.FeedBlock)
}

func (db *DB) UpdateSite(ctx context.Context, s Site) (Site, error) {
	return one[Site](ctx, db, `
		UPDATE sites SET name = $2, domains = $3, content_selector = $4, exclude_selectors = $5, engine = $6,
			voice = $7, speed = $8, quota_chars_per_day = $9, max_new_posts_per_day = $10, status = $11,
			site_key = $12, secret_hash = $13, sitemap_url = $14, feed_title = $15, feed_description = $16,
			feed_author = $17, feed_image_url = $18, feed_category = $19, feed_explicit = $20, feed_owner_email = $21,
			pending_domains = $22, feed_language = $23, feed_owner_name = $24, feed_copyright = $25, feed_new_url = $26,
			feed_block = $27
		WHERE id = $1 RETURNING *`,
		s.ID, s.Name, orEmpty(s.Domains), s.ContentSelector, orEmpty(s.ExcludeSelectors), s.Engine,
		s.Voice, s.Speed, s.QuotaCharsPerDay, s.MaxNewPostsPerDay, s.Status, s.SiteKey, s.SecretHash,
		s.SitemapURL, s.FeedTitle, s.FeedDescription, s.FeedAuthor, s.FeedImageURL, s.FeedCategory, s.FeedExplicit, s.FeedOwnerEmail,
		orEmpty(s.PendingDomains), s.FeedLanguage, s.FeedOwnerName, s.FeedCopyright, s.FeedNewURL, s.FeedBlock)
}

func (db *DB) VerifyDomain(ctx context.Context, siteID, domain string) error {
	return db.exec(ctx, `
		UPDATE sites SET domains = array_append(domains, $2), pending_domains = array_remove(pending_domains, $2)
		WHERE id = $1 AND $2 = ANY(pending_domains)
			AND NOT EXISTS (SELECT 1 FROM sites o WHERE o.id <> $1 AND $2 = ANY(o.domains))`, siteID, domain)
}

func (db *DB) BlobKeys(ctx context.Context, siteID string) ([]string, error) {
	rows, _ := db.Pool.Query(ctx, `
		SELECT blob_key FROM segments WHERE site_id = $1
		UNION ALL SELECT audio_key FROM revisions WHERE site_id = $1 AND audio_key <> ''`, siteID)
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (db *DB) DeleteSite(ctx context.Context, id string) error {
	return db.exec(ctx, `DELETE FROM sites WHERE id = $1`, id)
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func (db *DB) SiteByID(ctx context.Context, id string) (Site, error) {
	return one[Site](ctx, db, `SELECT * FROM sites WHERE id = $1`, id)
}

func (db *DB) SiteByKey(ctx context.Context, key string) (Site, error) {
	return one[Site](ctx, db, `SELECT * FROM sites WHERE site_key = $1`, key)
}

func (db *DB) SiteBySlug(ctx context.Context, slug string) (Site, error) {
	return one[Site](ctx, db, `SELECT * FROM sites WHERE slug = $1`, slug)
}

func (db *DB) ListSites(ctx context.Context) ([]Site, error) {
	return many[Site](ctx, db, `SELECT * FROM sites ORDER BY created_at`)
}

type SiteRow struct {
	Site
	AccountEmail string `db:"account_email" json:"account_email"`
}

func (db *DB) ListSiteRows(ctx context.Context, accountID string) ([]SiteRow, error) {
	return many[SiteRow](ctx, db, `
		SELECT s.*, COALESCE(a.email, '') AS account_email
		FROM sites s LEFT JOIN accounts a ON a.id = s.account_id
		WHERE $1 = '' OR s.account_id::text = $1 ORDER BY s.created_at`, accountID)
}

func (db *DB) ListPosts(ctx context.Context, siteID string, limit int) ([]Post, error) {
	return many[Post](ctx, db, `SELECT * FROM posts WHERE site_id = $1 ORDER BY created_at DESC LIMIT $2`, siteID, limit)
}

func (db *DB) FindOrCreatePost(ctx context.Context, siteID, url string, dailyCap int) (Post, bool, error) {
	for range 2 {
		p, err := db.PostByURL(ctx, siteID, url)
		if !errors.Is(err, ErrNoRow) {
			return p, false, err
		}
		p, err = one[Post](ctx, db, `
			INSERT INTO posts (site_id, url)
			SELECT $1, $2
			WHERE (SELECT count(*) FROM posts WHERE site_id = $1 AND created_at > now() - interval '1 day') < $3
			ON CONFLICT (site_id, url) DO NOTHING RETURNING *`, siteID, url, dailyCap)
		if !errors.Is(err, ErrNoRow) {
			return p, err == nil, err
		}
	}
	return Post{}, false, ErrCapExceeded
}

func (db *DB) PostByURL(ctx context.Context, siteID, url string) (Post, error) {
	return one[Post](ctx, db, `SELECT * FROM posts WHERE site_id = $1 AND url = $2`, siteID, url)
}

func (db *DB) PostByID(ctx context.Context, siteID, id string) (Post, error) {
	return one[Post](ctx, db, `SELECT * FROM posts WHERE site_id = $1 AND id = $2`, siteID, id)
}

func (db *DB) SavePostFetch(ctx context.Context, p Post) error {
	return db.exec(ctx, `
		UPDATE posts SET title = $3, published_at = $4, status = $5, reject_reason = $6, canonical_post_id = $7,
			etag = $8, last_modified = $9, last_fetched_at = now(), dirty = false
		WHERE site_id = $1 AND id = $2`,
		p.SiteID, p.ID, p.Title, p.PublishedAt, p.Status, p.RejectReason, p.CanonicalPostID, p.ETag, p.LastModified)
}

func (db *DB) MarkPostDirty(ctx context.Context, siteID, id string) error {
	return db.exec(ctx, `UPDATE posts SET dirty = true WHERE site_id = $1 AND id = $2`, siteID, id)
}

func (db *DB) MarkSitePostsDirty(ctx context.Context, siteID string) error {
	// Not db.exec: a site with no posts yet is not an error.
	_, err := db.Pool.Exec(ctx, `UPDATE posts SET dirty = true WHERE site_id = $1`, siteID)
	return err
}

func (db *DB) SetPostInFeed(ctx context.Context, siteID, id string, inFeed bool) error {
	return db.exec(ctx, `UPDATE posts SET in_feed = $3 WHERE site_id = $1 AND id = $2`, siteID, id, inFeed)
}

func (db *DB) FeedItems(ctx context.Context, siteID string, limit int) ([]FeedItem, error) {
	return many[FeedItem](ctx, db, `
		SELECT p.id AS post_id, p.url, p.title, p.published_at, r.ready_at, r.audio_key, r.audio_bytes, r.duration_ms
		FROM posts p JOIN revisions r ON r.id = p.current_revision_id
		WHERE p.site_id = $1 AND p.in_feed AND r.status = 'ready'
		ORDER BY COALESCE(p.published_at, r.ready_at) DESC LIMIT $2`, siteID, limit)
}

func (db *DB) FindOrCreateRevision(ctx context.Context, siteID, postID, contentHash, voiceProfile string) (Revision, error) {
	return one[Revision](ctx, db, `
		INSERT INTO revisions (site_id, post_id, content_hash, voice_profile)
		SELECT $1, id, $3, $4 FROM posts WHERE site_id = $1 AND id = $2
		ON CONFLICT (post_id, content_hash, voice_profile) DO UPDATE SET
			status = CASE WHEN revisions.status = 'failed' THEN 'pending' ELSE revisions.status END,
			error = CASE WHEN revisions.status = 'failed' THEN '' ELSE revisions.error END
		RETURNING *`, siteID, postID, contentHash, voiceProfile)
}

func (db *DB) RevisionByID(ctx context.Context, siteID, id string) (Revision, error) {
	return one[Revision](ctx, db, `SELECT * FROM revisions WHERE site_id = $1 AND id = $2`, siteID, id)
}

func (db *DB) ListRevisions(ctx context.Context, siteID string, limit int) ([]Revision, error) {
	return many[Revision](ctx, db, `SELECT * FROM revisions WHERE site_id = $1 ORDER BY created_at DESC LIMIT $2`, siteID, limit)
}

func (db *DB) SetRevisionChunks(ctx context.Context, siteID, id string, hashes []string) error {
	return db.exec(ctx, `UPDATE revisions SET chunk_hashes = $3 WHERE site_id = $1 AND id = $2`, siteID, id, hashes)
}

func (db *DB) FailRevision(ctx context.Context, siteID, id, reason string) error {
	return db.exec(ctx, `UPDATE revisions SET status = 'failed', error = $3 WHERE site_id = $1 AND id = $2 AND status = 'pending'`,
		siteID, id, reason)
}

func (db *DB) Promote(ctx context.Context, siteID, postID, revisionID, audioKey string, audioBytes int64, durationMS int) error {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if _, err := tx.Exec(ctx, `
		UPDATE revisions SET superseded_at = now()
		WHERE site_id = $1 AND id = (SELECT current_revision_id FROM posts WHERE site_id = $1 AND id = $2) AND id <> $3`,
		siteID, postID, revisionID); err != nil {
		return err
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE revisions SET status = 'ready', error = '', audio_key = $4, audio_bytes = $5, duration_ms = $6,
			ready_at = COALESCE(ready_at, now()), superseded_at = NULL
			WHERE site_id = $1 AND post_id = $2 AND id = $3`,
			[]any{siteID, postID, revisionID, audioKey, audioBytes, durationMS}},
		{`UPDATE posts SET current_revision_id = $3 WHERE site_id = $1 AND id = $2`, []any{siteID, postID, revisionID}},
	} {
		tag, err := tx.Exec(ctx, q.sql, q.args...)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrNoRow
		}
	}
	return tx.Commit(ctx)
}

func (db *DB) GetSegment(ctx context.Context, siteID, voiceProfile, chunkHash string) (Segment, error) {
	return one[Segment](ctx, db, `SELECT * FROM segments WHERE site_id = $1 AND voice_profile = $2 AND chunk_hash = $3`,
		siteID, voiceProfile, chunkHash)
}

func (db *DB) PutSegment(ctx context.Context, s Segment, chars int) error {
	tag, err := db.Pool.Exec(ctx, `
		INSERT INTO segments (site_id, voice_profile, chunk_hash, blob_key, bytes) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT DO NOTHING`, s.SiteID, s.VoiceProfile, s.ChunkHash, s.BlobKey, s.Bytes)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	_, err = db.Pool.Exec(ctx, `
		INSERT INTO usage (site_id, day, chars) VALUES ($1, current_date, $2)
		ON CONFLICT (site_id, day) DO UPDATE SET chars = usage.chars + EXCLUDED.chars`, s.SiteID, chars)
	if err != nil {
		return err
	}
	_, err = db.Pool.Exec(ctx, `
		INSERT INTO account_usage (account_id, day, chars)
		SELECT account_id, current_date, $2 FROM sites WHERE id = $1 AND account_id IS NOT NULL
		ON CONFLICT (account_id, day) DO UPDATE SET chars = account_usage.chars + EXCLUDED.chars`, s.SiteID, chars)
	return err
}

func (db *DB) UsageToday(ctx context.Context, siteID string) (int64, error) {
	var chars int64
	err := db.Pool.QueryRow(ctx, `SELECT COALESCE((SELECT chars FROM usage WHERE site_id = $1 AND day = current_date), 0)`, siteID).Scan(&chars)
	return chars, err
}

func (db *DB) ReadySegments(ctx context.Context, siteID, revisionID string) ([]ReadySegment, error) {
	return many[ReadySegment](ctx, db, `
		SELECT (c.ord - 1)::int AS index, s.blob_key, s.bytes
		FROM revisions r CROSS JOIN LATERAL unnest(r.chunk_hashes) WITH ORDINALITY AS c(hash, ord)
		JOIN segments s ON s.site_id = r.site_id AND s.voice_profile = r.voice_profile AND s.chunk_hash = c.hash
		WHERE r.site_id = $1 AND r.id = $2 ORDER BY c.ord`, siteID, revisionID)
}

type StaleRevision struct {
	ID       string `db:"id"`
	SiteID   string `db:"site_id"`
	AudioKey string `db:"audio_key"`
}

func (db *DB) StaleRevisions(ctx context.Context, before time.Time) ([]StaleRevision, error) {
	return many[StaleRevision](ctx, db, `
		SELECT r.id, r.site_id, r.audio_key FROM revisions r
		WHERE NOT EXISTS (SELECT 1 FROM posts p WHERE p.current_revision_id = r.id)
			AND NOT EXISTS (SELECT 1 FROM jobs j WHERE j.revision_id = r.id AND j.status IN ('queued', 'running'))
			AND COALESCE(r.superseded_at, r.created_at) < $1`, before)
}

func (db *DB) DeleteRevision(ctx context.Context, siteID, id string) error {
	_, err := db.Pool.Exec(ctx, `
		DELETE FROM revisions r WHERE r.site_id = $1 AND r.id = $2
			AND NOT EXISTS (SELECT 1 FROM posts p WHERE p.current_revision_id = r.id)`, siteID, id)
	return err
}

func (db *DB) OrphanSegments(ctx context.Context, before time.Time) ([]Segment, error) {
	return many[Segment](ctx, db, `
		SELECT s.* FROM segments s
		WHERE s.created_at < $1 AND NOT EXISTS (
			SELECT 1 FROM revisions r
			WHERE r.site_id = s.site_id AND r.voice_profile = s.voice_profile AND s.chunk_hash = ANY (r.chunk_hashes))`, before)
}

func (db *DB) DeleteSegment(ctx context.Context, s Segment) error {
	_, err := db.Pool.Exec(ctx, `DELETE FROM segments WHERE site_id = $1 AND voice_profile = $2 AND chunk_hash = $3`,
		s.SiteID, s.VoiceProfile, s.ChunkHash)
	return err
}
