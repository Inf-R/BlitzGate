package handler

import (
	"net/http"
	"strconv"

	"github.com/Inf-R/blitzgate/internal/domain"
	"github.com/Inf-R/blitzgate/internal/middleware"
	"github.com/Inf-R/blitzgate/pkg/response"
	"github.com/gin-gonic/gin"
)

type WebhookHandler struct {
	webhooks domain.WebhookService
}

func NewWebhookHandler(webhooks domain.WebhookService) *WebhookHandler {
	return &WebhookHandler{webhooks: webhooks}
}

// RegisterEndpoint godoc
// @Summary      Register webhook endpoint
// @Description  Registers a merchant webhook URL and returns its generated HMAC signing secret once (Admin only)
// @Tags         Webhooks
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request  body      domain.CreateWebhookInput  true  "Webhook endpoint payload"
// @Success      201      {object}  response.Envelope{data=domain.WebhookEndpoint}
// @Failure      400      {object}  response.Envelope
// @Failure      401      {object}  response.Envelope
// @Failure      403      {object}  response.Envelope
// @Router       /api/v1/webhooks [post]
func (h *WebhookHandler) RegisterEndpoint(c *gin.Context) {
	var input domain.CreateWebhookInput
	if err := c.ShouldBindJSON(&input); err != nil {
		response.ErrorWithCode(c, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}

	ownerID := c.GetString(middleware.ContextUserIDKey)
	ep, err := h.webhooks.RegisterEndpoint(c.Request.Context(), ownerID, input)
	if err != nil {
		response.DomainError(c, err)
		return
	}

	response.Created(c, ep)
}

// ListEndpoints godoc
// @Summary      List registered webhook endpoints
// @Description  Returns registered webhook endpoints with masked signing secrets (Admin only)
// @Tags         Webhooks
// @Produce      json
// @Security     BearerAuth
// @Param        limit   query     int  false  "Page size (default 20, max 100)"
// @Param        offset  query     int  false  "Offset (default 0)"
// @Success      200     {object}  response.Envelope{data=[]domain.WebhookEndpoint}
// @Failure      401     {object}  response.Envelope
// @Failure      403     {object}  response.Envelope
// @Router       /api/v1/webhooks [get]
func (h *WebhookHandler) ListEndpoints(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))

	endpoints, err := h.webhooks.ListEndpoints(c.Request.Context(), limit, offset)
	if err != nil {
		response.DomainError(c, err)
		return
	}

	response.OK(c, endpoints)
}

// ListDeliveries godoc
// @Summary      List webhook delivery audit logs
// @Description  Inspect webhook delivery history and Dead Letter Queue items (Admin only)
// @Tags         Webhooks
// @Produce      json
// @Security     BearerAuth
// @Param        status  query     string  false  "Filter by status (PENDING, SUCCESS, RETRYING, DEAD_LETTER)"
// @Param        limit   query     int     false  "Page size (default 20, max 100)"
// @Param        offset  query     int     false  "Offset (default 0)"
// @Success      200     {object}  response.Envelope{data=[]domain.WebhookDelivery}
// @Failure      400     {object}  response.Envelope
// @Failure      401     {object}  response.Envelope
// @Failure      403     {object}  response.Envelope
// @Router       /api/v1/webhooks/deliveries [get]
func (h *WebhookHandler) ListDeliveries(c *gin.Context) {
	status := c.Query("status")
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))

	deliveries, err := h.webhooks.ListDeliveries(c.Request.Context(), status, limit, offset)
	if err != nil {
		response.DomainError(c, err)
		return
	}

	response.OK(c, deliveries)
}

// ReplayDelivery godoc
// @Summary      Replay a Dead Letter Queue webhook delivery
// @Description  Resets a DEAD_LETTER delivery back to PENDING and re-enqueues it to the async worker (Admin only)
// @Tags         Webhooks
// @Produce      json
// @Security     BearerAuth
// @Param        id   path      string  true  "Webhook Delivery UUID"
// @Success      200  {object}  response.Envelope{data=domain.WebhookDelivery}
// @Failure      400  {object}  response.Envelope
// @Failure      401  {object}  response.Envelope
// @Failure      403  {object}  response.Envelope
// @Failure      404  {object}  response.Envelope
// @Failure      409  {object}  response.Envelope
// @Router       /api/v1/webhooks/deliveries/{id}/replay [post]
func (h *WebhookHandler) ReplayDelivery(c *gin.Context) {
	delivery, err := h.webhooks.ReplayDelivery(c.Request.Context(), c.Param("id"))
	if err != nil {
		response.DomainError(c, err)
		return
	}

	response.OK(c, delivery)
}
