package api

import (
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/audio"
	"github.com/SwastikGorai/PagePlayer/internal/config"
	"github.com/SwastikGorai/PagePlayer/internal/extract"
	"github.com/SwastikGorai/PagePlayer/internal/queue"
	"github.com/SwastikGorai/PagePlayer/internal/store"
	"github.com/SwastikGorai/PagePlayer/internal/worker"
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

type segmentOut struct {
	Index      int    `json:"index"`
	URL        string `json:"url"`
	DurationMS int    `json:"duration_ms"`
}

type result struct {
	Status     string       `json:"status"`
	Mode       string       `json:"mode,omitempty"`
	AudioURL   string       `json:"audio_url,omitempty"`
	DurationMS int          `json:"duration_ms,omitempty"`
	Title      string       `json:"title,omitempty"`
	Stale      bool         `json:"stale,omitempty"`
	JobID      string       `json:"job_id,omitempty"`
	Segments   []segmentOut `json:"segments,omitempty"`
	GapMS      int          `json:"gap_ms,omitempty"`
	Error      string       `json:"error,omitempty"`
}

func failure(reason string) result {
	if strings.HasPrefix(reason, worker.QuotaExceeded) {
		return result{Status: worker.QuotaExceeded, Error: reason}
	}
	return result{Status: "failed", Error: reason}
}

func (s *Server) mode(site store.Site) string {
	if s.Cfg.PlaybackMode != config.PlaybackAuto && s.Cfg.PlaybackMode != "" {
		return string(s.Cfg.PlaybackMode)
	}
	return string(config.PlaybackModeFor(site.Engine))
}

func (s *Server) audioURL(key string) string {
	return strings.TrimRight(s.Cfg.AudioBaseURL, "/") + "/" + key
}

func (s *Server) resolve(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SiteKey string `json:"site_key"`
		URL     string `json:"url"`
		Version string `json:"v"`
	}
	if s.limited(w, "ip:"+s.clientIP(r), ipLimitPerMin) || !readJSON(w, r, &req) {
		return
	}
	site, err := s.DB.SiteByKey(r.Context(), req.SiteKey)
	if errors.Is(err, store.ErrNoRow) {
		writeError(w, http.StatusUnauthorized, "unknown site key")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	if !originAllowed(w, r, site) || s.limited(w, "key:"+site.ID, keyLimitPerMin) {
		return
	}
	post, _, err := s.Submit.Post(r.Context(), site, req.URL)
	switch {
	case errors.Is(err, worker.ErrSuspended), errors.Is(err, worker.ErrDomain):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, store.ErrCapExceeded):
		writeJSON(w, http.StatusOK, failure(worker.QuotaExceeded+": the site's daily cap on new posts is reached"))
	case errors.Is(err, extract.ErrInvalidURL):
		writeError(w, http.StatusBadRequest, err.Error())
	case err != nil:
		s.fail(w, err)
	default:
		res, err := s.resolvePost(r, site, post, true)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	}
}

func (s *Server) resolvePost(r *http.Request, site store.Site, post store.Post, enqueue bool) (result, error) {
	ctx := r.Context()
	if post.Status == store.PostRedirected && post.CanonicalPostID != nil {
		target, err := s.DB.PostByID(ctx, site.ID, *post.CanonicalPostID)
		if err != nil {
			return result{}, err
		}
		post = target
	}
	stale := post.Dirty || post.LastFetchedAt == nil || time.Since(*post.LastFetchedAt) > s.Cfg.RevalidateTTL

	if post.CurrentRevisionID != nil {
		rev, err := s.DB.RevisionByID(ctx, site.ID, *post.CurrentRevisionID)
		if err != nil {
			return result{}, err
		}
		res := result{Status: "ready", Mode: s.mode(site), AudioURL: s.audioURL(rev.AudioKey), DurationMS: rev.DurationMS, Title: post.Title}
		if stale && enqueue {
			if _, err := s.Submit.Enqueue(ctx, site, post.ID, queue.KindRevalidate, queue.PriorityRevalidate); err != nil {
				return result{}, err
			}
			res.Stale = true
		}
		return res, nil
	}

	latest, err := s.Queue.Latest(ctx, site.ID, post.ID)
	switch {
	case errors.Is(err, queue.ErrNoJob):
	case err != nil:
		return result{}, err
	case latest.Status == queue.StatusQueued || latest.Status == queue.StatusRunning:
		if enqueue {
			if _, err := s.Submit.Enqueue(ctx, site, post.ID, queue.KindGenerate, queue.PriorityVisitor); err != nil {
				return result{}, err
			}
		}
		return s.preparing(r, site, latest)
	case latest.Status == queue.StatusFailed && latest.FinishedAt != nil && time.Since(*latest.FinishedAt) < failedCooldown:
		return failure(latest.Error), nil
	}
	if post.Status == store.PostRejected && !stale {
		return failure(post.RejectReason), nil
	}
	if !enqueue {
		return failure("no audio was produced for this page"), nil
	}
	id, err := s.Submit.Enqueue(ctx, site, post.ID, queue.KindGenerate, queue.PriorityVisitor)
	if err != nil {
		return result{}, err
	}
	return result{Status: "preparing", Mode: s.mode(site), JobID: id}, nil
}

func (s *Server) preparing(r *http.Request, site store.Site, job queue.Job) (result, error) {
	res := result{Status: "preparing", Mode: s.mode(site), JobID: job.ID, GapMS: audio.GapMS}
	if job.RevisionID == nil {
		return res, nil
	}
	segments, err := s.DB.ReadySegments(r.Context(), site.ID, *job.RevisionID)
	if err != nil {
		return res, err
	}
	for _, seg := range segments {
		res.Segments = append(res.Segments, segmentOut{seg.Index, s.audioURL(seg.BlobKey), audio.DurationMS(seg.Bytes)})
	}
	return res, nil
}

func (s *Server) job(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.limited(w, "ip:"+s.clientIP(r), ipLimitPerMin) {
		return
	}
	if !uuidPattern.MatchString(id) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	job, err := s.Queue.Get(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	site, err := s.DB.SiteByID(r.Context(), job.SiteID)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !originAllowed(w, r, site) {
		return
	}
	var res result
	switch job.Status {
	case queue.StatusQueued, queue.StatusRunning:
		res, err = s.preparing(r, site, job)
	case queue.StatusFailed:
		res = failure(job.Error)
	default:
		var post store.Post
		if post, err = s.DB.PostByID(r.Context(), site.ID, job.PostID); err == nil {
			res, err = s.resolvePost(r, site, post, false)
		}
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) revalidate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	site, err := s.DB.SiteByID(r.Context(), id)
	if err != nil && !errors.Is(err, store.ErrNoRow) {
		s.fail(w, err)
		return
	}
	if err != nil || !sameSecret(hashSecret(bearer(r)), site.SecretHash) {
		writeError(w, http.StatusUnauthorized, "invalid site secret")
		return
	}
	if s.limited(w, "key:"+site.ID, keyLimitPerMin) || !readJSON(w, r, &req) {
		return
	}
	post, _, err := s.Submit.Post(r.Context(), site, req.URL)
	switch {
	case errors.Is(err, worker.ErrSuspended), errors.Is(err, worker.ErrDomain):
		writeError(w, http.StatusForbidden, err.Error())
		return
	case errors.Is(err, store.ErrCapExceeded):
		writeJSON(w, http.StatusTooManyRequests, failure(worker.QuotaExceeded+": the site's daily cap on new posts is reached"))
		return
	case errors.Is(err, extract.ErrInvalidURL):
		writeError(w, http.StatusBadRequest, err.Error())
		return
	case err != nil:
		s.fail(w, err)
		return
	}
	kind := queue.KindGenerate
	if post.CurrentRevisionID != nil {
		kind = queue.KindRevalidate
	}
	if err := s.DB.MarkPostDirty(r.Context(), site.ID, post.ID); err != nil {
		s.fail(w, err)
		return
	}
	jobID, err := s.Submit.Enqueue(r.Context(), site, post.ID, kind, queue.PriorityRevalidate)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"job_id": jobID, "post_id": post.ID})
}

func (s *Server) audio(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if (!strings.HasPrefix(key, "seg/") && !strings.HasPrefix(key, "rev/")) || store.ValidKey(key) != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	obj, err := s.Blobs.Get(r.Context(), key, store.GetOptions{Range: r.Header.Get("Range"), IfNoneMatch: r.Header.Get("If-None-Match")})
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		s.Log.Error("audio", "key", key, "error", err)
		writeError(w, http.StatusBadGateway, "the blob store is unavailable")
		return
	}
	defer obj.Body.Close()
	h := w.Header()
	h.Set("Cache-Control", immutableCache)
	h.Set("Accept-Ranges", "bytes")
	h.Set("Access-Control-Allow-Origin", "*")
	if obj.ETag != "" {
		h.Set("ETag", obj.ETag)
	}
	if obj.ContentRange != "" {
		h.Set("Content-Range", obj.ContentRange)
	}
	if obj.Status != http.StatusNotModified {
		h.Set("Content-Type", audio.ContentType)
		if obj.Size >= 0 {
			h.Set("Content-Length", strconv.FormatInt(obj.Size, 10))
		}
	}
	w.WriteHeader(obj.Status)
	if r.Method != http.MethodHead {
		io.Copy(w, obj.Body)
	}
}
