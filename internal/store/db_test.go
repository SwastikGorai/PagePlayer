package store_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/store"
	"github.com/SwastikGorai/PagePlayer/internal/store/storetest"
)

var ctx = context.Background()

func TestMigrateIsRepeatable(t *testing.T) {
	db, _ := storetest.Open(t)
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := db.Migrate(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}

func TestSiteIsolation(t *testing.T) {
	db, _ := storetest.Open(t)
	a, b := storetest.Site(t, db, "a"), storetest.Site(t, db, "b")
	post, created, err := db.FindOrCreatePost(ctx, a.ID, "https://a.test/1", 10)
	if err != nil || !created {
		t.Fatal(created, err)
	}
	rev, err := db.FindOrCreateRevision(ctx, a.ID, post.ID, "hash", "vp")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.PutSegment(ctx, store.Segment{SiteID: a.ID, VoiceProfile: "vp", ChunkHash: "c", BlobKey: "k", Bytes: 1}, 5); err != nil {
		t.Fatal(err)
	}

	denied := map[string]error{
		"read post":      second(db.PostByID(ctx, b.ID, post.ID)),
		"read post url":  second(db.PostByURL(ctx, b.ID, post.URL)),
		"read revision":  second(db.RevisionByID(ctx, b.ID, rev.ID)),
		"read segment":   second(db.GetSegment(ctx, b.ID, "vp", "c")),
		"new revision":   second(db.FindOrCreateRevision(ctx, b.ID, post.ID, "other", "vp")),
		"mark dirty":     db.MarkPostDirty(ctx, b.ID, post.ID),
		"feed toggle":    db.SetPostInFeed(ctx, b.ID, post.ID, false),
		"fail revision":  db.FailRevision(ctx, b.ID, rev.ID, "x"),
		"set chunks":     db.SetRevisionChunks(ctx, b.ID, rev.ID, []string{"x"}),
		"promote":        db.Promote(ctx, b.ID, post.ID, rev.ID, "k", 1, 1),
		"save the fetch": db.SavePostFetch(ctx, store.Post{SiteID: b.ID, ID: post.ID, Status: store.PostRejected}),
	}
	for name, err := range denied {
		if !errors.Is(err, store.ErrNoRow) {
			t.Errorf("%s across sites: %v", name, err)
		}
	}
	if segs, err := db.ReadySegments(ctx, b.ID, rev.ID); err != nil || len(segs) != 0 {
		t.Errorf("ready segments across sites: %v, %v", segs, err)
	}
	if n, _ := db.UsageToday(ctx, b.ID); n != 0 {
		t.Errorf("usage leaked across sites: %d", n)
	}
	if n, _ := db.UsageToday(ctx, a.ID); n != 5 {
		t.Errorf("usage = %d, want 5", n)
	}
	got, err := db.PostByID(ctx, a.ID, post.ID)
	if err != nil || got.Dirty || !got.InFeed || got.Status != store.PostNew || got.CurrentRevisionID != nil {
		t.Fatalf("site B changed site A's post: %+v, %v", got, err)
	}
}

func second[T any](_ T, err error) error { return err }

func TestConcurrentRevisionFindOrCreate(t *testing.T) {
	db, _ := storetest.Open(t)
	site := storetest.Site(t, db, "a")
	post, _, err := db.FindOrCreatePost(ctx, site.ID, "https://a.test/1", 10)
	if err != nil {
		t.Fatal(err)
	}
	ids := make(chan string, 20)
	for range 20 {
		go func() {
			rev, err := db.FindOrCreateRevision(ctx, site.ID, post.ID, "hash", "vp")
			if err != nil {
				t.Error(err)
			}
			ids <- rev.ID
		}()
	}
	first := <-ids
	for range 19 {
		if id := <-ids; id != first {
			t.Fatalf("two revisions: %s and %s", first, id)
		}
	}
	revs, _ := db.ListRevisions(ctx, site.ID, 100)
	if len(revs) != 1 {
		t.Fatalf("%d revisions, want 1", len(revs))
	}
}

func TestNewPostCap(t *testing.T) {
	db, _ := storetest.Open(t)
	site := storetest.Site(t, db, "a")
	for i, url := range []string{"https://a.test/1", "https://a.test/2", "https://a.test/3"} {
		_, _, err := db.FindOrCreatePost(ctx, site.ID, url, 2)
		if (i < 2) != (err == nil) || (i == 2 && !errors.Is(err, store.ErrCapExceeded)) {
			t.Fatalf("post %d: %v", i, err)
		}
	}
	if _, created, err := db.FindOrCreatePost(ctx, site.ID, "https://a.test/1", 2); err != nil || created {
		t.Fatalf("an existing post must still resolve at the cap: %v", err)
	}
}

func TestPromotionIsAtomic(t *testing.T) {
	db, _ := storetest.Open(t)
	site := storetest.Site(t, db, "a")
	post, _, _ := db.FindOrCreatePost(ctx, site.ID, "https://a.test/1", 10)
	other, _, _ := db.FindOrCreatePost(ctx, site.ID, "https://a.test/2", 10)
	v1, _ := db.FindOrCreateRevision(ctx, site.ID, post.ID, "h1", "vp")
	if err := db.Promote(ctx, site.ID, post.ID, v1.ID, "rev/1.mp3", 10, 100); err != nil {
		t.Fatal(err)
	}
	stray, _ := db.FindOrCreateRevision(ctx, site.ID, other.ID, "h2", "vp")
	if _, err := db.Pool.Exec(ctx, `UPDATE revisions SET post_id = $1 WHERE id = $2`, post.ID, stray.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `ALTER TABLE posts ADD CONSTRAINT no_switch CHECK (current_revision_id <> '`+stray.ID+`')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Promote(ctx, site.ID, post.ID, stray.ID, "rev/2.mp3", 20, 200); err == nil {
		t.Fatal("promotion should have failed at its last step")
	}
	p, _ := db.PostByID(ctx, site.ID, post.ID)
	old, _ := db.RevisionByID(ctx, site.ID, v1.ID)
	failed, _ := db.RevisionByID(ctx, site.ID, stray.ID)
	if *p.CurrentRevisionID != v1.ID || old.SupersededAt != nil || failed.Status != store.RevisionPending || failed.AudioKey != "" {
		t.Fatalf("a failed promotion left changes behind: post %+v old %+v new %+v", p, old, failed)
	}

	v2, _ := db.FindOrCreateRevision(ctx, site.ID, post.ID, "h3", "vp")
	if err := db.Promote(ctx, site.ID, post.ID, v2.ID, "rev/3.mp3", 30, 300); err != nil {
		t.Fatal(err)
	}
	p, _ = db.PostByID(ctx, site.ID, post.ID)
	old, _ = db.RevisionByID(ctx, site.ID, v1.ID)
	if *p.CurrentRevisionID != v2.ID || old.SupersededAt == nil {
		t.Fatalf("promotion did not switch: %+v %+v", p, old)
	}
}

func TestCleanupKeepsWhatIsInUse(t *testing.T) {
	db, _ := storetest.Open(t)
	site := storetest.Site(t, db, "a")
	post, _, _ := db.FindOrCreatePost(ctx, site.ID, "https://a.test/1", 10)
	seg := func(vp, hash string) {
		if err := db.PutSegment(ctx, store.Segment{SiteID: site.ID, VoiceProfile: vp, ChunkHash: hash, BlobKey: vp + "/" + hash, Bytes: 1}, 1); err != nil {
			t.Fatal(err)
		}
	}
	old, _ := db.FindOrCreateRevision(ctx, site.ID, post.ID, "h1", "old")
	db.SetRevisionChunks(ctx, site.ID, old.ID, []string{"a", "b"})
	seg("old", "a")
	seg("old", "b")
	db.Promote(ctx, site.ID, post.ID, old.ID, "rev/old.mp3", 1, 1)
	cur, _ := db.FindOrCreateRevision(ctx, site.ID, post.ID, "h1", "new")
	db.SetRevisionChunks(ctx, site.ID, cur.ID, []string{"a", "c"})
	seg("new", "a")
	seg("new", "c")
	db.Promote(ctx, site.ID, post.ID, cur.ID, "rev/new.mp3", 1, 1)

	future := time.Now().Add(time.Hour)
	if stale, _ := db.StaleRevisions(ctx, time.Now().Add(-time.Hour)); len(stale) != 0 {
		t.Fatalf("a revision inside the retention window is stale: %+v", stale)
	}
	if orphans, _ := db.OrphanSegments(ctx, future); len(orphans) != 0 {
		t.Fatalf("segments of kept revisions are orphans: %+v", orphans)
	}
	stale, err := db.StaleRevisions(ctx, future)
	if err != nil || len(stale) != 1 || stale[0].ID != old.ID || stale[0].AudioKey != "rev/old.mp3" {
		t.Fatalf("stale = %+v, %v", stale, err)
	}
	if err := db.DeleteRevision(ctx, site.ID, cur.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.RevisionByID(ctx, site.ID, cur.ID); err != nil {
		t.Fatal("the current revision was deleted")
	}
	if err := db.DeleteRevision(ctx, site.ID, old.ID); err != nil {
		t.Fatal(err)
	}
	orphans, err := db.OrphanSegments(ctx, future)
	if err != nil || len(orphans) != 2 || orphans[0].VoiceProfile != "old" || orphans[1].VoiceProfile != "old" {
		t.Fatalf("orphans = %+v, %v", orphans, err)
	}
	for _, o := range orphans {
		if err := db.DeleteSegment(ctx, o); err != nil {
			t.Fatal(err)
		}
	}
	if segs, _ := db.ReadySegments(ctx, site.ID, cur.ID); len(segs) != 2 || segs[0].Index != 0 || segs[1].BlobKey != "new/c" {
		t.Fatalf("current segments = %+v", segs)
	}
}
