package api

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
)

type RouterConfig struct {
	AdminToken string
	TrustProxy bool
}

func NewRouter(h *Handlers, cfg RouterConfig, log *slog.Logger) http.Handler {
	gin.SetMode(gin.ReleaseMode)
	binding.EnableDecoderDisallowUnknownFields = true
	g := gin.New()
	g.HandleMethodNotAllowed = true
	if cfg.TrustProxy {
		g.SetTrustedProxies([]string{"0.0.0.0/0", "::/0"})
	} else {
		g.SetTrustedProxies(nil)
	}
	g.Use(RequestLog(log), Preflight())

	g.GET("/healthz", h.Health)
	g.GET("/openapi.yaml", h.OpenAPI)
	g.GET("/badge.js", h.Badge)
	g.GET("/audio/*key", h.Audio)
	g.HEAD("/audio/*key", h.Audio)
	g.GET("/feed/:file", h.Feed)

	v1 := g.Group("/v1")
	{
		v1.POST("/resolve", h.limiter.PerIP(), h.Resolve)
		v1.GET("/jobs/:id", h.limiter.PerIP(), h.Job)
		v1.POST("/sites/:id/revalidate", h.Revalidate)
	}

	admin := g.Group("/admin", AdminAuth(cfg.AdminToken))
	{
		admin.POST("/sites", h.CreateSite)
		admin.GET("/sites", h.ListSites)
		admin.GET("/sites/:id", h.GetSite)
		admin.PATCH("/sites/:id", h.UpdateSite)
		admin.POST("/sites/:id/rotate-keys", h.RotateKeys)
		admin.GET("/sites/:id/jobs", h.ListJobs)
		admin.GET("/sites/:id/revisions", h.ListRevisions)
		admin.PATCH("/sites/:id/posts/:post", h.UpdatePost)
		admin.POST("/sites/:id/prewarm", h.Prewarm)
	}
	return g
}
