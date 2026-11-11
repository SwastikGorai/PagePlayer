package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os/exec"
	"strings"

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
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		a.worker(a.pool(ctx), log).Run(ctx, queue.Listen(ctx, a.cfg.DatabaseURL.Reveal()))
	}()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "ok")
	})
	srv := &http.Server{Addr: addr, Handler: mux}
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
