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
