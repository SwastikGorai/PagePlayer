package worker

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/extract"
	"github.com/SwastikGorai/PagePlayer/internal/queue"
	"github.com/SwastikGorai/PagePlayer/internal/store"
)

const (
	maxSitemaps       = 10
	maxSitemapURLs    = 500
	minutesPerArticle = 5
)

var sitemapDelay = time.Second

type sitemapEntry struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod"`
}

type sitemap struct {
	URLs     []sitemapEntry `xml:"url"`
	Sitemaps []sitemapEntry `xml:"sitemap"`
}

type PrewarmResult struct {
	Queued     int  `json:"queued"`
	Skipped    int  `json:"skipped"`
	Rejected   int  `json:"rejected"`
	CapReached bool `json:"cap_reached"`
}

func (r PrewarmResult) Estimate(slots int) time.Duration {
	return time.Duration(r.Queued*minutesPerArticle/max(slots, 1)) * time.Minute
}

func readSitemap(ctx context.Context, f *extract.Fetcher, site store.Site, url string) (sitemap, error) {
	var sm sitemap
	page, err := f.Fetch(ctx, url, site.Domains, "", "")
	if err != nil {
		return sm, err
	}
	if page.Status != 200 {
		return sm, fmt.Errorf("sitemap %s returned status %d", url, page.Status)
	}
	if err := xml.Unmarshal(page.Body, &sm); err != nil {
		return sm, fmt.Errorf("sitemap %s: %w", url, err)
	}
	return sm, nil
}

func parseLastMod(s string) time.Time {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04Z07:00", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

func Prewarm(ctx context.Context, submit *Submitter, f *extract.Fetcher, site store.Site) (PrewarmResult, error) {
	var res PrewarmResult
	if site.SitemapURL == "" {
		return res, fmt.Errorf("site %s has no sitemap_url", site.Slug)
	}
	if site.Status != store.SiteActive {
		return res, ErrSuspended
	}
	if limits, err := submit.DB.Limits(ctx, site.ID, submit.BillingGrace); err != nil {
		return res, err
	} else if !limits.AccountActive {
		return res, ErrSuspended
	}
	root, err := readSitemap(ctx, f, site, site.SitemapURL)
	if err != nil {
		return res, err
	}
	entries := root.URLs
	for i, child := range root.Sitemaps {
		if i == maxSitemaps || len(entries) >= maxSitemapURLs {
			break
		}
		select {
		case <-ctx.Done():
			return res, ctx.Err()
		case <-time.After(sitemapDelay):
		}
		sm, err := readSitemap(ctx, f, site, child.Loc)
		if err != nil {
			res.Rejected++
			continue
		}
		entries = append(entries, sm.URLs...)
	}
	if len(entries) > maxSitemapURLs {
		entries = entries[:maxSitemapURLs]
	}

	for _, entry := range entries {
		normalized, err := extract.NormalizeURL(entry.Loc)
		if err != nil {
			res.Rejected++
			continue
		}
		kind := queue.KindGenerate
		existing, err := submit.DB.PostByURL(ctx, site.ID, normalized)
		switch {
		case errors.Is(err, store.ErrNoRow):
		case err != nil:
			return res, err
		default:
			lastMod := parseLastMod(entry.LastMod)
			if lastMod.IsZero() || existing.LastFetchedAt == nil || !lastMod.After(*existing.LastFetchedAt) {
				res.Skipped++
				continue
			}
			if err := submit.DB.MarkPostDirty(ctx, site.ID, existing.ID); err != nil {
				return res, err
			}
			if existing.CurrentRevisionID != nil {
				kind = queue.KindRevalidate
			}
		}
		_, _, err = submit.Submit(ctx, site, normalized, kind, queue.PriorityPrewarm)
		switch {
		case errors.Is(err, store.ErrCapExceeded):
			res.CapReached = true
			return res, nil
		case errors.Is(err, ErrDomain):
			res.Rejected++
		case err != nil:
			return res, err
		default:
			res.Queued++
		}
	}
	return res, nil
}
