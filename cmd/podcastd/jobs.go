package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/SwastikGorai/PagePlayer/internal/api"
	"github.com/SwastikGorai/PagePlayer/internal/extract"
	"github.com/SwastikGorai/PagePlayer/internal/queue"
	"github.com/SwastikGorai/PagePlayer/internal/worker"
)

func withApp(stderr io.Writer, name string, fn func(ctx context.Context, a *app) error) int {
	ctx, stop := signalContext()
	defer stop()
	a, err := openApp(ctx)
	if err == nil {
		defer a.db.Close()
		err = fn(ctx, a)
	}
	if err != nil {
		fmt.Fprintf(stderr, "podcastd: %s: %v\n", name, err)
		return 1
	}
	return 0
}

func enqueueCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("enqueue", flag.ContinueOnError)
	fs.SetOutput(stderr)
	slug := fs.String("site", "", "site slug (required)")
	revalidate := fs.Bool("revalidate", false, "queue a low-priority revalidate instead of a visitor job")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 || *slug == "" {
		fmt.Fprintln(stderr, "usage: podcastd enqueue --site SLUG [--revalidate] URL")
		return 2
	}
	return withApp(stderr, "enqueue", func(ctx context.Context, a *app) error {
		site, err := a.db.SiteBySlug(ctx, *slug)
		if err != nil {
			return fmt.Errorf("site %q: %w", *slug, err)
		}
		kind, priority := queue.KindGenerate, queue.PriorityVisitor
		if *revalidate {
			kind, priority = queue.KindRevalidate, queue.PriorityRevalidate
		}
		post, id, err := a.submit.Submit(ctx, site, fs.Arg(0), kind, priority)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "job:  %s\npost: %s %s\n", id, post.ID, post.URL)
		return nil
	})
}

func statusCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "usage: podcastd status JOB_ID")
		return 2
	}
	return withApp(stderr, "status", func(ctx context.Context, a *app) error {
		job, err := a.queue.Get(ctx, args[0])
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "job:      %s (%s, priority %d)\nstatus:   %s\nattempts: %d\n", job.ID, job.Kind, job.Priority, job.Status, job.Attempts)
		if job.Error != "" {
			fmt.Fprintf(stdout, "error:    %s\n", job.Error)
		}
		post, err := a.db.PostByID(ctx, job.SiteID, job.PostID)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "post:     %s (%s) %s\n", post.URL, post.Status, post.RejectReason)
		if job.RevisionID == nil {
			return nil
		}
		rev, err := a.db.RevisionByID(ctx, job.SiteID, *job.RevisionID)
		if err != nil {
			return err
		}
		segments, err := a.db.ReadySegments(ctx, job.SiteID, rev.ID)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "revision: %s (%s) %d/%d segments\n", rev.ID, rev.Status, len(segments), len(rev.ChunkHashes))
		if rev.AudioKey != "" {
			fmt.Fprintf(stdout, "audio:    %s/%s (%d bytes, %.1fs)\n", a.cfg.AudioBaseURL, rev.AudioKey, rev.AudioBytes, float64(rev.DurationMS)/1000)
		}
		return nil
	})
}

func prewarmCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("prewarm", flag.ContinueOnError)
	fs.SetOutput(stderr)
	slug := fs.String("site", "", "site slug (required)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *slug == "" {
		fmt.Fprintln(stderr, "usage: podcastd prewarm --site SLUG")
		return 2
	}
	return withApp(stderr, "prewarm", func(ctx context.Context, a *app) error {
		site, err := a.db.SiteBySlug(ctx, *slug)
		if err != nil {
			return fmt.Errorf("site %q: %w", *slug, err)
		}
		res, err := worker.Prewarm(ctx, a.submit, &extract.Fetcher{AllowPrivate: a.cfg.AllowPrivateFetch}, site)
		slots := 0
		for _, e := range a.cfg.TTSEndpoints {
			if e.Engine == site.Engine {
				slots += e.Concurrency
			}
		}
		fmt.Fprintf(stdout, "queued %d, skipped %d, rejected %d, cap reached: %v\nexpect about %v of synthesis on %d slot(s), assuming RTF 0.5 and 10-minute articles\n",
			res.Queued, res.Skipped, res.Rejected, res.CapReached, res.Estimate(slots), max(slots, 1))
		return err
	})
}

func doctorCmd(stdout, stderr io.Writer) int {
	return withApp(stderr, "doctor", func(ctx context.Context, a *app) error {
		h := api.Check(ctx, a.db, a.blobs, a.pool(ctx), version)
		fmt.Fprintf(stdout, "database:   %s\nblob store: %s\nffmpeg:     %s\n", h.Database, h.BlobStore, h.FFmpeg)
		for _, e := range h.TTS {
			state := "ok"
			if !e.Ready {
				state = e.Error
			}
			fmt.Fprintf(stdout, "tts %s (%s): %s\n", e.URL, e.Engine, state)
		}
		if failing := h.Failing(); len(failing) > 0 {
			return fmt.Errorf("%d failing: %s", len(failing), strings.Join(failing, "; "))
		}
		return nil
	})
}

func sweepCmd(stdout, stderr io.Writer) int {
	return withApp(stderr, "sweep", func(ctx context.Context, a *app) error {
		res, err := worker.Sweep(ctx, a.db, a.queue, a.blobs, a.retention())
		fmt.Fprintf(stdout, "deleted %d finished jobs, %d revisions and %d segments\n", res.Jobs, res.Revisions, res.Segments)
		return err
	})
}
