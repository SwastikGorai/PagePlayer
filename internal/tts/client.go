package tts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	defaultMaxResponseBytes = 50 << 20
	defaultReadyWait        = 2 * time.Minute
	probeTimeout            = 5 * time.Second
	upstreamBodyLimit       = 512
)

var pollInterval = time.Second

var engineTimeouts = map[string]time.Duration{
	"kokoro":     60 * time.Second,
	"chatterbox": 300 * time.Second,
}

var (
	ErrNotReady         = errors.New("tts: sidecar not ready")
	ErrOverloaded       = errors.New("tts: sidecar overloaded")
	ErrResponseTooLarge = errors.New("tts: response too large")
)

type OverloadedError struct {
	RetryAfter time.Duration
}

func (e *OverloadedError) Error() string {
	return fmt.Sprintf("tts: sidecar overloaded, retry after %v", e.RetryAfter)
}

func (e *OverloadedError) Is(target error) bool { return target == ErrOverloaded }

type UpstreamError struct {
	Status int
	Body   string
}

func (e *UpstreamError) Error() string {
	return fmt.Sprintf("tts: upstream status %d: %s", e.Status, e.Body)
}

type ClientOptions struct {
	Timeout          time.Duration
	MaxResponseBytes int64
}

type Client struct {
	baseURL  string
	http     *http.Client
	info     Info
	timeout  time.Duration
	maxBytes int64
}

var _ TTSProvider = (*Client)(nil)

type healthBody struct {
	Health
	Model      string `json:"model"`
	MaxChars   int    `json:"max_chars_per_request"`
	SampleRate int    `json:"sample_rate"`
}

type errorBody struct {
	Error struct {
		Message string `json:"message"`
		Param   string `json:"param"`
		Code    string `json:"code"`
	} `json:"error"`
}

func NewClient(ctx context.Context, baseURL string, opts ClientOptions) (*Client, error) {
	c := &Client{
		baseURL:  strings.TrimRight(baseURL, "/"),
		http:     &http.Client{},
		maxBytes: opts.MaxResponseBytes,
	}
	if c.maxBytes <= 0 {
		c.maxBytes = defaultMaxResponseBytes
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultReadyWait)
		defer cancel()
	}
	var last error
	for {
		h, err := c.health(ctx, probeTimeout)
		switch {
		case err == nil && h.Status == "ready":
			c.info = Info{Name: h.Engine, Model: h.Model, Format: "wav", MaxCharsPerRequest: h.MaxChars, SampleRate: h.SampleRate}
			c.timeout = opts.Timeout
			if c.timeout <= 0 {
				c.timeout = engineTimeouts[h.Engine]
			}
			if c.timeout <= 0 {
				c.timeout = engineTimeouts["kokoro"]
			}
			return c, nil
		case err == nil && h.Status == "failed":
			return nil, fmt.Errorf("tts: %s failed to load: %s", c.baseURL, h.Error)
		case err == nil:
			last = fmt.Errorf("status %q", h.Status)
		default:
			last = err
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("tts: %s not ready: %w (last: %v)", c.baseURL, ctx.Err(), last)
		case <-time.After(pollInterval):
		}
	}
}

func (c *Client) Info() Info { return c.info }

func (c *Client) Health(ctx context.Context) (Health, error) {
	h, err := c.health(ctx, c.timeout)
	return h.Health, err
}

func (c *Client) health(ctx context.Context, timeout time.Duration) (healthBody, error) {
	var h healthBody
	_, body, err := c.do(ctx, timeout, http.MethodGet, "/health", nil)
	if err != nil {
		return h, err
	}
	if err := json.Unmarshal(body, &h); err != nil {
		return h, fmt.Errorf("tts: %s/health: non-JSON body: %w", c.baseURL, err)
	}
	return h, nil
}

func (c *Client) Voices(ctx context.Context) ([]Voice, error) {
	resp, body, err := c.do(ctx, c.timeout, http.MethodGet, "/v1/voices", nil)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, mapError(resp, body)
	}
	var voices []Voice
	if err := json.Unmarshal(body, &voices); err != nil {
		return nil, &UpstreamError{Status: resp.StatusCode, Body: truncate(body)}
	}
	return voices, nil
}

func (c *Client) Synthesize(ctx context.Context, req SynthesizeRequest) (SynthesizeResult, error) {
	speed := req.Speed
	if speed == 0 {
		speed = 1.0
	}
	payload, err := json.Marshal(struct {
		Input string  `json:"input"`
		Voice string  `json:"voice,omitempty"`
		Speed float64 `json:"speed"`
	}{req.Text, req.Voice, speed})
	if err != nil {
		return SynthesizeResult{}, err
	}
	resp, body, err := c.do(ctx, c.timeout, http.MethodPost, "/v1/audio/speech", payload)
	if err != nil {
		return SynthesizeResult{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return SynthesizeResult{}, mapError(resp, body)
	}
	return SynthesizeResult{Audio: body, Format: "wav"}, nil
}

func (c *Client) do(ctx context.Context, timeout time.Duration, method, path string, payload []byte) (*http.Response, []byte, error) {
	url := c.baseURL + path
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, method, url, bytes.NewReader(payload))
	if err != nil {
		return nil, nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err == nil {
		defer resp.Body.Close()
		var body []byte
		body, err = io.ReadAll(io.LimitReader(resp.Body, c.maxBytes+1))
		if err == nil && int64(len(body)) > c.maxBytes {
			return nil, nil, fmt.Errorf("%w: %s %s over %d bytes", ErrResponseTooLarge, method, url, c.maxBytes)
		}
		if err == nil {
			return resp, body, nil
		}
	}
	if ctx.Err() == nil && errors.Is(reqCtx.Err(), context.DeadlineExceeded) {
		return nil, nil, fmt.Errorf("tts: %s %s timed out after %v: %w", method, url, timeout, context.DeadlineExceeded)
	}
	return nil, nil, fmt.Errorf("tts: %s %s: %w", method, url, err)
}

func mapError(resp *http.Response, body []byte) error {
	var e errorBody
	if json.Unmarshal(body, &e) != nil || e.Error.Message == "" {
		return &UpstreamError{Status: resp.StatusCode, Body: truncate(body)}
	}
	switch {
	case resp.StatusCode == http.StatusServiceUnavailable && e.Error.Code == CodeNotReady:
		return fmt.Errorf("%w: %s", ErrNotReady, e.Error.Message)
	case resp.StatusCode == http.StatusServiceUnavailable && e.Error.Code == CodeOverloaded:
		secs, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
		return &OverloadedError{RetryAfter: time.Duration(secs) * time.Second}
	case resp.StatusCode == http.StatusBadRequest:
		return &BadRequestError{Param: e.Error.Param, Code: e.Error.Code, Message: e.Error.Message}
	}
	return &UpstreamError{Status: resp.StatusCode, Body: truncate(body)}
}

func truncate(b []byte) string {
	if len(b) > upstreamBodyLimit {
		b = b[:upstreamBodyLimit]
	}
	return string(b)
}
