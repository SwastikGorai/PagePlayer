package api

import (
	"io/fs"
	"log/slog"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"

	"github.com/SwastikGorai/PagePlayer/web"
)

type RouterConfig struct {
	AdminToken string
	TrustProxy bool
}

func newEngine(h *Handlers, cfg RouterConfig, log *slog.Logger) (*gin.Engine, *gin.RouterGroup) {
	gin.SetMode(gin.ReleaseMode)
	binding.EnableDecoderDisallowUnknownFields = true
	g := gin.New()
	g.HandleMethodNotAllowed = true
	if cfg.TrustProxy {
		g.SetTrustedProxies([]string{"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "::1/128", "fc00::/7"})
	} else {
		g.SetTrustedProxies(nil)
	}
	g.Use(RequestLog(log), Preflight())

	g.GET("/openapi.yaml", h.OpenAPI)
	static := g.Group("/", StaticHeaders)
	static.StaticFS("/ui", http.FS(web.Dir("shared")))
	static.StaticFileFS("/tokens.css", "tokens.css", http.FS(web.Dir("site/assets")))
	return g, static
}

func NewRouter(h *Handlers, cfg RouterConfig, log *slog.Logger) http.Handler {
	g, static := newEngine(h, cfg, log)
	g.GET("/healthz", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok"}) })
	g.GET("/badge.js", h.Badge)
	g.GET("/audio/*key", h.Audio)
	g.HEAD("/audio/*key", h.Audio)
	g.GET("/feed/:file", h.Feed)
	g.HEAD("/feed/:file", h.Feed)
	{
		g.Group("/app", AppHeaders).StaticFS("", http.FS(web.Dir("app")))
		site := static.Group("/", SiteHeaders)
		site.GET("/", func(c *gin.Context) { c.FileFromFS("/", http.FS(web.Dir("site"))) })
		for _, dir := range []string{"assets", "demo", "badge"} {
			site.StaticFS("/"+dir, http.FS(web.Dir("site/"+dir)))
		}
		notFound, err := fs.ReadFile(web.Dir("site"), "404.html")
		if err != nil {
			panic(err)
		}
		g.NoRoute(func(c *gin.Context) {
			if c.Request.Method != http.MethodGet || !strings.Contains(c.GetHeader("Accept"), "text/html") {
				return
			}
			SiteHeaders(c)
			c.Header("X-Content-Type-Options", "nosniff")
			c.Data(http.StatusNotFound, "text/html; charset=utf-8", notFound)
		})
	}

	v1 := g.Group("/v1")
	{
		v1.POST("/resolve", h.limiter.PerIP(), h.Resolve)
		v1.GET("/jobs/:id", h.limiter.PerIP(), h.Job)
		v1.GET("/lookup", h.limiter.PerIP(), h.Lookup)
		v1.POST("/sites/:id/revalidate", h.limiter.PerIP(), h.Revalidate)
	}
	if h.svc.Cfg.BillingOn {
		v1.POST("/billing/webhook", h.BillingWebhook)
	}

	v1.GET("/plans", h.PublicPlans)

	auth := g.Group("/v1/auth", SameOrigin())
	{
		auth.POST("/signup", h.Signup)
		auth.POST("/login", h.Login)
		auth.POST("/logout", h.Logout)
		auth.POST("/verify", h.VerifyEmail)
		auth.POST("/forgot", h.Forgot)
		auth.POST("/reset", h.ResetPassword)
		auth.GET("/:provider/start", h.ProviderStart)
		auth.GET("/:provider/callback", h.ProviderCallback)
	}

	me := g.Group("/v1/me", SameOrigin(), h.Session())
	{
		me.GET("", h.Me)
		me.PATCH("", h.ChangePassword)
		me.DELETE("", h.DeleteMe)
		me.POST("/verify-email", h.ResendVerification)
		me.GET("/engines", h.MyEngines)
		me.GET("/sites", h.MySites)
		me.POST("/sites", h.CreateMySite)
		me.GET("/sites/:id", h.MySite)
		me.PATCH("/sites/:id", h.UpdateMySite)
		me.PUT("/sites/:id/artwork", h.UploadMyArtwork)
		me.DELETE("/sites/:id", h.DeleteMySite)
		me.POST("/sites/:id/verify-domain", h.VerifyDomain)
		me.POST("/sites/:id/preview", h.Owned, h.PreviewMySite)
		me.GET("/sites/:id/preview/document", h.Owned, h.PreviewSiteDocument)
		me.POST("/sites/:id/rotate-keys", h.Owned, h.RotateKeys)
		me.GET("/sites/:id/jobs", h.Owned, h.ListJobs)
		me.GET("/sites/:id/posts", h.Owned, h.ListPosts)
		me.PATCH("/sites/:id/posts/:post", h.Owned, h.UpdatePost)
		me.POST("/sites/:id/prewarm", h.Owned, h.PrewarmLimit, h.Prewarm)
		me.POST("/sites/:id/revalidate", h.Owned, h.RevalidateSite)
		if h.svc.Cfg.BillingOn {
			me.GET("/billing", h.MyBilling)
			me.GET("/billing/preview", h.BillingPreview)
			me.POST("/billing/trial", h.StartTrial)
			me.POST("/billing/subscribe", h.Subscribe)
			me.POST("/billing/checkout/cancel", h.CancelCheckout)
		}
	}

	return g
}

func NewAdminRouter(h *Handlers, cfg RouterConfig, log *slog.Logger) http.Handler {
	g, static := newEngine(h, cfg, log)
	g.GET("/healthz", h.Health)
	g.GET("/", func(c *gin.Context) { c.Redirect(http.StatusFound, "/console/") })
	static.StaticFS("/console", http.FS(web.Dir("console")))

	admin := g.Group("/admin", AdminAuth(cfg.AdminToken))
	{
		admin.POST("/sites", h.CreateSite)
		admin.GET("/sites", h.ListSites)
		admin.GET("/sites/:id", h.GetSite)
		admin.PATCH("/sites/:id", h.UpdateSite)
		admin.PUT("/sites/:id/artwork", h.UploadArtwork)
		admin.DELETE("/sites/:id", h.DeleteSite)
		admin.POST("/sites/:id/rotate-keys", h.RotateKeys)
		admin.GET("/sites/:id/jobs", h.ListJobs)
		admin.GET("/sites/:id/revisions", h.ListRevisions)
		admin.GET("/sites/:id/posts", h.ListPosts)
		admin.GET("/overview", h.Overview)
		admin.GET("/engines", h.AllEngines)
		admin.PATCH("/sites/:id/posts/:post", h.UpdatePost)
		admin.POST("/sites/:id/prewarm", h.Prewarm)
		admin.POST("/sites/:id/revalidate", h.RevalidateSite)
		admin.POST("/sites/:id/preview", h.PreviewSite)
		admin.GET("/plans", h.ListPlans)
		admin.POST("/plans", h.CreatePlan)
		admin.PATCH("/plans/:id", h.UpdatePlan)
		admin.POST("/plans/:id/cashfree", h.SyncPlan)
		admin.GET("/accounts", h.ListAccounts)
		admin.GET("/accounts/:id", h.GetAccount)
		admin.PATCH("/accounts/:id", h.UpdateAccount)
		admin.DELETE("/accounts/:id", h.DeleteAccount)
		admin.POST("/accounts/:id/reset-link", h.ResetLink)
	}
	return g
}
