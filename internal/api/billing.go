package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func (h *Handlers) StartTrial(c *gin.Context) {
	var req TrialRequest
	if !bind(c, &req) {
		return
	}
	h.reply(c, http.StatusOK, gin.H{}, h.svc.StartTrial(c.Request.Context(), account(c), req.PlanID))
}

func (h *Handlers) MyBilling(c *gin.Context) {
	view, err := h.svc.BillingFor(c.Request.Context(), account(c))
	h.reply(c, http.StatusOK, view, err)
}

func (h *Handlers) BillingPreview(c *gin.Context) {
	preview, err := h.svc.BillingPreview(c.Request.Context(), account(c), c.Query("plan_id"))
	h.reply(c, http.StatusOK, preview, err)
}

func (h *Handlers) BillingWebhook(c *gin.Context) {
	body, err := c.GetRawData()
	if err != nil {
		writeError(c, http.StatusBadRequest, "unreadable webhook body")
		return
	}
	err = h.svc.VerifyWebhook(c.GetHeader("x-webhook-timestamp"), string(body), c.GetHeader("x-webhook-signature"))
	if err != nil {
		writeError(c, http.StatusBadRequest, "invalid webhook signature")
		return
	}
	c.Status(http.StatusOK)
}
