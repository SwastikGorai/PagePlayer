package queue

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	channel = "jobs_queued"

	KindGenerate   = "generate"
	KindRevalidate = "revalidate"

	PriorityVisitor    = 0
	PriorityRevalidate = 10
	PriorityPrewarm    = 20

	StatusQueued  = "queued"
	StatusRunning = "running"
	StatusDone    = "done"
	StatusFailed  = "failed"
)

var (
	ErrNoJob     = errors.New("queue: no job")
	ErrLeaseLost = errors.New("queue: lease lost")
)

type Job struct {
	ID           string     `db:"id" json:"id"`
	SiteID       string     `db:"site_id" json:"site_id"`
	PostID       string     `db:"post_id" json:"post_id"`
	VoiceProfile string     `db:"voice_profile" json:"voice_profile"`
	Engine       string     `db:"engine" json:"engine"`
	Kind         string     `db:"kind" json:"kind"`
	Priority     int        `db:"priority" json:"priority"`
	Status       string     `db:"status" json:"status"`
	Error        string     `db:"error" json:"error"`
	RevisionID   *string    `db:"revision_id" json:"revision_id"`
	Attempts     int        `db:"attempts" json:"attempts"`
	RunAfter     time.Time  `db:"run_after" json:"run_after"`
	LeaseUntil   *time.Time `db:"lease_until" json:"-"`
	WorkerID     string     `db:"worker_id" json:"-"`
	CreatedAt    time.Time  `db:"created_at" json:"created_at"`
	FinishedAt   *time.Time `db:"finished_at" json:"finished_at"`
}

type Queue struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Queue {
	return &Queue{pool: pool}
}

func (q *Queue) one(ctx context.Context, sql string, args ...any) (Job, error) {
	rows, _ := q.pool.Query(ctx, sql, args...)
	j, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[Job])
	if errors.Is(err, pgx.ErrNoRows) {
		return j, ErrNoJob
	}
	return j, err
}

func (q *Queue) Enqueue(ctx context.Context, j Job) (string, bool, error) {
	for range 3 {
		var id string
		err := q.pool.QueryRow(ctx, `
			WITH ins AS (
				INSERT INTO jobs (site_id, post_id, voice_profile, engine, kind, priority)
				VALUES ($1, $2, $3, $4, $5, $6)
				ON CONFLICT (post_id, voice_profile) WHERE status IN ('queued', 'running') DO NOTHING
				RETURNING id)
			SELECT id, pg_notify('`+channel+`', $4) FROM ins`,
			j.SiteID, j.PostID, j.VoiceProfile, j.Engine, j.Kind, j.Priority).Scan(&id, nil)
		if err == nil {
			return id, true, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return "", false, err
		}
		err = q.pool.QueryRow(ctx, `
			UPDATE jobs SET priority = LEAST(priority, $3)
			WHERE post_id = $1 AND voice_profile = $2 AND status IN ('queued', 'running') RETURNING id`,
			j.PostID, j.VoiceProfile, j.Priority).Scan(&id)
		if err == nil {
			return id, false, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return "", false, err
		}
	}
	return "", false, fmt.Errorf("queue: could not enqueue a job for post %s", j.PostID)
}

func (q *Queue) Claim(ctx context.Context, engine, workerID string, lease time.Duration) (Job, error) {
	return q.one(ctx, `
		WITH picked AS (
			UPDATE jobs SET status = 'running', lease_until = now() + make_interval(secs => $3), worker_id = $2,
				attempts = attempts + 1
			WHERE id = (
				SELECT j.id FROM jobs j JOIN sites s ON s.id = j.site_id LEFT JOIN accounts a ON a.id = s.account_id
				WHERE j.engine = $1
					AND ((j.status = 'queued' AND j.run_after <= now()) OR (j.status = 'running' AND j.lease_until < now()))
				ORDER BY j.priority, a.served_at NULLS FIRST, j.created_at
				FOR UPDATE OF j SKIP LOCKED LIMIT 1)
			RETURNING *),
		served AS (
			UPDATE accounts SET served_at = clock_timestamp()
			WHERE id = (SELECT s.account_id FROM sites s JOIN picked ON picked.site_id = s.id))
		SELECT * FROM picked`, engine, workerID, lease.Seconds())
}

func (q *Queue) owned(ctx context.Context, sql string, args ...any) error {
	tag, err := q.pool.Exec(ctx, sql+` WHERE id = $1 AND worker_id = $2 AND status = 'running' AND lease_until > now()`, args...)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrLeaseLost
	}
	return err
}

func (q *Queue) Renew(ctx context.Context, id, workerID string, lease time.Duration) error {
	return q.owned(ctx, `UPDATE jobs SET lease_until = now() + make_interval(secs => $3)`, id, workerID, lease.Seconds())
}

func (q *Queue) SetRevision(ctx context.Context, id, workerID, revisionID string) error {
	return q.owned(ctx, `UPDATE jobs SET revision_id = $3`, id, workerID, revisionID)
}

func (q *Queue) Complete(ctx context.Context, id, workerID string) error {
	return q.owned(ctx, `UPDATE jobs SET status = 'done', error = '', finished_at = now(), lease_until = NULL`, id, workerID)
}

func (q *Queue) Fail(ctx context.Context, id, workerID, reason string) error {
	return q.owned(ctx, `UPDATE jobs SET status = 'failed', error = $3, finished_at = now(), lease_until = NULL`, id, workerID, reason)
}

func (q *Queue) Retry(ctx context.Context, id, workerID, reason string, backoff time.Duration) error {
	return q.owned(ctx, `
		UPDATE jobs SET status = 'queued', error = $3, run_after = now() + make_interval(secs => $4), lease_until = NULL,
			worker_id = ''`, id, workerID, reason, backoff.Seconds())
}

func (q *Queue) Requeue(ctx context.Context, id, workerID string) error {
	return q.owned(ctx, `UPDATE jobs SET status = 'queued', attempts = attempts - 1, lease_until = NULL, worker_id = ''`, id, workerID)
}

func (q *Queue) HigherPriorityWaiting(ctx context.Context, engine string, priority int) (bool, error) {
	var waiting bool
	err := q.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM jobs WHERE status = 'queued' AND engine = $1 AND priority < $2 AND run_after <= now())`,
		engine, priority).Scan(&waiting)
	return waiting, err
}

func (q *Queue) Get(ctx context.Context, id string) (Job, error) {
	return q.one(ctx, `SELECT * FROM jobs WHERE id = $1`, id)
}

func (q *Queue) Latest(ctx context.Context, siteID, postID string) (Job, error) {
	return q.one(ctx, `
		SELECT * FROM jobs WHERE site_id = $1 AND post_id = $2
		ORDER BY (status IN ('queued', 'running')) DESC, created_at DESC LIMIT 1`, siteID, postID)
}

func (q *Queue) ListBySite(ctx context.Context, siteID string, limit int) ([]Job, error) {
	rows, _ := q.pool.Query(ctx, `SELECT * FROM jobs WHERE site_id = $1 ORDER BY created_at DESC LIMIT $2`, siteID, limit)
	return pgx.CollectRows(rows, pgx.RowToStructByName[Job])
}

func (q *Queue) DeleteFinished(ctx context.Context, before time.Time) (int64, error) {
	tag, err := q.pool.Exec(ctx, `DELETE FROM jobs WHERE status IN ('done', 'failed') AND finished_at < $1`, before)
	return tag.RowsAffected(), err
}

func Listen(ctx context.Context, connString string) <-chan struct{} {
	wake := make(chan struct{}, 1)
	go func() {
		defer close(wake)
		for ctx.Err() == nil {
			conn, err := pgx.Connect(ctx, connString)
			if err == nil {
				_, err = conn.Exec(ctx, "LISTEN "+channel)
				for err == nil {
					if _, err = conn.WaitForNotification(ctx); err == nil {
						select {
						case wake <- struct{}{}:
						default:
						}
					}
				}
				conn.Close(context.WithoutCancel(ctx))
			}
			select {
			case <-ctx.Done():
			case <-time.After(5 * time.Second):
			}
		}
	}()
	return wake
}
