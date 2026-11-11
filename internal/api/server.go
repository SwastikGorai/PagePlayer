package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/config"
	"github.com/SwastikGorai/PagePlayer/internal/extract"
	"github.com/SwastikGorai/PagePlayer/internal/queue"
	"github.com/SwastikGorai/PagePlayer/internal/store"
	"github.com/SwastikGorai/PagePlayer/internal/worker"
	"github.com/SwastikGorai/PagePlayer/web/badge"
)

//go:embed openapi.yaml
var openAPI []byte

const (
	maxBody         = 64 << 10
	failedCooldown  = 5 * time.Minute
	probeTimeout    = 3 * time.Second
	immutableCache  = "public, max-age=31536000, immutable"
	listLimit       = 100
	contentTypeJSON = "application/json; charset=utf-8"
)

var (
	ipLimitPerMin  = 300
	keyLimitPerMin = 3000
)

type Config struct {
	PublicBaseURL string
	AudioBaseURL  string
	PlaybackMode  config.PlaybackMode
	RevalidateTTL time.Duration
	AdminToken    string
	TrustProxy    bool
	Version       string
}

type Server struct {
	DB      *store.DB
	Queue   *queue.Queue
	Blobs   store.BlobStore
	Submit  *worker.Submitter
	Pool    *worker.Pool
	Fetcher *extract.Fetcher
	Cfg     Config
	Log     *slog.Logger

	mu     sync.Mutex
	window int64
	counts map[string]int
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /openapi.yaml", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/yaml")
		w.Write(openAPI)
	})
	mux.HandleFunc("GET /badge.js", serveBadge)
	mux.HandleFunc("OPTIONS /v1/", preflight)
	mux.HandleFunc("POST /v1/resolve", s.resolve)
	mux.HandleFunc("GET /v1/jobs/{id}", s.job)
	mux.HandleFunc("POST /v1/sites/{id}/revalidate", s.revalidate)
	mux.HandleFunc("GET /audio/{key...}", s.audio)
	mux.HandleFunc("POST /admin/sites", s.admin(s.createSite))
	mux.HandleFunc("GET /admin/sites", s.admin(s.listSites))
	mux.HandleFunc("GET /admin/sites/{id}", s.admin(s.getSite))
	mux.HandleFunc("PATCH /admin/sites/{id}", s.admin(s.patchSite))
	mux.HandleFunc("POST /admin/sites/{id}/rotate-keys", s.admin(s.rotateKeys))
	mux.HandleFunc("GET /admin/sites/{id}/jobs", s.admin(s.listJobs))
	mux.HandleFunc("GET /admin/sites/{id}/revisions", s.admin(s.listRevisions))
	mux.HandleFunc("PATCH /admin/sites/{id}/posts/{post}", s.admin(s.patchPost))
	mux.HandleFunc("POST /admin/sites/{id}/prewarm", s.admin(s.prewarm))
	mux.HandleFunc("GET /feed/{file}", s.feed)
	return s.wrap(mux)
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (s *Server) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := randomHex(8)
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		sw.Header().Set("X-Request-Id", id)
		start := time.Now()
		defer func() {
			if p := recover(); p != nil {
				s.Log.Error("panic", "request_id", id, "path", r.URL.Path, "panic", p)
				writeError(sw, http.StatusInternalServerError, "internal error")
			}
			if r.URL.Path != "/healthz" {
				s.Log.Info("request", "request_id", id, "method", r.Method, "path", r.URL.Path,
					"status", sw.status, "ms", time.Since(start).Milliseconds())
			}
		}()
		next.ServeHTTP(sw, r)
	})
}

func serveBadge(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/javascript; charset=utf-8")
	h.Set("Cache-Control", "public, max-age=3600")
	h.Set("ETag", badge.ETag)
	if r.Header.Get("If-None-Match") == badge.ETag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Write(badge.JS)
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

func bearer(r *http.Request) string {
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return token
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", contentTypeJSON)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNoRow) || errors.Is(err, queue.ErrNoJob) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	s.Log.Error("request failed", "error", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return false
	}
	return true
}

func preflight(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
	h.Set("Access-Control-Allow-Methods", "GET, POST")
	h.Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
	h.Set("Access-Control-Max-Age", "600")
	h.Set("Vary", "Origin")
	w.WriteHeader(http.StatusNoContent)
}

func originAllowed(w http.ResponseWriter, r *http.Request, site store.Site) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || !extract.AllowedHost(u.Hostname(), site.Domains) {
		writeError(w, http.StatusForbidden, "this origin is not registered for the site")
		return false
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Vary", "Origin")
	return true
}

func (s *Server) clientIP(r *http.Request) string {
	if s.Cfg.TrustProxy {
		parts := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
		if ip := strings.TrimSpace(parts[len(parts)-1]); ip != "" {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) limited(w http.ResponseWriter, key string, limit int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now := time.Now().Unix() / 60; now != s.window || s.counts == nil {
		s.window, s.counts = now, map[string]int{}
	}
	s.counts[key]++
	if s.counts[key] <= limit {
		return false
	}
	w.Header().Set("Retry-After", "60")
	writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
	return true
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

func Check(ctx context.Context, db *store.DB, blobs store.BlobStore, pool *worker.Pool, version string) Health {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	h := Health{Status: "ok", Version: version, Database: "ok", BlobStore: "ok", FFmpeg: "ok", TTS: []worker.EndpointStatus{}}
	if err := db.Pool.Ping(ctx); err != nil {
		h.Database = err.Error()
	}
	if _, err := blobs.Head(ctx, "healthz/probe"); err != nil && !errors.Is(err, store.ErrNotFound) {
		h.BlobStore = err.Error()
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		h.FFmpeg = err.Error()
	}
	if pool != nil {
		h.TTS = pool.Status()
	}
	return h
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, Check(r.Context(), s.DB, s.Blobs, s.Pool, s.Cfg.Version))
}
