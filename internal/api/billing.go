package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/SwastikGorai/PagePlayer/internal/service"
)

func (h *Handlers) StartTrial(c *gin.Context) {
	var req TrialRequest
	if !bind(c, &req) {
		return
	}
	h.reply(c, http.StatusOK, gin.H{}, h.svc.StartTrial(c.Request.Context(), account(c), req.PlanID))
}

func (h *Handlers) Subscribe(c *gin.Context) {
	var req SubscribeRequest
	if !bind(c, &req) {
		return
	}
	view, err := h.svc.Subscribe(c.Request.Context(), account(c), service.SubscribeInput{
		PlanID: req.PlanID, Name: req.Name, Phone: req.Phone, Intent: req.Intent,
	})
	h.reply(c, http.StatusOK, view, err)
}

func (h *Handlers) CancelCheckout(c *gin.Context) {
	h.reply(c, http.StatusOK, gin.H{}, h.svc.CancelCheckout(c.Request.Context(), account(c)))
}

func (h *Handlers) SyncPlan(c *gin.Context) {
	plan, err := h.svc.SyncPlan(c.Request.Context(), c.Param("id"))
	h.reply(c, http.StatusOK, plan, err)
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
