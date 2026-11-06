package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"

	"github.com/SwastikGorai/PagePlayer/internal/config"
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

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}
	fmt.Fprint(out, "config:\n"+cfg.Redacted())

	http.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "ok")
	})
	srv := &http.Server{Addr: addr}
	go func() {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		<-ctx.Done()
		srv.Shutdown(context.Background())
	}()
	fmt.Fprintln(out, "listening on", addr)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}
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
