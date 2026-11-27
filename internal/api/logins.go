package api

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/markbates/goth"

	"github.com/SwastikGorai/PagePlayer/internal/service"
	"github.com/SwastikGorai/PagePlayer/internal/store"
)

const (
	loginStateCookie = "pp_login"
	loginStateMaxAge = 600
)

var (
	githubEmailsURL = "https://api.github.com/user/emails"
	providerClient  = &http.Client{Timeout: 10 * time.Second}
)

func (h *Handlers) setLoginState(c *gin.Context, value string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name: loginStateCookie, Value: value, Path: "/v1/auth/", MaxAge: maxAge, HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(h.svc.Cfg.PublicBaseURL, "https://"),
	})
}

func (h *Handlers) loginProvider(c *gin.Context) (goth.Provider, bool) {
	p, ok := h.svc.Logins[c.Param("provider")]
	if !ok {
		writeError(c, http.StatusNotFound, "this sign-in provider is not enabled")
		return nil, false
	}
	return p, !h.limiter.reject(c, "provider-ip:"+c.ClientIP(), loginPerIPMin)
}

func (h *Handlers) ProviderStart(c *gin.Context) {
	p, ok := h.loginProvider(c)
	if !ok {
		return
	}
	b := make([]byte, 32)
	rand.Read(b)
	state := hex.EncodeToString(b)
	sess, err := p.BeginAuth(state)
	if err != nil {
		h.fail(c, err)
		return
	}
	authURL, err := sess.GetAuthURL()
	if err != nil {
		h.fail(c, err)
		return
	}
	h.setLoginState(c, state+"."+base64.RawURLEncoding.EncodeToString([]byte(sess.Marshal())), loginStateMaxAge)
	c.Redirect(http.StatusFound, authURL)
}

func (h *Handlers) ProviderCallback(c *gin.Context) {
	p, ok := h.loginProvider(c)
	if !ok {
		return
	}
	saved, _ := c.Cookie(loginStateCookie)
	h.setLoginState(c, "", -1)
	_, token, err := h.providerAccount(c, p, saved)
	if err != nil {
		var known *service.Error
		msg := "sign-in failed; try again"
		if errors.As(err, &known) {
			msg = known.Msg
		} else {
			h.log.Warn("provider sign-in", "provider", p.Name(), "error", err)
		}
		c.Redirect(http.StatusFound, "/app/?login_error="+url.QueryEscape(msg)+"#/login")
		return
	}
	h.setSession(c, token, int(h.svc.Cfg.SessionTTL.Seconds()))
	c.Redirect(http.StatusFound, "/app/#/")
}

func (h *Handlers) providerAccount(c *gin.Context, p goth.Provider, saved string) (store.Account, string, error) {
	state, data, _ := strings.Cut(saved, ".")
	got := c.Query("state")
	if state == "" || subtle.ConstantTimeCompare([]byte(state), []byte(got)) != 1 {
		return store.Account{}, "", errors.New("state mismatch")
	}
	raw, err := base64.RawURLEncoding.DecodeString(data)
	if err != nil {
		return store.Account{}, "", err
	}
	sess, err := p.UnmarshalSession(string(raw))
	if err != nil {
		return store.Account{}, "", err
	}
	if _, err := sess.Authorize(p, c.Request.URL.Query()); err != nil {
		return store.Account{}, "", err
	}
	user, err := p.FetchUser(sess)
	if err != nil {
		return store.Account{}, "", err
	}
	email := ""
	switch p.Name() {
	case "google":
		if user.RawData["verified_email"] == true {
			email = user.Email
		}
	case "github":
		if email, err = githubVerifiedEmail(c, user.AccessToken); err != nil {
			return store.Account{}, "", err
		}
	}
	return h.svc.ProviderLogin(c.Request.Context(), p.Name(), user.UserID, email)
}

func githubVerifiedEmail(c *gin.Context, accessToken string) (string, error) {
	req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodGet, githubEmailsURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := providerClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("github emails: %s", resp.Status)
	}
	var emails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&emails); err != nil {
		return "", err
	}
	for _, e := range emails {
		if e.Primary && e.Verified {
			return e.Email, nil
		}
	}
	return "", nil
}
