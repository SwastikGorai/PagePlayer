package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"net/http"
	"net/mail"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/extract"
	"github.com/SwastikGorai/PagePlayer/internal/feed"
	"github.com/SwastikGorai/PagePlayer/internal/queue"
	"github.com/SwastikGorai/PagePlayer/internal/store"
	"github.com/SwastikGorai/PagePlayer/internal/worker"
)

const (
	minImagePx = 1400
	maxImagePx = 3000
	maxDomains = 10
)

var (
	slugPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	domainPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$`)
)

type SiteInput struct {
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
	FeedLanguage      *string   `json:"feed_language"`
	FeedOwnerName     *string   `json:"feed_owner_name"`
	FeedCopyright     *string   `json:"feed_copyright"`
	FeedNewURL        *string   `json:"feed_new_url"`
	FeedBlock         *bool     `json:"feed_block"`
}

type SiteWithSecret struct {
	store.Site
	Secret string `json:"secret"`
}

type PrewarmReport struct {
	worker.PrewarmResult
	EstimatedMinutes int `json:"estimated_minutes"`
}

type Feed struct {
	Body     []byte
	ETag     string
	Modified time.Time
}

func set[T any](dst *T, src *T) {
	if src != nil {
		*dst = *src
	}
}

func (in SiteInput) apply(site *store.Site) {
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
	set(&site.FeedLanguage, in.FeedLanguage)
	set(&site.FeedOwnerName, in.FeedOwnerName)
	set(&site.FeedCopyright, in.FeedCopyright)
	set(&site.FeedNewURL, in.FeedNewURL)
	set(&site.FeedBlock, in.FeedBlock)
}

func (s *Service) validate(ctx context.Context, site *store.Site, before store.Site) error {
	site.Domains, site.PendingDomains = normalizeDomains(site.Domains), normalizeDomains(site.PendingDomains)
	claimed := len(site.Domains) + len(site.PendingDomains)
	switch {
	case !slugPattern.MatchString(site.Slug):
		return fail(Invalid, "slug must be lowercase letters, digits and dashes")
	case strings.TrimSpace(site.Name) == "":
		return fail(Invalid, "name is required")
	case claimed == 0:
		return fail(Invalid, "at least one domain is required")
	case claimed > maxDomains:
		return fail(Invalid, fmt.Sprintf("a site can have at most %d domains", maxDomains))
	case site.Speed < 0.25 || site.Speed > 4:
		return fail(Invalid, "speed must be between 0.25 and 4")
	case site.QuotaCharsPerDay < 0 || site.MaxNewPostsPerDay < 0:
		return fail(Invalid, "quota_chars_per_day and max_new_posts_per_day cannot be negative")
	case site.Status != store.SiteActive && site.Status != store.SiteSuspended:
		return fail(Invalid, "status must be active or suspended")
	case s.Pool != nil && !slices.Contains(s.Pool.Engines(), site.Engine):
		return fail(Invalid, fmt.Sprintf("engine %q is not in TTS_ENDPOINTS (have %s)", site.Engine, strings.Join(s.Pool.Engines(), ", ")))
	case len(site.FeedCategory) > 100 || len(site.FeedTitle) > 255 || len(site.FeedDescription) > 4000:
		return fail(Invalid, "feed_title, feed_category or feed_description is too long")
	case len(site.FeedOwnerName) > 255 || len(site.FeedCopyright) > 255:
		return fail(Invalid, "feed_owner_name or feed_copyright is too long")
	case site.FeedLanguage != "" && !feed.ValidLanguage(site.FeedLanguage):
		return fail(Invalid, "feed_language must be a lowercase language code such as en or en-us")
	case site.FeedCategory != before.FeedCategory && site.FeedCategory != "" && !categoryOK(site.FeedCategory):
		return fail(Invalid, "feed_category must be one of Apple Podcasts' categories, such as Technology or News > Tech News")
	}
	if site.FeedNewURL != "" {
		u, err := url.Parse(site.FeedNewURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fail(Invalid, "feed_new_url must be an http(s) URL")
		}
	}
	if site.AccountID != nil {
		plan, err := s.planOf(ctx, *site.AccountID)
		if err != nil {
			return err
		}
		if !plan.Allows(site.Engine) {
			return planEngineError(plan, site.Engine)
		}
	}
	for _, d := range append(slices.Clone(site.Domains), site.PendingDomains...) {
		if !domainPattern.MatchString(d) {
			return fail(Invalid, fmt.Sprintf("domain %q must be a bare hostname such as blog.example.com", d))
		}
	}
	for _, sel := range append([]string{site.ContentSelector}, site.ExcludeSelectors...) {
		if err := extract.CheckSelector(sel); err != nil {
			return fail(Invalid, err.Error())
		}
	}
	if site.FeedOwnerEmail != "" {
		if addr, err := mail.ParseAddress(site.FeedOwnerEmail); err != nil || addr.Address != site.FeedOwnerEmail {
			return fail(Invalid, "feed_owner_email must be a plain email address")
		}
	}
	if site.SitemapURL != "" {
		u, err := url.Parse(site.SitemapURL)
		if err != nil || len(site.Domains) == 0 || !extract.AllowedHost(u.Hostname(), site.Domains) || (u.Scheme != "http" && u.Scheme != "https") {
			return fail(Invalid, "sitemap_url must be an http(s) URL on one of the site's domains")
		}
	}
	if site.FeedImageURL == "" || site.FeedImageURL == before.FeedImageURL {
		return nil
	}
	if strings.HasPrefix(site.FeedImageURL, s.artworkBase(*site)) {
		return nil
	}
	if len(site.Domains) == 0 {
		return fail(Invalid, "feed_image_url can be set once one of the site's domains is verified")
	}
	if u, err := url.Parse(site.FeedImageURL); err != nil || !slices.Contains([]string{".jpg", ".jpeg", ".png"}, strings.ToLower(path.Ext(u.Path))) {
		return fail(Invalid, "feed_image_url must end in .jpg, .jpeg or .png; Apple Podcasts rejects other artwork addresses")
	}
	page, err := s.Fetcher.Fetch(ctx, site.FeedImageURL, nil, "", "")
	if err != nil || page.Status != http.StatusOK {
		return fail(Invalid, "feed_image_url could not be fetched")
	}
	_, err = checkArtwork(page.Body)
	return err
}

func checkArtwork(body []byte) (string, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil || (format != "jpeg" && format != "png") {
		return "", fail(Invalid, "feed_image_url must be a JPEG or PNG image")
	}
	if cfg.ColorModel == color.CMYKModel {
		return "", fail(Invalid, "feed_image_url is a CMYK image; podcast artwork must be RGB")
	}
	if cfg.Width != cfg.Height || cfg.Width < minImagePx || cfg.Width > maxImagePx {
		return "", fail(Invalid, fmt.Sprintf("feed_image_url is a %dx%d %s; podcast artwork must be square, %d to %d px",
			cfg.Width, cfg.Height, format, minImagePx, maxImagePx))
	}
	return format, nil
}

const artworkTarget = 512 << 10

func compressArtwork(body []byte, format string) ([]byte, string) {
	if len(body) <= artworkTarget {
		return body, format
	}
	img, _, err := image.Decode(bytes.NewReader(body))
	if err != nil {
		return body, format
	}
	if o, ok := img.(interface{ Opaque() bool }); ok && !o.Opaque() {
		flat := image.NewRGBA(img.Bounds())
		draw.Draw(flat, flat.Bounds(), image.White, image.Point{}, draw.Src)
		draw.Draw(flat, flat.Bounds(), img, img.Bounds().Min, draw.Over)
		img = flat
	}
	best, bestFormat := body, format
	for _, q := range []int{85, 75, 65, 55} {
		var out bytes.Buffer
		if jpeg.Encode(&out, img, &jpeg.Options{Quality: q}) != nil {
			break
		}
		if out.Len() < len(best) {
			best, bestFormat = out.Bytes(), "jpeg"
		}
		if out.Len() <= artworkTarget {
			break
		}
	}
	return best, bestFormat
}

func (s *Service) artworkBase(site store.Site) string {
	return strings.TrimRight(s.Cfg.AudioBaseURL, "/") + "/art/" + site.ID + "/"
}

func (s *Service) UploadArtwork(ctx context.Context, id string, body []byte) (store.Site, error) {
	site, err := s.Site(ctx, id)
	if err != nil {
		return site, err
	}
	return s.uploadArtwork(ctx, site, body)
}

func (s *Service) UploadArtworkFor(ctx context.Context, accountID, id string, body []byte) (store.Site, error) {
	site, err := s.SiteFor(ctx, accountID, id)
	if err != nil {
		return site, err
	}
	return s.uploadArtwork(ctx, site, body)
}

func (s *Service) uploadArtwork(ctx context.Context, site store.Site, body []byte) (store.Site, error) {
	format, err := checkArtwork(body)
	if err != nil {
		return site, err
	}
	body, format = compressArtwork(body, format)
	sum := sha256.Sum256(body)
	ext := map[string]string{"jpeg": ".jpg", "png": ".png"}[format]
	name := hex.EncodeToString(sum[:12]) + ext
	if err := s.Blobs.Put(ctx, "art/"+site.ID+"/"+name, body, "image/"+format); err != nil {
		return site, err
	}
	addr := s.artworkBase(site) + name
	return s.updateSite(ctx, site, SiteInput{FeedImageURL: &addr})
}

func categoryOK(v string) bool {
	_, _, ok := feed.SplitCategory(v)
	return ok
}

func normalizeDomains(domains []string) []string {
	out := make([]string, 0, len(domains))
	for _, d := range domains {
		if d = strings.ToLower(strings.TrimSpace(d)); !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out
}

func newKeys(site *store.Site) string {
	secret := "sk_" + randomHex(24)
	site.SiteKey, site.SecretHash = "pk_"+randomHex(16), hashSecret(secret)
	return secret
}

func (s *Service) CreateSite(ctx context.Context, in SiteInput) (SiteWithSecret, error) {
	return s.createSite(ctx, in, nil)
}

func (s *Service) CreateSiteFor(ctx context.Context, account store.Account, in SiteInput) (SiteWithSecret, error) {
	if account.Status != store.AccountActive {
		return SiteWithSecret{}, fail(Forbidden, "this account is "+account.Status+" and cannot create sites")
	}
	if s.unverified(account) {
		return SiteWithSecret{}, fail(Forbidden, "confirm your email address before adding a site")
	}
	plan, err := s.DB.EffectivePlan(ctx, account.ID, s.Cfg.BillingGrace)
	if err != nil {
		return SiteWithSecret{}, err
	}
	count, err := s.DB.CountSitesByAccount(ctx, account.ID)
	if err != nil {
		return SiteWithSecret{}, err
	}
	if plan.MaxSites > 0 && count >= plan.MaxSites {
		return SiteWithSecret{}, fail(Conflict, fmt.Sprintf("your plan allows %d sites", plan.MaxSites))
	}
	if in.Engine == nil && len(plan.Engines) > 0 {
		in.Engine = &plan.Engines[0]
	}
	in.QuotaCharsPerDay, in.MaxNewPostsPerDay, in.Status = nil, nil, nil
	return s.createSite(ctx, in, &account.ID)
}

func (s *Service) planOf(ctx context.Context, accountID string) (store.Plan, error) {
	return s.DB.EffectivePlan(ctx, accountID, s.Cfg.BillingGrace)
}

func (s *Service) SiteFor(ctx context.Context, accountID, id string) (store.Site, error) {
	site, err := s.Site(ctx, id)
	if err == nil && (site.AccountID == nil || *site.AccountID != accountID) {
		return store.Site{}, errNotFound
	}
	return site, err
}

func (s *Service) SitesFor(ctx context.Context, accountID string) ([]store.Site, error) {
	return s.DB.ListSitesByAccount(ctx, accountID)
}

func (s *Service) createSite(ctx context.Context, in SiteInput, accountID *string) (SiteWithSecret, error) {
	site := store.Site{Engine: "kokoro", Speed: 1, AccountID: accountID}
	set(&site.Slug, in.Slug)
	in.apply(&site)
	site.Status = store.SiteActive
	if accountID != nil {
		site.Domains, site.PendingDomains = nil, site.Domains
	}
	if err := s.validate(ctx, &site, store.Site{}); err != nil {
		return SiteWithSecret{}, err
	}
	if _, err := s.DB.SiteBySlug(ctx, site.Slug); err == nil {
		return SiteWithSecret{}, fail(Conflict, "a site with this slug exists")
	}
	secret := newKeys(&site)
	created, err := s.DB.CreateSite(ctx, site)
	return SiteWithSecret{created, secret}, err
}

func (s *Service) Site(ctx context.Context, id string) (store.Site, error) {
	if err := checkID(id); err != nil {
		return store.Site{}, err
	}
	site, err := s.DB.SiteByID(ctx, id)
	return site, lookup(err)
}

func (s *Service) Sites(ctx context.Context, accountID string) ([]store.SiteRow, error) {
	if accountID != "" && checkID(accountID) != nil {
		return []store.SiteRow{}, nil
	}
	return s.DB.ListSiteRows(ctx, accountID)
}

func (s *Service) Posts(ctx context.Context, siteID string) ([]store.Post, error) {
	if err := checkID(siteID); err != nil {
		return nil, err
	}
	return s.DB.ListPosts(ctx, siteID, listLimit)
}

func (s *Service) UpdateSite(ctx context.Context, id string, in SiteInput) (store.Site, error) {
	site, err := s.Site(ctx, id)
	if err != nil {
		return site, err
	}
	return s.updateSite(ctx, site, in)
}

func (s *Service) UpdateSiteFor(ctx context.Context, accountID, id string, in SiteInput) (store.Site, error) {
	site, err := s.SiteFor(ctx, accountID, id)
	if err != nil {
		return site, err
	}
	in.QuotaCharsPerDay, in.MaxNewPostsPerDay, in.Status = nil, nil, nil
	if in.Domains != nil {
		verified, pending := []string{}, []string{}
		for _, d := range normalizeDomains(*in.Domains) {
			if slices.Contains(site.Domains, d) {
				verified = append(verified, d)
			} else {
				pending = append(pending, d)
			}
		}
		in.Domains, site.PendingDomains = &verified, pending
	}
	return s.updateSite(ctx, site, in)
}

func (s *Service) updateSite(ctx context.Context, site store.Site, in SiteInput) (store.Site, error) {
	if in.Slug != nil && *in.Slug != site.Slug {
		return site, fail(Invalid, "slug cannot change: feed URLs depend on it")
	}
	before := site
	in.apply(&site)
	if err := s.validate(ctx, &site, before); err != nil {
		return site, err
	}
	updated, err := s.DB.UpdateSite(ctx, site)
	if err == nil && (before.Engine != site.Engine || before.Voice != site.Voice || before.Speed != site.Speed ||
		before.ContentSelector != site.ContentSelector || !slices.Equal(before.ExcludeSelectors, site.ExcludeSelectors)) {
		// Rendering changed: pending re-checks must refetch and re-render.
		err = s.DB.MarkSitePostsDirty(ctx, site.ID)
	}
	return updated, err
}

func (s *Service) VerifyDomain(ctx context.Context, accountID, id, pageURL string) (store.Site, error) {
	site, err := s.SiteFor(ctx, accountID, id)
	if err != nil {
		return site, err
	}
	normalized, err := extract.NormalizeURL(pageURL)
	if err != nil {
		return site, fail(Invalid, err.Error())
	}
	u, _ := url.Parse(normalized)
	host := strings.ToLower(u.Hostname())
	if !slices.Contains(site.PendingDomains, host) {
		return site, fail(Invalid, fmt.Sprintf("%s is not one of this site's unverified domains", host))
	}
	page, err := s.Fetcher.Fetch(ctx, normalized, []string{host}, "", "")
	if err != nil {
		return site, fail(Invalid, "the page could not be fetched: "+err.Error())
	}
	if page.Status != http.StatusOK {
		return site, fail(Invalid, fmt.Sprintf("the page answered %d", page.Status))
	}
	if !extract.HasBadge(page.Body, site.SiteKey) {
		return site, fail(Invalid, `no <script data-site-key="`+site.SiteKey+`"> tag was found in the page's HTML. `+
			"If a tag manager adds the badge, put the tag in the HTML of one page for this check")
	}
	if err := s.DB.VerifyDomain(ctx, site.ID, host); errors.Is(err, store.ErrNoRow) {
		return site, fail(Conflict, host+" is already verified for another site")
	} else if err != nil {
		return site, err
	}
	return s.Site(ctx, id)
}

func (s *Service) DeleteSite(ctx context.Context, id string) error {
	site, err := s.Site(ctx, id)
	if err != nil {
		return err
	}
	site.Status = store.SiteSuspended
	if _, err := s.DB.UpdateSite(ctx, site); err != nil {
		return err
	}
	keys, err := s.DB.BlobKeys(ctx, id)
	if err != nil {
		return err
	}
	for _, key := range keys {
		if err := s.Blobs.Delete(ctx, key); err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	return lookup(s.DB.DeleteSite(ctx, id))
}

func (s *Service) DeleteSiteFor(ctx context.Context, accountID, id string) error {
	if _, err := s.SiteFor(ctx, accountID, id); err != nil {
		return err
	}
	return s.DeleteSite(ctx, id)
}

func (s *Service) RotateKeys(ctx context.Context, id string) (SiteWithSecret, error) {
	site, err := s.Site(ctx, id)
	if err != nil {
		return SiteWithSecret{}, err
	}
	secret := newKeys(&site)
	site, err = s.DB.UpdateSite(ctx, site)
	return SiteWithSecret{site, secret}, err
}

func (s *Service) Jobs(ctx context.Context, siteID string) ([]queue.Job, error) {
	if err := checkID(siteID); err != nil {
		return nil, err
	}
	return s.Queue.ListBySite(ctx, siteID, listLimit)
}

func (s *Service) Revisions(ctx context.Context, siteID string) ([]store.Revision, error) {
	if err := checkID(siteID); err != nil {
		return nil, err
	}
	return s.DB.ListRevisions(ctx, siteID, listLimit)
}

func (s *Service) SetPostInFeed(ctx context.Context, siteID, postID string, inFeed bool) (store.Post, error) {
	if err := checkID(siteID, postID); err != nil {
		return store.Post{}, err
	}
	if err := s.DB.SetPostInFeed(ctx, siteID, postID, inFeed); err != nil {
		return store.Post{}, lookup(err)
	}
	post, err := s.DB.PostByID(ctx, siteID, postID)
	return post, lookup(err)
}

func (s *Service) Prewarm(ctx context.Context, siteID string) (PrewarmReport, error) {
	site, err := s.Site(ctx, siteID)
	if err != nil {
		return PrewarmReport{}, err
	}
	res, err := worker.Prewarm(ctx, s.Submit, s.Fetcher, site)
	if err != nil {
		return PrewarmReport{}, fail(Invalid, err.Error())
	}
	slots := 1
	if s.Pool != nil {
		slots = s.Pool.Capacity(site.Engine)
	}
	return PrewarmReport{res, int(res.Estimate(slots).Minutes())}, nil
}

func (s *Service) Feed(ctx context.Context, slug string) (Feed, error) {
	site, err := s.DB.SiteBySlug(ctx, slug)
	if errors.Is(err, store.ErrNoRow) || (err == nil && site.Status != store.SiteActive) {
		return Feed{}, errNotFound
	}
	if err != nil {
		return Feed{}, err
	}
	limits, err := s.DB.Limits(ctx, site.ID, s.Cfg.BillingGrace)
	if err != nil {
		return Feed{}, err
	}
	if !limits.AccountActive {
		return Feed{}, errNotFound
	}
	items, err := s.DB.FeedItems(ctx, site.ID, feed.MaxItems)
	if err != nil {
		return Feed{}, err
	}
	self := strings.TrimRight(s.Cfg.PublicBaseURL, "/") + "/feed/" + site.Slug + ".xml"
	body, modified, err := feed.Build(site, items, self, s.Cfg.AudioBaseURL)
	sum := sha256.Sum256(body)
	return Feed{Body: body, ETag: `"` + hex.EncodeToString(sum[:8]) + `"`, Modified: modified}, err
}
