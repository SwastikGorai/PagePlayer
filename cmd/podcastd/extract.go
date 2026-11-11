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

	"github.com/SwastikGorai/PagePlayer/internal/extract"
)

func extractCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("extract", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var opts extract.Options
	fs.StringVar(&opts.ContentSelector, "selector", "", "CSS selector of the article content; empty uses readability")
	fs.Func("exclude", "CSS selector to remove before extraction (repeatable)", func(s string) error {
		opts.ExcludeSelectors = append(opts.ExcludeSelectors, s)
		return nil
	})
	allowPrivate := fs.Bool("allow-private", false, "allow private and loopback addresses (local development only)")
	minWords := fs.Int("min-words", 150, "minimum words for a page to count as an article")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	target, err := extract.NormalizeURL(fs.Arg(0))
	if fs.NArg() != 1 || err != nil {
		fmt.Fprintln(stderr, "usage: podcastd extract [flags] URL")
		fs.Usage()
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	u, _ := url.Parse(target)
	page, err := (&extract.Fetcher{AllowPrivate: *allowPrivate}).Fetch(ctx, target, []string{u.Hostname()}, "", "")
	if err != nil {
		fmt.Fprintln(stderr, "podcastd: extract:", err)
		return 1
	}
	art, err := extract.Readability{}.Extract(page, opts, *minWords)
	if err != nil {
		fmt.Fprintln(stderr, "podcastd: extract:", err)
		return 1
	}
	fmt.Fprintf(stderr, "url:       %s\ncanonical: %s\ntitle:     %s\npublished: %s\nwords:     %d\n\n",
		page.URL, art.Canonical, art.Title, art.Published.Format("2006-01-02 15:04"), art.Words)
	fmt.Fprintln(stdout, art.Text())
	return 0
}
