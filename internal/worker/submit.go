package worker

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/extract"
	"github.com/SwastikGorai/PagePlayer/internal/queue"
	"github.com/SwastikGorai/PagePlayer/internal/store"
)

var (
	ErrDomain    = errors.New("the URL is not on one of the site's registered domains")
	ErrSuspended = errors.New("the site is suspended")
)

type Submitter struct {
	DB           *store.DB
	Queue        *queue.Queue
	DefaultCap   int
	BillingGrace time.Duration
}

func VoiceKey(site store.Site) string {
	return site.Engine + ":" + site.Voice + ":" + strconv.FormatFloat(site.Speed, 'g', -1, 64)
}

func (s *Submitter) Post(ctx context.Context, site store.Site, rawURL string) (store.Post, bool, error) {
	if site.Status != store.SiteActive {
		return store.Post{}, false, ErrSuspended
	}
	normalized, err := extract.NormalizeURL(rawURL)
	if err != nil {
		return store.Post{}, false, err
	}
	u, _ := url.Parse(normalized)
	if len(site.Domains) == 0 || !extract.AllowedHost(u.Hostname(), site.Domains) {
		return store.Post{}, false, fmt.Errorf("%w: %s", ErrDomain, u.Hostname())
	}
	limits, err := s.DB.Limits(ctx, site.ID, s.BillingGrace)
	if err != nil {
		return store.Post{}, false, err
	}
	if !limits.AccountActive {
		return store.Post{}, false, ErrSuspended
	}
	dailyCap := limits.NewPostsPerDay
	if dailyCap <= 0 {
		dailyCap = s.DefaultCap
	}
	return s.DB.FindOrCreatePost(ctx, site.ID, normalized, dailyCap)
}

func (s *Submitter) Enqueue(ctx context.Context, site store.Site, postID, kind string, priority int) (string, error) {
	if site.Status != store.SiteActive {
		return "", ErrSuspended
	}
	id, _, err := s.Queue.Enqueue(ctx, queue.Job{
		SiteID: site.ID, PostID: postID, VoiceProfile: VoiceKey(site), Engine: site.Engine, Kind: kind, Priority: priority,
	})
	return id, err
}

func (s *Submitter) Submit(ctx context.Context, site store.Site, rawURL, kind string, priority int) (store.Post, string, error) {
	post, _, err := s.Post(ctx, site, rawURL)
	if err != nil {
		return post, "", err
	}
	id, err := s.Enqueue(ctx, site, post.ID, kind, priority)
	return post, id, err
}
