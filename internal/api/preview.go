package api

import (
	"net/http"
	"net/url"

	"github.com/gin-gonic/gin"

	"github.com/SwastikGorai/PagePlayer/internal/service"
	"github.com/SwastikGorai/PagePlayer/web/picker"
)

const previewPerMin = 120

func (h *Handlers) PreviewMySite(c *gin.Context) {
	var in service.PreviewInput
	if h.limiter.reject(c, "preview:"+account(c).ID, previewPerMin) || !bind(c, &in) {
		return
	}
	site, err := h.svc.Site(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	res, err := h.svc.Preview(c.Request.Context(), site, in)
	h.reply(c, http.StatusOK, res, err)
}

// PreviewDocument serves the fetched page into a sandboxed iframe: its own CSP
// allows only the inlined picker script, and the document stays sandboxed even
// when opened directly. The dashboard pre-flights with the JSON preview, so a
// bad URL answers with the normal JSON error.
func (h *Handlers) PreviewSiteDocument(c *gin.Context) {
	if h.limiter.reject(c, "preview:"+account(c).ID, previewPerMin) {
		return
	}
	site, err := h.svc.Site(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	doc, pageURL, err := h.svc.PreviewDocument(c.Request.Context(), site, c.Query("url"))
	if err != nil {
		h.fail(c, err)
		return
	}
	base := "none"
	if u, err := url.Parse(pageURL); err == nil && u.Host != "" {
		base = u.Scheme + "://" + u.Host
	}
	c.Header("Content-Security-Policy", "sandbox allow-scripts; default-src 'none'; script-src '"+picker.Hash+
		"'; style-src 'unsafe-inline' https: http:; img-src https: http: data: blob:; font-src https: http: data:;"+
		" connect-src 'none'; media-src 'none'; frame-src 'none'; object-src 'none'; form-action 'none';"+
		" base-uri "+base+"; frame-ancestors 'self'")
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, "text/html; charset=utf-8", doc)
}

func (h *Handlers) PreviewSite(c *gin.Context) {
	var in service.PreviewInput
	if h.limiter.reject(c, "preview:"+c.Param("id"), previewPerMin) || !bind(c, &in) {
		return
	}
	site, err := h.svc.Site(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	res, err := h.svc.Preview(c.Request.Context(), site, in)
	h.reply(c, http.StatusOK, res, err)
}
