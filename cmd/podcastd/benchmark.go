package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/bench"
	"github.com/SwastikGorai/PagePlayer/internal/tts"
)

var benchmarkReadyWait = 30 * time.Second

func benchmarkCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("benchmark", flag.ContinueOnError)
	fs.SetOutput(stderr)
	endpoint := fs.String("endpoint", "", "sidecar base URL, absolute http(s) (required)")
	cores := fs.Int("cores", 0, "CPU cores available on the sidecar box (required)")
	samplePath := fs.String("sample", "", "text file to synthesize; empty uses the embedded sample")
	repeat := fs.Int("repeat", 3, "timed repetitions of each measurement")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	u, err := url.Parse(*endpoint)
	if err != nil || *endpoint == "" || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		*cores <= 0 || *repeat <= 0 {
		fmt.Fprintln(stderr, "podcastd: benchmark needs --endpoint (absolute http(s) URL), --cores > 0 and --repeat > 0")
		fs.Usage()
		return 2
	}

	sample := ""
	if *samplePath != "" {
		b, err := os.ReadFile(*samplePath)
		if err != nil {
			fmt.Fprintf(stderr, "podcastd: benchmark: %v\n", err)
			return 1
		}
		sample = string(b)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	readyCtx, cancelReady := context.WithTimeout(ctx, benchmarkReadyWait)
	client, err := tts.NewClient(readyCtx, *endpoint, tts.ClientOptions{})
	cancelReady()
	if err != nil {
		if ctx.Err() != nil {
			fmt.Fprintln(stderr, "podcastd: benchmark interrupted")
			return 1
		}
		fmt.Fprintf(stderr, "podcastd: benchmark: sidecar at %s not reachable or not ready: %v\n", *endpoint, err)
		return 1
	}

	rep, err := bench.Run(ctx, client, sample, *repeat, *cores, stderr)
	if err != nil {
		if ctx.Err() != nil {
			fmt.Fprintln(stderr, "podcastd: benchmark interrupted")
			return 1
		}
		fmt.Fprintf(stderr, "podcastd: %v\n", err)
		return 1
	}
	rep.WriteTable(stdout)
	return 0
}
