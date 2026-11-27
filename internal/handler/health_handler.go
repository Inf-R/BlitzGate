package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/Inf-R/blitzgate/internal/domain"
	"github.com/Inf-R/blitzgate/pkg/response"
	"github.com/gin-gonic/gin"
)

type HealthHandler struct {
	db domain.HealthChecker
}

func NewHealthHandler(db domain.HealthChecker) *HealthHandler {
	return &HealthHandler{db: db}
}

type HealthResponse struct {
	Status   string `json:"status" example:"ok"`
	Database string `json:"database" example:"up"`
}

// Check godoc
// @Summary      Health check
// @Description  Returns API and PostgreSQL connectivity status
// @Tags         System
// @Produce      json
// @Success      200  {object}  response.Envelope{data=HealthResponse}
// @Failure      503  {object}  response.Envelope{data=HealthResponse}
// @Router       /health [get]
func (h *HealthHandler) Check(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()

	if err := h.db.Ping(ctx); err != nil {
		c.JSON(http.StatusServiceUnavailable, response.Envelope{
			Success: false,
			Data: HealthResponse{
				Status:   "degraded",
				Database: "down",
			},
			Error: &response.ErrorBody{
				Code:    "DATABASE_UNAVAILABLE",
				Message: "database health check failed",
			},
		})
		return
	}

	response.OK(c, HealthResponse{
		Status:   "ok",
		Database: "up",
	})
}
