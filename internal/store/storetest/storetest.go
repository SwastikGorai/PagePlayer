package storetest

import (
	"context"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/SwastikGorai/PagePlayer/internal/store"
)

var unsafe = regexp.MustCompile(`[^a-z0-9]+`)

func Open(t *testing.T) (*store.DB, string) {
	t.Helper()
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	schema := "t_" + strings.Trim(unsafe.ReplaceAllString(strings.ToLower(t.Name()), "_"), "_")
	if len(schema) > 60 {
		schema = schema[:60]
	}
	conn, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE; CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := store.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	return db, u.String()
}

func Site(t *testing.T, db *store.DB, slug string) store.Site {
	t.Helper()
	s, err := db.CreateSite(context.Background(), store.Site{
		Slug: slug, Name: slug, SiteKey: "pk_" + slug, SecretHash: "hash-" + slug,
		Domains: []string{"127.0.0.1"}, Engine: "fake", Speed: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}
