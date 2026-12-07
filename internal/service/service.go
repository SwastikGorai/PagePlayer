package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"os/exec"
	"regexp"
	"sync"
	"time"

	"github.com/markbates/goth"

	"github.com/SwastikGorai/PagePlayer/internal/cashfree"
	"github.com/SwastikGorai/PagePlayer/internal/config"
	"github.com/SwastikGorai/PagePlayer/internal/extract"
	"github.com/SwastikGorai/PagePlayer/internal/mailer"
	"github.com/SwastikGorai/PagePlayer/internal/queue"
	"github.com/SwastikGorai/PagePlayer/internal/store"
	"github.com/SwastikGorai/PagePlayer/internal/worker"
)

const (
	failedCooldown = 5 * time.Minute
	probeTimeout   = 3 * time.Second
	listLimit      = 100
)

type Kind int

const (
	Invalid Kind = iota + 1
	Unauthorized
	Forbidden
	NotFound
	Conflict
	TooMany
)

type Error struct {
	Kind Kind
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

func fail(kind Kind, msg string) error { return &Error{kind, msg} }

var errNotFound = fail(NotFound, "not found")

func lookup(err error) error {
	if errors.Is(err, store.ErrNoRow) || errors.Is(err, queue.ErrNoJob) {
		return errNotFound
	}
	return err
}

type Config struct {
	PublicBaseURL string
	AudioBaseURL  string
	PlaybackMode  config.PlaybackMode
	RevalidateTTL time.Duration
	Version       string
	SignupMode    config.SignupMode
	SessionTTL    time.Duration
	TermsURL      string
	PrivacyURL    string

	BlockedEmailDomains []string

	BillingOn    bool
	BillingTrial time.Duration
	BillingGrace time.Duration
	CashfreeEnv  string
	// CashfreeCurrency is the ISO code the plan and mandate are priced in; USD
	// by default, INR while the sandbox E2E runs without international cards.
	CashfreeCurrency string
}

type Service struct {
	DB       *store.DB
	Queue    *queue.Queue
	Blobs    store.BlobStore
	Submit   *worker.Submitter
	Pool     *worker.Pool
	Fetcher  *extract.Fetcher
	Mail     mailer.Sender
	Logins   map[string]goth.Provider
	MinWords int
	Cashfree cashfree.Client
	Cfg      Config

	previewMu sync.Mutex
	preview   *previewCache
}

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

func checkID(ids ...string) error {
	for _, id := range ids {
		if !uuidPattern.MatchString(id) {
			return errNotFound
		}
	}
	return nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func hashSecret(secret string) string {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:])
}

func sameSecret(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

type Health struct {
	Status    string                  `json:"status"`
	Version   string                  `json:"version"`
	Database  string                  `json:"database"`
	BlobStore string                  `json:"blob_store"`
	FFmpeg    string                  `json:"ffmpeg"`
	TTS       []worker.EndpointStatus `json:"tts"`
}

func (h Health) Failing() []string {
	var out []string
	for name, state := range map[string]string{"database": h.Database, "blob store": h.BlobStore, "ffmpeg": h.FFmpeg} {
		if state != "ok" {
			out = append(out, name+": "+state)
		}
	}
	for _, e := range h.TTS {
		if !e.Ready {
			out = append(out, "tts "+e.URL+": "+e.Error)
		}
	}
	return out
}

func (s *Service) Health(ctx context.Context) Health {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	h := Health{Status: "ok", Version: s.Cfg.Version, Database: "ok", BlobStore: "ok", FFmpeg: "ok", TTS: []worker.EndpointStatus{}}
	if err := s.DB.Pool.Ping(ctx); err != nil {
		h.Database = err.Error()
	}
	if _, err := s.Blobs.Head(ctx, "healthz/probe"); err != nil && !errors.Is(err, store.ErrNotFound) {
		h.BlobStore = err.Error()
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		h.FFmpeg = err.Error()
	}
	if s.Pool != nil {
		h.TTS = s.Pool.Status()
	}
	return h
}
