package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"net/mail"
	"net/url"
	"strings"

	"github.com/SwastikGorai/PagePlayer/internal/feed"
	"github.com/SwastikGorai/PagePlayer/internal/store"
	"github.com/SwastikGorai/PagePlayer/internal/worker"
)

const (
	minImagePx = 1400
	maxImagePx = 3000
)

func (s *Server) feed(w http.ResponseWriter, r *http.Request) {
	slug, ok := strings.CutSuffix(r.PathValue("file"), ".xml")
	site, err := s.DB.SiteBySlug(r.Context(), slug)
	if !ok || errors.Is(err, store.ErrNoRow) || (err == nil && site.Status != store.SiteActive) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	items, err := s.DB.FeedItems(r.Context(), site.ID, feed.MaxItems)
	if err != nil {
		s.fail(w, err)
		return
	}
	self := strings.TrimRight(s.Cfg.PublicBaseURL, "/") + "/feed/" + site.Slug + ".xml"
	body, updated, err := feed.Build(site, items, self, s.Cfg.AudioBaseURL)
	if err != nil {
		s.fail(w, err)
		return
	}
	sum := sha256.Sum256(body)
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	h := w.Header()
	h.Set("ETag", etag)
	h.Set("Cache-Control", "public, max-age=300")
	if !updated.IsZero() {
		h.Set("Last-Modified", updated.UTC().Format(http.TimeFormat))
	}
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Type", "application/rss+xml; charset=utf-8")
	w.Write(body)
}

func (s *Server) validateFeed(r *http.Request, site, before store.Site) error {
	if site.FeedOwnerEmail != "" {
		if addr, err := mail.ParseAddress(site.FeedOwnerEmail); err != nil || addr.Address != site.FeedOwnerEmail {
			return fmt.Errorf("feed_owner_email must be a plain email address")
		}
	}
	if len(site.FeedCategory) > 100 || len(site.FeedTitle) > 255 || len(site.FeedDescription) > 4000 {
		return fmt.Errorf("feed_title, feed_category or feed_description is too long")
	}
	if site.SitemapURL != "" {
		u, err := url.Parse(site.SitemapURL)
		if err != nil || !slicesContainsFold(site.Domains, u.Hostname()) || (u.Scheme != "http" && u.Scheme != "https") {
			return fmt.Errorf("sitemap_url must be an http(s) URL on one of the site's domains")
		}
	}
	if site.FeedImageURL == "" || site.FeedImageURL == before.FeedImageURL {
		return nil
	}
	page, err := s.Fetcher.Fetch(r.Context(), site.FeedImageURL, nil, "", "")
	if err != nil || page.Status != http.StatusOK {
		return fmt.Errorf("feed_image_url could not be fetched")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(page.Body))
	if err != nil {
		return fmt.Errorf("feed_image_url must be a JPEG or PNG image")
	}
	if cfg.Width != cfg.Height || cfg.Width < minImagePx || cfg.Width > maxImagePx {
		return fmt.Errorf("feed_image_url is a %dx%d %s; podcast artwork must be square, %d to %d px", cfg.Width, cfg.Height, format, minImagePx, maxImagePx)
	}
	return nil
}

func slicesContainsFold(list []string, v string) bool {
	for _, item := range list {
		if strings.EqualFold(item, v) {
			return true
		}
	}
	return false
}

func (s *Server) patchPost(w http.ResponseWriter, r *http.Request) {
	var in struct {
		InFeed *bool `json:"in_feed"`
	}
	postID := r.PathValue("post")
	if !readJSON(w, r, &in) {
		return
	}
	if in.InFeed == nil || !uuidPattern.MatchString(postID) {
		writeError(w, http.StatusBadRequest, "in_feed is required")
		return
	}
	if err := s.DB.SetPostInFeed(r.Context(), r.PathValue("id"), postID, *in.InFeed); err != nil {
		s.fail(w, err)
		return
	}
	post, err := s.DB.PostByID(r.Context(), r.PathValue("id"), postID)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, post)
}

func (s *Server) prewarm(w http.ResponseWriter, r *http.Request) {
	site, err := s.DB.SiteByID(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	res, err := worker.Prewarm(r.Context(), s.Submit, s.Fetcher, site)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	slots := 1
	if s.Pool != nil {
		slots = s.Pool.Capacity(site.Engine)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"queued": res.Queued, "skipped": res.Skipped, "rejected": res.Rejected, "cap_reached": res.CapReached,
		"estimated_minutes": int(res.Estimate(slots).Minutes()),
	})
}
