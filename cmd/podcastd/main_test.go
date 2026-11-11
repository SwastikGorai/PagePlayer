package main

import (
	"bytes"
	"net"
	"strings"
	"testing"
	"time"
)

func TestUnknownSubcommandGetsUsageAndExitTwo(t *testing.T) {
	for _, name := range []string{"bogus", "frobnicate"} {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run([]string{name}, &stdout, &stderr); code != 2 {
				t.Fatalf("exit code = %d, want 2", code)
			}
			if !strings.Contains(stderr.String(), "usage") {
				t.Fatalf("stderr %q does not show usage", stderr.String())
			}
			if strings.Contains(stderr.String(), "podcastd: ") {
				t.Fatalf("stderr %q should not look like a runtime error", stderr.String())
			}
		})
	}
}

func TestBenchmarkRequiresEndpointAndCores(t *testing.T) {
	cases := [][]string{
		{"benchmark"},
		{"benchmark", "--cores", "4"},
		{"benchmark", "--endpoint", "http://127.0.0.1:1", "--cores", "0"},
		{"benchmark", "--endpoint", "http://127.0.0.1:1", "--cores", "4", "--repeat", "0"},
		{"benchmark", "--endpoint", "127.0.0.1:1", "--cores", "4"},
	}
	for _, args := range cases {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(args, &stdout, &stderr); code != 2 {
				t.Fatalf("exit code = %d, want 2 (stderr: %q)", code, stderr.String())
			}
			if !strings.Contains(stderr.String(), "Usage") {
				t.Fatalf("stderr %q does not show the flag usage", stderr.String())
			}
		})
	}
}

func TestBenchmarkUnreachableEndpointExitsOne(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()

	old := benchmarkReadyWait
	benchmarkReadyWait = 300 * time.Millisecond
	defer func() { benchmarkReadyWait = old }()

	var stdout, stderr bytes.Buffer
	code := run([]string{"benchmark", "--endpoint", "http://" + addr, "--cores", "4"}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), addr) {
		t.Fatalf("stderr %q does not name the endpoint %s", stderr.String(), addr)
	}
	if !strings.Contains(stderr.String(), "not reachable or not ready") {
		t.Fatalf("stderr %q does not explain the failure", stderr.String())
	}
}

func TestUsageListsImplementedCommands(t *testing.T) {
	var stderr bytes.Buffer
	usage(&stderr)
	out := stderr.String()
	for _, cmd := range []string{"serve", "healthcheck", "benchmark"} {
		if !strings.Contains(out, cmd) {
			t.Fatalf("usage %q misses the %s command", out, cmd)
		}
	}
}
