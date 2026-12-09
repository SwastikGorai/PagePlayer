package api

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/SwastikGorai/PagePlayer/internal/audio"
	"github.com/SwastikGorai/PagePlayer/internal/service"
	"github.com/SwastikGorai/PagePlayer/internal/store"
	"github.com/SwastikGorai/PagePlayer/web/badge"
)

//go:embed openapi.yaml
var openAPI []byte

const immutableCache = "public, max-age=31536000, immutable"

var statusOf = map[service.Kind]int{
	service.Invalid:      http.StatusBadRequest,
	service.Unauthorized: http.StatusUnauthorized,
	service.Forbidden:    http.StatusForbidden,
	service.NotFound:     http.StatusNotFound,
	service.Conflict:     http.StatusConflict,
	service.TooMany:      http.StatusTooManyRequests,
}

type Handlers struct {
	svc     *service.Service
	limiter *RateLimiter
	log     *slog.Logger
}

func NewHandlers(svc *service.Service, log *slog.Logger) *Handlers {
	return &Handlers{svc: svc, limiter: &RateLimiter{}, log: log}
}

func writeError(c *gin.Context, status int, msg string) {
	c.Header("Cache-Control", "no-store")
	c.AbortWithStatusJSON(status, ErrorResponse{msg})
}

func (h *Handlers) fail(c *gin.Context, err error) {
	var known *service.Error
	if errors.As(err, &known) {
		writeError(c, statusOf[known.Kind], known.Msg)
		return
	}
	h.log.Error("request failed", "path", c.Request.URL.Path, "error", err)
	writeError(c, http.StatusInternalServerError, "internal error")
}

func (h *Handlers) reply(c *gin.Context, status int, body any, err error) {
	if err != nil {
		h.fail(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(status, body)
}

func bind(c *gin.Context, v any) bool {
	if err := c.ShouldBindJSON(v); err != nil {
		writeError(c, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return false
	}
	return true
}

func allowOrigin(c *gin.Context, err error) {
	if origin := c.GetHeader("Origin"); origin != "" && err == nil {
		c.Header("Access-Control-Allow-Origin", origin)
		c.Header("Vary", "Origin")
	}
}

func (h *Handlers) Health(c *gin.Context) {
	h.reply(c, http.StatusOK, h.svc.Health(c.Request.Context()), nil)
}

func (h *Handlers) OpenAPI(c *gin.Context) {
	c.Data(http.StatusOK, "application/yaml", openAPI)
}

func (h *Handlers) Badge(c *gin.Context) {
	c.Header("Cache-Control", "public, max-age=3600")
	c.Header("ETag", badge.ETag)
	if c.GetHeader("If-None-Match") == badge.ETag {
		c.Status(http.StatusNotModified)
		return
	}
	c.Data(http.StatusOK, "text/javascript; charset=utf-8", badge.JS)
}

func (h *Handlers) Resolve(c *gin.Context) {
	var req ResolveRequest
	if !bind(c, &req) || h.limiter.reject(c, "key:"+req.SiteKey, keyLimitPerMin) {
		return
	}
	res, err := h.svc.Resolve(c.Request.Context(), req.SiteKey, req.URL, c.GetHeader("Origin"))
	allowOrigin(c, err)
	h.reply(c, http.StatusOK, res, err)
}

func (h *Handlers) Lookup(c *gin.Context) {
	res, err := h.svc.Lookup(c.Request.Context(), c.Query("site_key"), c.Query("url"), c.GetHeader("Origin"))
	allowOrigin(c, err)
	h.reply(c, http.StatusOK, res, err)
}

func (h *Handlers) Job(c *gin.Context) {
	res, err := h.svc.Job(c.Request.Context(), c.Param("id"), c.GetHeader("Origin"))
	allowOrigin(c, err)
	h.reply(c, http.StatusOK, res, err)
}

func (h *Handlers) Revalidate(c *gin.Context) {
	var req RevalidateRequest
	if h.limiter.reject(c, "revalidate:"+c.Param("id"), keyLimitPerMin) || !bind(c, &req) {
		return
	}
	res, err := h.svc.Revalidate(c.Request.Context(), c.Param("id"), bearer(c), req.URL)
	h.reply(c, http.StatusAccepted, res, err)
}

// RevalidateSite serves the dashboard and console buttons; the session+Owned
// and admin-token route guards carry the authentication, so no site secret.
func (h *Handlers) RevalidateSite(c *gin.Context) {
	var req RevalidateRequest
	if h.limiter.reject(c, "revalidate:"+c.Param("id"), keyLimitPerMin) || !bind(c, &req) {
		return
	}
	res, err := h.svc.RevalidateSite(c.Request.Context(), c.Param("id"), req.URL)
	h.reply(c, http.StatusAccepted, res, err)
}

func (h *Handlers) Audio(c *gin.Context) {
	key := strings.TrimPrefix(c.Param("key"), "/")
	obj, err := h.svc.Audio(c.Request.Context(), key, store.GetOptions{Range: c.GetHeader("Range"), IfNoneMatch: c.GetHeader("If-None-Match")})
	var known *service.Error
	if err != nil && !errors.As(err, &known) {
		h.log.Error("audio", "key", key, "error", err)
		writeError(c, http.StatusBadGateway, "the blob store is unavailable")
		return
	}
	if err != nil {
		h.fail(c, err)
		return
	}
	defer obj.Body.Close()
	c.Header("Cache-Control", immutableCache)
	c.Header("Accept-Ranges", "bytes")
	c.Header("Access-Control-Allow-Origin", "*")
	if obj.ETag != "" {
		c.Header("ETag", obj.ETag)
	}
	if obj.ContentRange != "" {
		c.Header("Content-Range", obj.ContentRange)
	}
	if obj.Status != http.StatusNotModified {
		c.Header("Content-Type", contentType(key, obj.ContentType))
		if obj.Size >= 0 {
			c.Header("Content-Length", strconv.FormatInt(obj.Size, 10))
		}
	}
	c.Status(obj.Status)
	c.Writer.WriteHeaderNow()
	if c.Request.Method != http.MethodHead {
		io.Copy(c.Writer, obj.Body)
	}
}

func contentType(key, stored string) string {
	if strings.HasPrefix(key, "art/") && (stored == "image/jpeg" || stored == "image/png") {
		return stored
	}
	return audio.ContentType
}

func artwork(c *gin.Context) ([]byte, bool) {
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		writeError(c, http.StatusRequestEntityTooLarge, fmt.Sprintf("artwork must be at most %d MB", maxArtwork>>20))
		return nil, false
	}
	return body, true
}

func (h *Handlers) UploadArtwork(c *gin.Context) {
	if body, ok := artwork(c); ok {
		site, err := h.svc.UploadArtwork(c.Request.Context(), c.Param("id"), body)
		h.reply(c, http.StatusOK, site, err)
	}
}

func (h *Handlers) Feed(c *gin.Context) {
	slug, ok := strings.CutSuffix(c.Param("file"), ".xml")
	if !ok {
		writeError(c, http.StatusNotFound, "not found")
		return
	}
	f, err := h.svc.Feed(c.Request.Context(), slug)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.Header("ETag", f.ETag)
	c.Header("Cache-Control", "public, max-age=300")
	if !f.Modified.IsZero() {
		c.Header("Last-Modified", f.Modified.UTC().Format(http.TimeFormat))
	}
	if inm := c.GetHeader("If-None-Match"); inm == f.ETag || inm == "" && notModifiedSince(c.GetHeader("If-Modified-Since"), f.Modified) {
		c.Status(http.StatusNotModified)
		return
	}
	c.Data(http.StatusOK, "application/rss+xml; charset=utf-8", f.Body)
}

func notModifiedSince(header string, modified time.Time) bool {
	since, err := http.ParseTime(header)
	return err == nil && !modified.IsZero() && !modified.Truncate(time.Second).After(since)
}

func (h *Handlers) CreateSite(c *gin.Context) {
	var in service.SiteInput
	if !bind(c, &in) {
		return
	}
	site, err := h.svc.CreateSite(c.Request.Context(), in)
	h.reply(c, http.StatusCreated, site, err)
}

func (h *Handlers) ListSites(c *gin.Context) {
	sites, err := h.svc.Sites(c.Request.Context(), c.Query("account"))
	h.reply(c, http.StatusOK, sites, err)
}

func (h *Handlers) GetSite(c *gin.Context) {
	site, err := h.svc.Site(c.Request.Context(), c.Param("id"))
	h.reply(c, http.StatusOK, site, err)
}

func (h *Handlers) UpdateSite(c *gin.Context) {
	var in service.SiteInput
	if !bind(c, &in) {
		return
	}
	site, err := h.svc.UpdateSite(c.Request.Context(), c.Param("id"), in)
	h.reply(c, http.StatusOK, site, err)
}

func (h *Handlers) RotateKeys(c *gin.Context) {
	site, err := h.svc.RotateKeys(c.Request.Context(), c.Param("id"))
	h.reply(c, http.StatusOK, site, err)
}

func (h *Handlers) ListJobs(c *gin.Context) {
	jobs, err := h.svc.Jobs(c.Request.Context(), c.Param("id"))
	h.reply(c, http.StatusOK, jobs, err)
}

func (h *Handlers) ListRevisions(c *gin.Context) {
	revisions, err := h.svc.Revisions(c.Request.Context(), c.Param("id"))
	h.reply(c, http.StatusOK, revisions, err)
}

func (h *Handlers) UpdatePost(c *gin.Context) {
	var req PostPatchRequest
	if !bind(c, &req) {
		return
	}
	if req.InFeed == nil {
		writeError(c, http.StatusBadRequest, "in_feed is required")
		return
	}
	post, err := h.svc.SetPostInFeed(c.Request.Context(), c.Param("id"), c.Param("post"), *req.InFeed)
	h.reply(c, http.StatusOK, post, err)
}

func (h *Handlers) Prewarm(c *gin.Context) {
	report, err := h.svc.Prewarm(c.Request.Context(), c.Param("id"))
	h.reply(c, http.StatusOK, report, err)
}
