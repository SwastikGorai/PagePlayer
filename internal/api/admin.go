package api

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/SwastikGorai/PagePlayer/internal/extract"
	"github.com/SwastikGorai/PagePlayer/internal/store"
)

var (
	slugPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	domainPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$`)
)

type siteInput struct {
	Slug              *string   `json:"slug"`
	Name              *string   `json:"name"`
	Domains           *[]string `json:"domains"`
	ContentSelector   *string   `json:"content_selector"`
	ExcludeSelectors  *[]string `json:"exclude_selectors"`
	Engine            *string   `json:"engine"`
	Voice             *string   `json:"voice"`
	Speed             *float64  `json:"speed"`
	QuotaCharsPerDay  *int64    `json:"quota_chars_per_day"`
	MaxNewPostsPerDay *int      `json:"max_new_posts_per_day"`
	Status            *string   `json:"status"`
	SitemapURL        *string   `json:"sitemap_url"`
	FeedTitle         *string   `json:"feed_title"`
	FeedDescription   *string   `json:"feed_description"`
	FeedAuthor        *string   `json:"feed_author"`
	FeedImageURL      *string   `json:"feed_image_url"`
	FeedCategory      *string   `json:"feed_category"`
	FeedExplicit      *bool     `json:"feed_explicit"`
	FeedOwnerEmail    *string   `json:"feed_owner_email"`
}

func set[T any](dst *T, src *T) {
	if src != nil {
		*dst = *src
	}
}

func (in siteInput) apply(site *store.Site) {
	set(&site.Name, in.Name)
	set(&site.Domains, in.Domains)
	set(&site.ContentSelector, in.ContentSelector)
	set(&site.ExcludeSelectors, in.ExcludeSelectors)
	set(&site.Engine, in.Engine)
	set(&site.Voice, in.Voice)
	set(&site.Speed, in.Speed)
	set(&site.QuotaCharsPerDay, in.QuotaCharsPerDay)
	set(&site.MaxNewPostsPerDay, in.MaxNewPostsPerDay)
	set(&site.Status, in.Status)
	set(&site.SitemapURL, in.SitemapURL)
	set(&site.FeedTitle, in.FeedTitle)
	set(&site.FeedDescription, in.FeedDescription)
	set(&site.FeedAuthor, in.FeedAuthor)
	set(&site.FeedImageURL, in.FeedImageURL)
	set(&site.FeedCategory, in.FeedCategory)
	set(&site.FeedExplicit, in.FeedExplicit)
	set(&site.FeedOwnerEmail, in.FeedOwnerEmail)
}

func (s *Server) validate(r *http.Request, site *store.Site, before store.Site) error {
	if err := s.validateSite(site); err != nil {
		return err
	}
	return s.validateFeed(r, *site, before)
}

func (s *Server) validateSite(site *store.Site) error {
	for i, d := range site.Domains {
		site.Domains[i] = strings.ToLower(strings.TrimSpace(d))
	}
	switch {
	case !slugPattern.MatchString(site.Slug):
		return fmt.Errorf("slug must be lowercase letters, digits and dashes")
	case strings.TrimSpace(site.Name) == "":
		return fmt.Errorf("name is required")
	case len(site.Domains) == 0:
		return fmt.Errorf("at least one domain is required")
	case site.Speed < 0.25 || site.Speed > 4:
		return fmt.Errorf("speed must be between 0.25 and 4")
	case site.QuotaCharsPerDay < 0 || site.MaxNewPostsPerDay < 0:
		return fmt.Errorf("quota_chars_per_day and max_new_posts_per_day cannot be negative")
	case site.Status != store.SiteActive && site.Status != store.SiteSuspended:
		return fmt.Errorf("status must be active or suspended")
	case s.Pool != nil && !slices.Contains(s.Pool.Engines(), site.Engine):
		return fmt.Errorf("engine %q is not in TTS_ENDPOINTS (have %s)", site.Engine, strings.Join(s.Pool.Engines(), ", "))
	}
	for _, d := range site.Domains {
		if !domainPattern.MatchString(d) {
			return fmt.Errorf("domain %q must be a bare hostname such as blog.example.com", d)
		}
	}
	for _, sel := range append([]string{site.ContentSelector}, site.ExcludeSelectors...) {
		if err := extract.CheckSelector(sel); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) admin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.Cfg.AdminToken == "" {
			writeError(w, http.StatusNotFound, "the admin API is disabled: set ADMIN_TOKEN")
			return
		}
		if !sameSecret(bearer(r), s.Cfg.AdminToken) {
			writeError(w, http.StatusUnauthorized, "invalid admin token")
			return
		}
		if id := r.PathValue("id"); id != "" && !uuidPattern.MatchString(id) {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		next(w, r)
	}
}

type siteWithSecret struct {
	store.Site
	Secret string `json:"secret"`
}

func newKeys(site *store.Site) string {
	secret := "sk_" + randomHex(24)
	site.SiteKey, site.SecretHash = "pk_"+randomHex(16), hashSecret(secret)
	return secret
}

func (s *Server) createSite(w http.ResponseWriter, r *http.Request) {
	var in siteInput
	if !readJSON(w, r, &in) {
		return
	}
	site := store.Site{Engine: "kokoro", Speed: 1, Status: store.SiteActive}
	set(&site.Slug, in.Slug)
	in.apply(&site)
	site.Status = store.SiteActive
	if err := s.validate(r, &site, store.Site{}); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.DB.SiteBySlug(r.Context(), site.Slug); err == nil {
		writeError(w, http.StatusConflict, "a site with this slug exists")
		return
	}
	secret := newKeys(&site)
	created, err := s.DB.CreateSite(r.Context(), site)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, siteWithSecret{created, secret})
}

func (s *Server) listSites(w http.ResponseWriter, r *http.Request) {
	sites, err := s.DB.ListSites(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sites)
}

func (s *Server) getSite(w http.ResponseWriter, r *http.Request) {
	site, err := s.DB.SiteByID(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, site)
}

func (s *Server) patchSite(w http.ResponseWriter, r *http.Request) {
	var in siteInput
	if !readJSON(w, r, &in) {
		return
	}
	site, err := s.DB.SiteByID(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	if in.Slug != nil && *in.Slug != site.Slug {
		writeError(w, http.StatusBadRequest, "slug cannot change: feed URLs depend on it")
		return
	}
	before := site
	in.apply(&site)
	if err := s.validate(r, &site, before); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if site, err = s.DB.UpdateSite(r.Context(), site); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, site)
}

func (s *Server) rotateKeys(w http.ResponseWriter, r *http.Request) {
	site, err := s.DB.SiteByID(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	secret := newKeys(&site)
	if site, err = s.DB.UpdateSite(r.Context(), site); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, siteWithSecret{site, secret})
}

func (s *Server) listJobs(w http.ResponseWriter, r *http.Request) {
	jobs, err := s.Queue.ListBySite(r.Context(), r.PathValue("id"), listLimit)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, jobs)
}

func (s *Server) listRevisions(w http.ResponseWriter, r *http.Request) {
	revisions, err := s.DB.ListRevisions(r.Context(), r.PathValue("id"), listLimit)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, revisions)
}
