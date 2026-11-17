package queue_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/queue"
	"github.com/SwastikGorai/PagePlayer/internal/store"
	"github.com/SwastikGorai/PagePlayer/internal/store/storetest"
)

var ctx = context.Background()

func setup(t *testing.T) (*store.DB, *queue.Queue, store.Site, string) {
	db, url := storetest.Open(t)
	return db, queue.New(db.Pool), storetest.Site(t, db, "a"), url
}

func job(t *testing.T, db *store.DB, site store.Site, n, priority int) queue.Job {
	t.Helper()
	post, _, err := db.FindOrCreatePost(ctx, site.ID, fmt.Sprintf("https://a.test/%d", n), 1000)
	if err != nil {
		t.Fatal(err)
	}
	return queue.Job{SiteID: site.ID, PostID: post.ID, VoiceProfile: "fake::1", Engine: "fake", Kind: queue.KindGenerate, Priority: priority}
}

func TestConcurrentEnqueuesShareOneJob(t *testing.T) {
	db, q, site, _ := setup(t)
	j := job(t, db, site, 1, 5)
	ids := make(chan string, 20)
	created := make(chan bool, 20)
	for range 20 {
		go func() {
			id, isNew, err := q.Enqueue(ctx, j)
			if err != nil {
				t.Error(err)
			}
			ids <- id
			created <- isNew
		}()
	}
	first, news := <-ids, 0
	for i := range 20 {
		if i > 0 {
			if id := <-ids; id != first {
				t.Fatalf("callers got different jobs: %s, %s", first, id)
			}
		}
		if <-created {
			news++
		}
	}
	jobs, _ := q.ListBySite(ctx, site.ID, 100)
	if len(jobs) != 1 || news != 1 {
		t.Fatalf("%d jobs and %d creations, want 1 and 1", len(jobs), news)
	}

	j.Priority = queue.PriorityVisitor
	if id, isNew, err := q.Enqueue(ctx, j); err != nil || isNew || id != first {
		t.Fatal(id, isNew, err)
	}
	if got, _ := q.Get(ctx, first); got.Priority != queue.PriorityVisitor {
		t.Fatalf("a visitor did not raise the shared job's priority: %d", got.Priority)
	}
}

func TestWorkersNeverShareAJob(t *testing.T) {
	db, q, site, _ := setup(t)
	for i := range 10 {
		if _, _, err := q.Enqueue(ctx, job(t, db, site, i, 0)); err != nil {
			t.Fatal(err)
		}
	}
	var mu sync.Mutex
	seen := map[string]int{}
	var wg sync.WaitGroup
	for w := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				j, err := q.Claim(ctx, "fake", fmt.Sprint("w", w), time.Minute)
				if errors.Is(err, queue.ErrNoJob) {
					return
				}
				if err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				seen[j.ID]++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if len(seen) != 10 {
		t.Fatalf("claimed %d jobs, want 10", len(seen))
	}
	for id, n := range seen {
		if n != 1 {
			t.Fatalf("job %s claimed %d times", id, n)
		}
	}
	if _, err := q.Claim(ctx, "other-engine", "w", time.Minute); !errors.Is(err, queue.ErrNoJob) {
		t.Fatalf("claim for another engine: %v", err)
	}
}

func TestLeases(t *testing.T) {
	db, q, site, _ := setup(t)
	q.Enqueue(ctx, job(t, db, site, 1, 0))
	q.Enqueue(ctx, job(t, db, site, 2, 0))

	dead, err := q.Claim(ctx, "fake", "dead", 300*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	live, err := q.Claim(ctx, "fake", "live", 300*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	for range 4 {
		time.Sleep(150 * time.Millisecond)
		if err := q.Renew(ctx, live.ID, "live", 300*time.Millisecond); err != nil {
			t.Fatalf("a live worker lost its lease: %v", err)
		}
	}
	if err := q.Renew(ctx, dead.ID, "dead", time.Minute); !errors.Is(err, queue.ErrLeaseLost) {
		t.Fatalf("renewing an expired lease: %v", err)
	}
	if err := q.Complete(ctx, dead.ID, "dead"); !errors.Is(err, queue.ErrLeaseLost) {
		t.Fatalf("completing with an expired lease: %v", err)
	}
	again, err := q.Claim(ctx, "fake", "rescuer", time.Minute)
	if err != nil || again.ID != dead.ID || again.Attempts != 2 {
		t.Fatalf("reclaim = %+v, %v", again, err)
	}
	if _, err := q.Claim(ctx, "fake", "thief", time.Minute); !errors.Is(err, queue.ErrNoJob) {
		t.Fatalf("a live worker's job was claimed: %v", err)
	}
	if err := q.Complete(ctx, again.ID, "dead"); !errors.Is(err, queue.ErrLeaseLost) {
		t.Fatalf("the old owner overwrote the new owner's job: %v", err)
	}
	if err := q.Complete(ctx, again.ID, "rescuer"); err != nil {
		t.Fatal(err)
	}
	if err := q.Complete(ctx, live.ID, "live"); err != nil {
		t.Fatal(err)
	}
}

func TestRunningJobsHoldNoConnection(t *testing.T) {
	db, q, site, _ := setup(t)
	n := int(db.Pool.Config().MaxConns)
	for i := range n {
		q.Enqueue(ctx, job(t, db, site, i, 0))
		if _, err := q.Claim(ctx, "fake", "w", time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	if stat := db.Pool.Stat(); stat.AcquiredConns() != 0 {
		t.Fatalf("%d running jobs hold %d connections", n, stat.AcquiredConns())
	}
	var idle int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE state = 'idle in transaction' AND datname = current_database()`).Scan(&idle); err != nil || idle != 0 {
		t.Fatalf("%d sessions idle in transaction, %v", idle, err)
	}
}

func TestNotifyWakesAListener(t *testing.T) {
	db, q, site, url := setup(t)
	lctx, cancel := context.WithCancel(ctx)
	defer cancel()
	wake := queue.Listen(lctx, url)
	for ready := false; !ready; {
		db.Pool.Exec(ctx, "NOTIFY jobs_queued")
		select {
		case <-wake:
			ready = true
		case <-time.After(200 * time.Millisecond):
		}
	}
	time.Sleep(300 * time.Millisecond)
	select {
	case <-wake:
	default:
	}
	start := time.Now()
	if _, _, err := q.Enqueue(ctx, job(t, db, site, 1, 0)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-wake:
		if d := time.Since(start); d > time.Second {
			t.Fatalf("wake-up took %v", d)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no wake-up after NOTIFY")
	}
}

func TestRequeueRetryAndPriority(t *testing.T) {
	db, q, site, _ := setup(t)
	q.Enqueue(ctx, job(t, db, site, 1, queue.PriorityPrewarm))
	low, err := q.Claim(ctx, "fake", "w", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if waiting, _ := q.HigherPriorityWaiting(ctx, "fake", low.Priority); waiting {
		t.Fatal("nothing should be waiting yet")
	}
	highID, _, _ := q.Enqueue(ctx, job(t, db, site, 2, queue.PriorityVisitor))
	if waiting, err := q.HigherPriorityWaiting(ctx, "fake", low.Priority); err != nil || !waiting {
		t.Fatal("a visitor job is waiting", err)
	}
	if err := q.Requeue(ctx, low.ID, "w"); err != nil {
		t.Fatal(err)
	}
	next, _ := q.Claim(ctx, "fake", "w", time.Minute)
	if next.ID != highID {
		t.Fatal("the higher-priority job was not claimed first")
	}
	resumed, _ := q.Claim(ctx, "fake", "w", time.Minute)
	if resumed.ID != low.ID || resumed.Attempts != 1 {
		t.Fatalf("requeue counted an attempt: %+v", resumed)
	}

	if err := q.Retry(ctx, resumed.ID, "w", "tts down", time.Hour); err != nil {
		t.Fatal(err)
	}
	q.Complete(ctx, next.ID, "w")
	if _, err := q.Claim(ctx, "fake", "w", time.Minute); !errors.Is(err, queue.ErrNoJob) {
		t.Fatalf("a job in backoff was claimed: %v", err)
	}
	if n, err := q.DeleteFinished(ctx, time.Now().Add(time.Hour)); err != nil || n != 1 {
		t.Fatalf("deleted %d finished jobs, %v", n, err)
	}
	if left, _ := q.ListBySite(ctx, site.ID, 10); len(left) != 1 || left[0].Status != queue.StatusQueued || left[0].Error != "tts down" {
		t.Fatalf("left = %+v", left)
	}
}

func TestAccountsTakeTurns(t *testing.T) {
	db, q, own, _ := setup(t)
	owner := map[string]string{own.ID: "operator"}
	sites := map[string]store.Site{}
	for _, name := range []string{"busy", "small"} {
		acct, err := db.CreateAccount(ctx, name+"@example.com", "hash", store.AccountActive)
		if err != nil {
			t.Fatal(err)
		}
		site, err := db.CreateSite(ctx, store.Site{
			Slug: name, Name: name, SiteKey: "pk_" + name, SecretHash: "hash-" + name,
			Domains: []string{"127.0.0.1"}, Engine: "fake", Speed: 1, AccountID: &acct.ID,
		})
		if err != nil {
			t.Fatal(err)
		}
		sites[name], owner[site.ID] = site, name
	}
	n := 0
	add := func(site store.Site, count, priority int) {
		for range count {
			n++
			if _, _, err := q.Enqueue(ctx, job(t, db, site, n, priority)); err != nil {
				t.Fatal(err)
			}
		}
	}
	add(sites["busy"], 4, queue.PriorityPrewarm)
	add(sites["small"], 2, queue.PriorityPrewarm)
	add(own, 1, queue.PriorityPrewarm)
	add(sites["busy"], 1, queue.PriorityVisitor)

	var got []string
	for {
		j, err := q.Claim(ctx, "fake", "w", time.Minute)
		if errors.Is(err, queue.ErrNoJob) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, owner[j.SiteID])
	}
	want := "[busy small operator busy small busy busy busy]"
	if fmt.Sprint(got) != want {
		t.Fatalf("claim order %v, want %s", got, want)
	}
}
