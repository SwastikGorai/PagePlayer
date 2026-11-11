package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/api"
	"github.com/SwastikGorai/PagePlayer/internal/extract"
	"github.com/SwastikGorai/PagePlayer/internal/queue"
)

const addr = ":8080"

func serve(out io.Writer) error {
	fmt.Fprintln(out, "podcastd", version)
	v, err := exec.Command("ffmpeg", "-version").Output()
	if err != nil {
		return fmt.Errorf("ffmpeg not available: %w", err)
	}
	line, _, _ := strings.Cut(string(v), "\n")
	fmt.Fprintln(out, "ffmpeg:", line)

	ctx, stop := signalContext()
	defer stop()
	a, err := openApp(ctx)
	if err != nil {
		return err
	}
	defer a.db.Close()
	fmt.Fprint(out, "config:\n"+a.cfg.Redacted())

	log := slog.New(slog.NewJSONHandler(out, nil))
	if a.cfg.AdminToken == "" {
		fmt.Fprintln(out, "ADMIN_TOKEN is not set: the admin API is disabled")
	}
	pool := a.pool(ctx)
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		a.worker(pool, log).Run(ctx, queue.Listen(ctx, a.cfg.DatabaseURL.Reveal()))
	}()

	handler := (&api.Server{
		DB: a.db, Queue: a.queue, Blobs: a.blobs, Submit: a.submit, Pool: pool, Log: log,
		Fetcher: &extract.Fetcher{AllowPrivate: a.cfg.AllowPrivateFetch},
		Cfg: api.Config{
			PublicBaseURL: a.cfg.PublicBaseURL,
			AudioBaseURL:  a.cfg.AudioBaseURL, PlaybackMode: a.cfg.PlaybackMode, RevalidateTTL: a.cfg.RevalidateTTL,
			AdminToken: a.cfg.AdminToken.Reveal(), TrustProxy: a.cfg.TrustProxyHeaders, Version: version,
		},
	}).Handler()
	srv := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		srv.Shutdown(context.Background())
	}()
	fmt.Fprintln(out, "listening on", addr)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}
	<-workerDone
	return nil
}

func healthcheck() error {
	resp, err := http.Get("http://127.0.0.1" + addr + "/healthz")
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthz: %s", resp.Status)
	}
	return nil
}
