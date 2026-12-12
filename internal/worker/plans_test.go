package worker

import (
	"strings"
	"testing"

	"github.com/SwastikGorai/PagePlayer/internal/queue"
	"github.com/SwastikGorai/PagePlayer/internal/store"
)

func (e *env) usedThisMonth(accountID string) int64 {
	e.t.Helper()
	row, err := e.db.AccountRowByID(e.ctx, accountID)
	if err != nil {
		e.t.Fatal(err)
	}
	return row.CharsThisMonth
}

func TestAccountPlanLimitsJobs(t *testing.T) {
	e := setup(t)
	account, err := e.db.CreateAccount(e.ctx, "a@example.com", "hash", store.AccountActive)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Pool.Exec(e.ctx, `UPDATE sites SET account_id = $1 WHERE id = $2`, account.ID, e.site.ID); err != nil {
		t.Fatal(err)
	}
	plan, _ := e.db.PlanByID(e.ctx, account.PlanID)
	e.page("/1", article("River town", paragraph(1), paragraph(2)))
	e.page("/2", article("Hill town", paragraph(3), paragraph(4)))

	_, jobID := e.enqueue("/1", queue.KindGenerate, 0)
	e.drain()
	if j := e.job(jobID); j.Status != queue.StatusFailed || !strings.HasPrefix(j.Error, QuotaExceeded) || !strings.Contains(j.Error, "engine") || e.tts.count() != 0 {
		t.Fatalf("job on an engine outside the plan = %+v with %d TTS calls", j, e.tts.count())
	}

	plan.Engines, plan.CharsPerMonth = nil, 100000
	if plan, _, err = e.db.SavePlan(e.ctx, plan); err != nil {
		t.Fatal(err)
	}
	post, _ := e.enqueue("/1", queue.KindGenerate, 0)
	e.drain()
	e.current(post.ID)
	used, calls := e.usedThisMonth(account.ID), e.tts.count()
	var siteChars int64
	e.db.Pool.QueryRow(e.ctx, `SELECT chars FROM usage WHERE site_id = $1`, e.site.ID).Scan(&siteChars)
	if used == 0 || used != siteChars {
		t.Fatalf("account usage %d, site usage %d", used, siteChars)
	}
	var stored int64
	e.db.Pool.QueryRow(e.ctx, `
		SELECT (SELECT sum(audio_bytes) FROM revisions WHERE site_id = $1) + (SELECT sum(bytes) FROM segments WHERE site_id = $1)`,
		e.site.ID).Scan(&stored)
	if row, _ := e.db.AccountRowByID(e.ctx, account.ID); stored == 0 || row.StoredBytes != stored {
		t.Fatalf("account stores %d bytes, its site's files add up to %d", row.StoredBytes, stored)
	}

	e.enqueue("/1", queue.KindRevalidate, 0)
	e.drain()
	if e.usedThisMonth(account.ID) != used || e.tts.count() != calls {
		t.Fatalf("a repeat cost characters: %d -> %d", used, e.usedThisMonth(account.ID))
	}

	plan.CharsPerMonth = used + 10
	if _, _, err := e.db.SavePlan(e.ctx, plan); err != nil {
		t.Fatal(err)
	}
	_, jobID = e.enqueue("/2", queue.KindGenerate, 0)
	e.drain()
	if j := e.job(jobID); j.Status != queue.StatusFailed || !strings.HasPrefix(j.Error, QuotaExceeded) || !strings.Contains(j.Error, "month") || e.tts.count() != calls {
		t.Fatalf("over-quota job = %+v, TTS calls %d -> %d", j, calls, e.tts.count())
	}

	e.db.Pool.Exec(e.ctx, `INSERT INTO account_usage (account_id, day, chars) VALUES ($1, current_date - 40, 999999)`, account.ID)
	if got := e.usedThisMonth(account.ID); got != used {
		t.Fatalf("last month's usage was counted: %d, want %d", got, used)
	}

	if _, err := e.db.Pool.Exec(e.ctx, `UPDATE accounts SET status = 'suspended' WHERE id = $1`, account.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.w.Submit.Submit(e.ctx, e.site, e.srv.URL+"/1", queue.KindGenerate, 0); err != ErrSuspended {
		t.Fatalf("a suspended account got a job: %v", err)
	}

	if _, err := e.db.Pool.Exec(e.ctx, `DELETE FROM sites WHERE id = $1`, e.site.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.usedThisMonth(account.ID); got != used {
		t.Fatalf("usage after deleting the site = %d, want %d", got, used)
	}
}

func TestOperatorSiteHasNoPlanLimits(t *testing.T) {
	e := setup(t)
	limits, err := e.db.Limits(e.ctx, e.site.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if limits.AccountID != nil || !limits.AccountActive || limits.CharsPerMonth != 0 || limits.NewPostsPerDay != 0 || !limits.Allows("anything") {
		t.Fatalf("limits = %+v", limits)
	}
}
