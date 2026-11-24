package service

import (
	"context"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/extract"
	"github.com/SwastikGorai/PagePlayer/internal/store"
	"github.com/SwastikGorai/PagePlayer/web/picker"
)

const (
	previewTTL             = 2 * time.Minute
	previewMaxEntries      = 256
	previewMaxCandidates   = 8
	previewFirstParagraphs = 3
	defaultMinWords        = 150
)

type PreviewInput struct {
	URL              string   `json:"url"`
	ContentSelector  string   `json:"content_selector"`
	ExcludeSelectors []string `json:"exclude_selectors"`
	Candidates       []string `json:"candidates"`
}

type PreviewCandidate struct {
	Selector string `json:"selector"`
	Valid    bool   `json:"valid"`
	Matches  int    `json:"matches"`
	Problem  string `json:"problem,omitempty"`
}

type PreviewResult struct {
	URL        string             `json:"url"`
	FinalURL   string             `json:"final_url"`
	Title      string             `json:"title"`
	Mode       string             `json:"mode"`
	Paragraphs int                `json:"paragraphs"`
	Words      int                `json:"words"`
	Chars      int                `json:"chars"`
	First      []string           `json:"first"`
	Matches    int                `json:"matches"`
	Problem    string             `json:"problem,omitempty"`
	MinWords   int                `json:"min_words"`
	Candidates []PreviewCandidate `json:"candidates"`
}

type previewEntry struct {
	page    *extract.Page
	expires time.Time
}

type previewCache struct {
	mu      sync.Mutex
	entries map[string]previewEntry
}

func (s *Service) cache() *previewCache {
	s.previewMu.Lock()
	defer s.previewMu.Unlock()
	if s.preview == nil {
		s.preview = &previewCache{entries: map[string]previewEntry{}}
	}
	return s.preview
}

// cachedPage fetches through the SSRF-guarded fetcher, remembering successful
// responses for a short time so the JSON preview and the preview document share
// one fetch.
func (s *Service) cachedPage(ctx context.Context, site store.Site, url string) (*extract.Page, error) {
	c := s.cache()
	key := site.ID + " " + url
	c.mu.Lock()
	if e, ok := c.entries[key]; ok && time.Now().Before(e.expires) {
		c.mu.Unlock()
		return e.page, nil
	}
	c.mu.Unlock()

	page, err := s.Fetcher.Fetch(ctx, url, site.Domains, "", "")
	if err != nil || page.Status != http.StatusOK {
		return page, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	for k, e := range c.entries {
		if now.After(e.expires) {
			delete(c.entries, k)
		}
	}
	if len(c.entries) >= previewMaxEntries {
		oldest := ""
		var soonest time.Time
		for k, e := range c.entries {
			if soonest.IsZero() || e.expires.Before(soonest) {
				oldest, soonest = k, e.expires
			}
		}
		delete(c.entries, oldest)
	}
	c.entries[key] = previewEntry{page: page, expires: now.Add(previewTTL)}
	return page, nil
}

func (s *Service) previewPage(ctx context.Context, site store.Site, rawURL string) (*extract.Page, string, error) {
	normalized, err := extract.NormalizeURL(rawURL)
	if err != nil {
		return nil, "", fail(Invalid, err.Error())
	}
	host := ""
	if u, err := url.Parse(normalized); err == nil {
		host = strings.ToLower(u.Hostname())
	}
	if !slices.Contains(site.Domains, host) {
		return nil, "", fail(Invalid, fmt.Sprintf("%s is not a verified domain of this site", host))
	}
	page, err := s.cachedPage(ctx, site, normalized)
	if err != nil {
		return nil, "", fail(Invalid, "the page could not be fetched: "+err.Error())
	}
	if page.Status != http.StatusOK {
		return nil, "", fail(Invalid, fmt.Sprintf("the page answered %d", page.Status))
	}
	if mt, _, _ := mime.ParseMediaType(page.ContentType); mt != "text/html" && mt != "application/xhtml+xml" {
		return nil, "", fail(Invalid, "this address does not serve an HTML page")
	}
	return page, normalized, nil
}

func (s *Service) Preview(ctx context.Context, site store.Site, in PreviewInput) (PreviewResult, error) {
	if len(in.Candidates) > previewMaxCandidates {
		return PreviewResult{}, fail(Invalid, fmt.Sprintf("at most %d candidates are allowed", previewMaxCandidates))
	}
	for _, sel := range append([]string{in.ContentSelector}, in.ExcludeSelectors...) {
		if err := extract.CheckSelector(sel); err != nil {
			return PreviewResult{}, fail(Invalid, err.Error())
		}
	}
	page, normalized, err := s.previewPage(ctx, site, in.URL)
	if err != nil {
		return PreviewResult{}, err
	}
	minWords := s.MinWords
	if minWords <= 0 {
		minWords = defaultMinWords
	}
	ins, err := (extract.Readability{}).Inspect(page,
		extract.Options{ContentSelector: in.ContentSelector, ExcludeSelectors: in.ExcludeSelectors}, minWords)
	if err != nil {
		return PreviewResult{}, fail(Invalid, err.Error())
	}
	art := ins.Article
	first := art.Paragraphs
	if len(first) > previewFirstParagraphs {
		first = first[:previewFirstParagraphs]
	}
	if first == nil {
		first = []string{}
	}
	mode := "auto"
	if in.ContentSelector != "" {
		mode = "selector"
	}
	res := PreviewResult{
		URL: normalized, FinalURL: page.URL, Title: art.Title, Mode: mode,
		Paragraphs: len(art.Paragraphs), Words: art.Words, Chars: len(art.Text()),
		First: first, Matches: ins.Matches, Problem: ins.Problem, MinWords: minWords,
		Candidates: []PreviewCandidate{},
	}
	counts, err := extract.CountMatches(page.Body, in.ExcludeSelectors, in.Candidates...)
	if err != nil {
		return PreviewResult{}, fail(Invalid, err.Error())
	}
	for i, sel := range in.Candidates {
		if counts[i] < 0 {
			res.Candidates = append(res.Candidates, PreviewCandidate{Selector: sel, Problem: fmt.Sprintf("invalid CSS selector %q", sel)})
			continue
		}
		res.Candidates = append(res.Candidates, PreviewCandidate{Selector: sel, Valid: true, Matches: counts[i]})
	}
	return res, nil
}

// PreviewDocument renders the page the way the server fetched it, sanitized for
// a sandboxed iframe, with the picker script and stylesheet inlined.
func (s *Service) PreviewDocument(ctx context.Context, site store.Site, rawURL string) (doc []byte, pageURL string, err error) {
	page, _, err := s.previewPage(ctx, site, rawURL)
	if err != nil {
		return nil, "", err
	}
	doc, err = extract.SanitizeForPreview(page.Body, page.URL, page.ContentType, string(picker.JS), string(picker.CSS))
	if err != nil {
		return nil, "", err
	}
	return doc, page.URL, nil
}
