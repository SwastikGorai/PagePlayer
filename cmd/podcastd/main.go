package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"

	"github.com/SwastikGorai/PagePlayer/internal/config"
)

var version = "dev"

const addr = ":8080"

func main() {
	var err error
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		err = healthcheck()
	} else {
		err = serve()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "podcastd:", err)
		os.Exit(1)
	}
}

func serve() error {
	fmt.Println("podcastd", version)
	out, err := exec.Command("ffmpeg", "-version").Output()
	if err != nil {
		return fmt.Errorf("ffmpeg not available: %w", err)
	}
	line, _, _ := strings.Cut(string(out), "\n")
	fmt.Println("ffmpeg:", line)

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}
	fmt.Print("config:\n" + cfg.Redacted())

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
	fmt.Println("listening on", addr)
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
