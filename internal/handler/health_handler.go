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
	db    domain.HealthChecker
	redis domain.HealthChecker
}

func NewHealthHandler(db, redis domain.HealthChecker) *HealthHandler {
	return &HealthHandler{db: db, redis: redis}
}

type HealthResponse struct {
	Status   string `json:"status" example:"ok"`
	Database string `json:"database" example:"up"`
	Redis    string `json:"redis" example:"up"`
}

// Check godoc
// @Summary      Health check
// @Description  Returns API, PostgreSQL, and Redis connectivity status
// @Tags         System
// @Produce      json
// @Success      200  {object}  response.Envelope{data=HealthResponse}
// @Failure      503  {object}  response.Envelope{data=HealthResponse}
// @Router       /health [get]
func (h *HealthHandler) Check(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()

	res := HealthResponse{
		Status:   "ok",
		Database: "up",
		Redis:    "up",
	}

	healthy := true
	if h.db != nil {
		if err := h.db.Ping(ctx); err != nil {
			res.Database = "down"
			healthy = false
		}
	}

	if h.redis == nil {
		res.Redis = "disabled"
	} else if err := h.redis.Ping(ctx); err != nil {
		res.Redis = "down"
		healthy = false
	}

	if !healthy {
		res.Status = "degraded"
		c.JSON(http.StatusServiceUnavailable, response.Envelope{
			Success: false,
			Data:    res,
			Error: &response.ErrorBody{
				Code:    "DEPENDENCY_UNAVAILABLE",
				Message: "one or more backend dependencies failed health check",
			},
		})
		return
	}

	response.OK(c, res)
}
