package worker

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/audio"
	"github.com/SwastikGorai/PagePlayer/internal/tts"
)

var (
	healthInterval = 5 * time.Second
	slotWait       = 200 * time.Millisecond
)

type Endpoint struct {
	URL      string
	Engine   string
	Limit    int
	Provider tts.TTSProvider
}

type EndpointStatus struct {
	URL    string `json:"url"`
	Engine string `json:"engine"`
	Ready  bool   `json:"ready"`
	Busy   int    `json:"busy"`
	Limit  int    `json:"limit"`
	Error  string `json:"error,omitempty"`
}

type endpoint struct {
	Endpoint
	ready        bool
	busy         int
	load         int
	blockedUntil time.Time
	voices       []tts.Voice
	lastErr      string
}

type Pool struct {
	mu  sync.Mutex
	eps []*endpoint
}

func NewPool(ctx context.Context, endpoints []Endpoint) *Pool {
	p := &Pool{}
	for _, e := range endpoints {
		ep := &endpoint{Endpoint: e}
		p.eps = append(p.eps, ep)
		p.probe(ctx, ep)
		go p.monitor(ctx, ep)
	}
	return p
}

func (p *Pool) monitor(ctx context.Context, ep *endpoint) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(healthInterval):
			p.probe(ctx, ep)
		}
	}
}

func (p *Pool) probe(ctx context.Context, ep *endpoint) {
	p.mu.Lock()
	provider := ep.Provider
	p.mu.Unlock()
	var (
		health tts.Health
		voices []tts.Voice
		err    error
	)
	if provider == nil {
		connectCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		provider, err = tts.NewClient(connectCtx, ep.URL, tts.ClientOptions{})
		cancel()
	}
	if err == nil {
		health, err = provider.Health(ctx)
	}
	if err == nil && health.Status != "ready" {
		err = fmt.Errorf("status %q %s", health.Status, health.Error)
	}
	if err == nil {
		voices, err = provider.Voices(ctx)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	ep.ready = err == nil
	ep.lastErr = ""
	if err != nil {
		ep.lastErr = err.Error()
		return
	}
	ep.Provider, ep.voices, ep.load = provider, voices, health.InFlight+health.QueueDepth
}

func (p *Pool) Engines() []string {
	var out []string
	seen := map[string]bool{}
	for _, ep := range p.eps {
		if !seen[ep.Engine] {
			seen[ep.Engine] = true
			out = append(out, ep.Engine)
		}
	}
	return out
}

func (p *Pool) Capacity(engine string) int {
	n := 0
	for _, ep := range p.eps {
		if ep.Engine == engine {
			n += ep.Limit
		}
	}
	return n
}

func (p *Pool) Status() []EndpointStatus {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]EndpointStatus, len(p.eps))
	for i, ep := range p.eps {
		out[i] = EndpointStatus{URL: ep.URL, Engine: ep.Engine, Ready: ep.ready, Busy: ep.busy, Limit: ep.Limit, Error: ep.lastErr}
	}
	return out
}

func (p *Pool) Describe(engine string) (tts.Info, []tts.Voice, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, ep := range p.eps {
		if ep.Engine == engine && ep.ready {
			return ep.Provider.Info(), ep.voices, nil
		}
	}
	return tts.Info{}, nil, fmt.Errorf("%w: no ready %q endpoint", tts.ErrNotReady, engine)
}

func (p *Pool) acquire(engine string) *endpoint {
	p.mu.Lock()
	defer p.mu.Unlock()
	var best *endpoint
	now := time.Now()
	for _, ep := range p.eps {
		if ep.Engine != engine || !ep.ready || ep.busy >= ep.Limit || now.Before(ep.blockedUntil) {
			continue
		}
		if best == nil || ep.load+ep.busy < best.load+best.busy {
			best = ep
		}
	}
	if best != nil {
		best.busy++
	}
	return best
}

func (p *Pool) release(ep *endpoint, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	ep.busy--
	var overloaded *tts.OverloadedError
	switch {
	case errors.As(err, &overloaded):
		ep.blockedUntil = time.Now().Add(max(overloaded.RetryAfter, time.Second))
	case errors.Is(err, tts.ErrNotReady):
		ep.ready = false
	}
}

func (p *Pool) synthesize(ctx context.Context, engine string, req tts.SynthesizeRequest) (tts.SynthesizeResult, error) {
	if p.Capacity(engine) == 0 {
		return tts.SynthesizeResult{}, fmt.Errorf("tts: no endpoint serves engine %q", engine)
	}
	for {
		if ep := p.acquire(engine); ep != nil {
			res, err := ep.Provider.Synthesize(ctx, req)
			p.release(ep, err)
			if !errors.Is(err, tts.ErrOverloaded) && !errors.Is(err, tts.ErrNotReady) {
				return res, err
			}
		}
		select {
		case <-ctx.Done():
			return tts.SynthesizeResult{}, ctx.Err()
		case <-time.After(slotWait):
		}
	}
}

type speaker struct {
	pool   *Pool
	engine string
}

func (s speaker) Synthesize(ctx context.Context, req tts.SynthesizeRequest) (tts.SynthesizeResult, error) {
	return s.pool.synthesize(ctx, s.engine, req)
}

func (p *Pool) Speaker(engine string) audio.Speaker {
	return speaker{p, engine}
}
