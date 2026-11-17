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
	"github.com/SwastikGorai/PagePlayer/internal/queue"
)

const (
	addr      = ":8080"
	adminAddr = ":8081"
)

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

	handlers := api.NewHandlers(a.service(pool), log)
	routes := api.RouterConfig{AdminToken: a.cfg.AdminToken.Reveal(), TrustProxy: a.cfg.TrustProxyHeaders}
	servers := []*http.Server{
		{Addr: addr, Handler: api.NewRouter(handlers, routes, log), ReadHeaderTimeout: 10 * time.Second},
		{Addr: adminAddr, Handler: api.NewAdminRouter(handlers, routes, log), ReadHeaderTimeout: 10 * time.Second},
	}
	failed := make(chan error, len(servers))
	for _, srv := range servers {
		go func() { failed <- srv.ListenAndServe() }()
	}
	fmt.Fprintln(out, "listening on", addr, "and, for the console and the admin API,", adminAddr)
	select {
	case err = <-failed:
	case <-ctx.Done():
		err = nil
	}
	stop()
	for _, srv := range servers {
		srv.Shutdown(context.Background())
	}
	<-workerDone
	return err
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
