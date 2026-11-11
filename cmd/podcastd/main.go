package main

import (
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
	default:
		usage(stderr)
		return 2
	}
}

func usage(w io.Writer) {
	fmt.Fprint(w, `usage: podcastd <command>

commands:
  serve        run the API server and its /healthz endpoint (default)
  healthcheck  exit 0 when a local server answers GET /healthz, 1 otherwise
  benchmark    measure a TTS sidecar's speed, RTF and concurrency limits
  synth        turn a text file into one stitched MP3 in the blob store
  extract      fetch a URL and print its article text
`)
}
