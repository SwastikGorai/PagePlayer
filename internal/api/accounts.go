package api

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/SwastikGorai/PagePlayer/internal/service"
	"github.com/SwastikGorai/PagePlayer/internal/store"
)

const (
	sessionCookie    = "pp_session"
	accountKey       = "account"
	signupPerIPMin   = 5
	loginPerIPMin    = 20
	loginPerEmailMin = 10
	verifyPerMin     = 10
	prewarmPerMin    = 1
	mailPerMin       = 2
)

func SameOrigin() gin.HandlerFunc {
	protection := http.NewCrossOriginProtection()
	return func(c *gin.Context) {
		if err := protection.Check(c.Request); err != nil {
			writeError(c, http.StatusForbidden, "cross-origin request rejected")
			return
		}
		c.Next()
	}
}

func (h *Handlers) Session() gin.HandlerFunc {
	return func(c *gin.Context) {
		token, _ := c.Cookie(sessionCookie)
		account, err := h.svc.Account(c.Request.Context(), token)
		if err != nil {
			h.fail(c, err)
			return
		}
		c.Set(accountKey, account)
		c.Next()
	}
}

func account(c *gin.Context) store.Account {
	return c.MustGet(accountKey).(store.Account)
}

func (h *Handlers) setSession(c *gin.Context, token string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name: sessionCookie, Value: token, Path: "/", MaxAge: maxAge, HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(h.svc.Cfg.PublicBaseURL, "https://"),
	})
}

func (h *Handlers) signIn(c *gin.Context, status int, account store.Account, token string, err error) {
	if err == nil {
		h.setSession(c, token, int(h.svc.Cfg.SessionTTL.Seconds()))
	}
	h.reply(c, status, account, err)
}

func (h *Handlers) Signup(c *gin.Context) {
	var req CredentialsRequest
	if h.limiter.reject(c, "signup:"+c.ClientIP(), signupPerIPMin) || !bind(c, &req) {
		return
	}
	account, token, err := h.svc.Signup(c.Request.Context(), req.Email, req.Password)
	if err == nil && token == "" {
		h.reply(c, http.StatusAccepted, gin.H{"check_email": true}, nil)
		return
	}
	h.signIn(c, http.StatusCreated, account, token, err)
}

func (h *Handlers) VerifyEmail(c *gin.Context) {
	var req TokenRequest
	if h.limiter.reject(c, "token:"+c.ClientIP(), loginPerIPMin) || !bind(c, &req) {
		return
	}
	h.reply(c, http.StatusOK, gin.H{}, h.svc.VerifyEmail(c.Request.Context(), req.Token))
}

func (h *Handlers) ResendVerification(c *gin.Context) {
	if h.limiter.reject(c, "resend:"+account(c).ID, mailPerMin) {
		return
	}
	h.reply(c, http.StatusOK, gin.H{}, h.svc.ResendVerification(c.Request.Context(), account(c)))
}

func (h *Handlers) Forgot(c *gin.Context) {
	var req EmailRequest
	if h.limiter.reject(c, "forgot-ip:"+c.ClientIP(), signupPerIPMin) || !bind(c, &req) ||
		h.limiter.reject(c, "forgot-email:"+strings.ToLower(strings.TrimSpace(req.Email)), mailPerMin) {
		return
	}
	h.svc.Forgot(req.Email)
	h.reply(c, http.StatusOK, gin.H{}, nil)
}

func (h *Handlers) ResetPassword(c *gin.Context) {
	var req ResetRequest
	if h.limiter.reject(c, "token:"+c.ClientIP(), loginPerIPMin) || !bind(c, &req) {
		return
	}
	h.reply(c, http.StatusOK, gin.H{}, h.svc.ResetPassword(c.Request.Context(), req.Token, req.Password))
}

func (h *Handlers) ResetLink(c *gin.Context) {
	url, err := h.svc.ResetLink(c.Request.Context(), c.Param("id"))
	h.reply(c, http.StatusOK, gin.H{"url": url}, err)
}

func (h *Handlers) Login(c *gin.Context) {
	var req CredentialsRequest
	if h.limiter.reject(c, "login-ip:"+c.ClientIP(), loginPerIPMin) || !bind(c, &req) ||
		h.limiter.reject(c, "login-email:"+strings.ToLower(strings.TrimSpace(req.Email)), loginPerEmailMin) {
		return
	}
	account, token, err := h.svc.Login(c.Request.Context(), req.Email, req.Password)
	h.signIn(c, http.StatusOK, account, token, err)
}

func (h *Handlers) Logout(c *gin.Context) {
	token, _ := c.Cookie(sessionCookie)
	err := h.svc.Logout(c.Request.Context(), token)
	h.setSession(c, "", -1)
	h.reply(c, http.StatusOK, gin.H{}, err)
}

func (h *Handlers) Me(c *gin.Context) {
	view, err := h.svc.AccountView(c.Request.Context(), account(c).ID)
	h.reply(c, http.StatusOK, view, err)
}

func (h *Handlers) MyEngines(c *gin.Context) {
	engines, err := h.svc.Engines(c.Request.Context(), account(c))
	h.reply(c, http.StatusOK, engines, err)
}

func (h *Handlers) PublicPlans(c *gin.Context) {
	plans, err := h.svc.PublicPlans(c.Request.Context())
	h.reply(c, http.StatusOK, plans, err)
}

func (h *Handlers) ListPlans(c *gin.Context) {
	plans, err := h.svc.Plans(c.Request.Context())
	h.reply(c, http.StatusOK, plans, err)
}

func (h *Handlers) CreatePlan(c *gin.Context) {
	var in service.PlanInput
	if !bind(c, &in) {
		return
	}
	plan, err := h.svc.CreatePlan(c.Request.Context(), in)
	h.reply(c, http.StatusCreated, plan, err)
}

func (h *Handlers) UpdatePlan(c *gin.Context) {
	var in service.PlanInput
	if !bind(c, &in) {
		return
	}
	plan, err := h.svc.UpdatePlan(c.Request.Context(), c.Param("id"), in)
	h.reply(c, http.StatusOK, plan, err)
}

func (h *Handlers) ListAccounts(c *gin.Context) {
	accounts, err := h.svc.Accounts(c.Request.Context(), c.Query("status"), c.Query("q"))
	h.reply(c, http.StatusOK, accounts, err)
}

func (h *Handlers) GetAccount(c *gin.Context) {
	view, err := h.svc.AccountView(c.Request.Context(), c.Param("id"))
	h.reply(c, http.StatusOK, view, err)
}

func (h *Handlers) UpdateAccount(c *gin.Context) {
	var in service.AccountInput
	if !bind(c, &in) {
		return
	}
	view, err := h.svc.UpdateAccount(c.Request.Context(), c.Param("id"), in)
	h.reply(c, http.StatusOK, view, err)
}

func (h *Handlers) MySites(c *gin.Context) {
	sites, err := h.svc.SitesFor(c.Request.Context(), account(c).ID)
	h.reply(c, http.StatusOK, sites, err)
}

func (h *Handlers) CreateMySite(c *gin.Context) {
	var in service.SiteInput
	if !bind(c, &in) {
		return
	}
	site, err := h.svc.CreateSiteFor(c.Request.Context(), account(c), in)
	h.reply(c, http.StatusCreated, site, err)
}

func (h *Handlers) MySite(c *gin.Context) {
	site, err := h.svc.SiteFor(c.Request.Context(), account(c).ID, c.Param("id"))
	h.reply(c, http.StatusOK, site, err)
}

func (h *Handlers) UpdateMySite(c *gin.Context) {
	var in service.SiteInput
	if h.limiter.reject(c, "preview:"+account(c).ID, previewPerMin) || !bind(c, &in) {
		return
	}
	site, err := h.svc.UpdateSiteFor(c.Request.Context(), account(c).ID, c.Param("id"), in)
	h.reply(c, http.StatusOK, site, err)
}

func (h *Handlers) UploadMyArtwork(c *gin.Context) {
	if h.limiter.reject(c, "preview:"+account(c).ID, previewPerMin) {
		return
	}
	if body, ok := artwork(c); ok {
		site, err := h.svc.UploadArtworkFor(c.Request.Context(), account(c).ID, c.Param("id"), body)
		h.reply(c, http.StatusOK, site, err)
	}
}

func (h *Handlers) VerifyDomain(c *gin.Context) {
	var req VerifyDomainRequest
	if h.limiter.reject(c, "verify:"+account(c).ID, verifyPerMin) || !bind(c, &req) {
		return
	}
	site, err := h.svc.VerifyDomain(c.Request.Context(), account(c).ID, c.Param("id"), req.URL)
	h.reply(c, http.StatusOK, site, err)
}

func (h *Handlers) DeleteMySite(c *gin.Context) {
	err := h.svc.DeleteSiteFor(c.Request.Context(), account(c).ID, c.Param("id"))
	h.reply(c, http.StatusOK, gin.H{}, err)
}

func (h *Handlers) DeleteMe(c *gin.Context) {
	var req PasswordRequest
	if !bind(c, &req) {
		return
	}
	err := h.svc.DeleteOwnAccount(c.Request.Context(), account(c), req.Password)
	if err == nil {
		h.setSession(c, "", -1)
	}
	h.reply(c, http.StatusOK, gin.H{}, err)
}

func (h *Handlers) DeleteSite(c *gin.Context) {
	h.reply(c, http.StatusOK, gin.H{}, h.svc.DeleteSite(c.Request.Context(), c.Param("id")))
}

func (h *Handlers) DeleteAccount(c *gin.Context) {
	h.reply(c, http.StatusOK, gin.H{}, h.svc.DeleteAccount(c.Request.Context(), c.Param("id")))
}

func (h *Handlers) Owned(c *gin.Context) {
	if _, err := h.svc.SiteFor(c.Request.Context(), account(c).ID, c.Param("id")); err != nil {
		h.fail(c, err)
		return
	}
	c.Next()
}

func (h *Handlers) PrewarmLimit(c *gin.Context) {
	if !h.limiter.reject(c, "prewarm:"+c.Param("id"), prewarmPerMin) {
		c.Next()
	}
}

func (h *Handlers) ChangePassword(c *gin.Context) {
	var req ChangePasswordRequest
	if !bind(c, &req) {
		return
	}
	token, _ := c.Cookie(sessionCookie)
	err := h.svc.ChangePassword(c.Request.Context(), account(c), token, req.CurrentPassword, req.NewPassword)
	h.reply(c, http.StatusOK, gin.H{}, err)
}

func (h *Handlers) ListPosts(c *gin.Context) {
	posts, err := h.svc.Posts(c.Request.Context(), c.Param("id"))
	h.reply(c, http.StatusOK, posts, err)
}

func (h *Handlers) Overview(c *gin.Context) {
	overview, err := h.svc.Overview(c.Request.Context())
	h.reply(c, http.StatusOK, overview, err)
}

func (h *Handlers) AllEngines(c *gin.Context) {
	h.reply(c, http.StatusOK, h.svc.AllEngines(), nil)
}

func SiteHeaders(c *gin.Context) {
	c.Header("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
}

func StaticHeaders(c *gin.Context) {
	c.Header("Content-Security-Policy", "default-src 'self'; img-src 'self' https:; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Referrer-Policy", "same-origin")
	c.Header("Cache-Control", "no-cache")
	c.Next()
}

// AppHeaders serves the signed-in app, the only page allowed to load the
// Cashfree checkout SDK and submit to its hosted checkout. Chrome enforces
// form-action on redirect hops too, so both the gateway (sandbox/api) and the
// checkout UI hosts (payments-test/payments) must be listed; the SDK injects
// its loader styles, so style-src needs 'unsafe-inline'. The console stays on
// StaticHeaders.
func AppHeaders(c *gin.Context) {
	c.Header("Content-Security-Policy", "default-src 'self'; img-src 'self' https:; script-src 'self' https://sdk.cashfree.com; style-src 'self' 'unsafe-inline'; frame-src 'self' https://sdk.cashfree.com; base-uri 'none'; form-action 'self' https://sandbox.cashfree.com https://api.cashfree.com https://payments-test.cashfree.com https://payments.cashfree.com; frame-ancestors 'none'")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Referrer-Policy", "same-origin")
	c.Header("Cache-Control", "no-cache")
	c.Next()
}
