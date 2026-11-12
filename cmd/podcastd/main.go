package main

import (
	"context"
	"fmt"
	"io"
	"os"
)

var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	cmd := "serve"
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "serve":
		if err := serve(stdout); err != nil {
			fmt.Fprintln(stderr, "podcastd:", err)
			return 1
		}
		return 0
	case "healthcheck":
		if err := healthcheck(); err != nil {
			fmt.Fprintln(stderr, "podcastd:", err)
			return 1
		}
		return 0
	case "benchmark":
		return benchmarkCmd(args[1:], stdout, stderr)
	case "synth":
		return synthCmd(args[1:], stdout, stderr)
	case "extract":
		return extractCmd(args[1:], stdout, stderr)
	case "enqueue":
		return enqueueCmd(args[1:], stdout, stderr)
	case "status":
		return statusCmd(args[1:], stdout, stderr)
	case "sweep":
		return sweepCmd(stdout, stderr)
	case "prewarm":
		return prewarmCmd(args[1:], stdout, stderr)
	case "doctor":
		return doctorCmd(stdout, stderr)
	case "migrate":
		return withApp(stderr, "migrate", func(context.Context, *app) error { return nil })
	default:
		usage(stderr)
		return 2
	}
}

func usage(w io.Writer) {
	fmt.Fprint(w, `usage: podcastd <command>

commands:
  serve        run the API server and the worker (default)
  healthcheck  exit 0 when a local server answers GET /healthz, 1 otherwise
  benchmark    measure a TTS sidecar's speed, RTF and concurrency limits
  synth        turn a text file into one stitched MP3 in the blob store
  extract      fetch a URL and print its article text
  enqueue      queue a job for a URL of a registered site
  status       show a job, its post and its revision
  sweep        delete expired jobs, revisions and segments once
  prewarm      crawl a site's sitemap and queue low-priority jobs
  doctor       check the database, blob store, ffmpeg and TTS endpoints
  migrate      apply pending database migrations and exit
`)
}
