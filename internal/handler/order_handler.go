package handler

import (
	"net/http"
	"strconv"

	"github.com/Inf-R/blitzgate/internal/domain"
	"github.com/Inf-R/blitzgate/internal/middleware"
	"github.com/Inf-R/blitzgate/pkg/response"
	"github.com/gin-gonic/gin"
)

type OrderHandler struct {
	orders domain.OrderService
}

func NewOrderHandler(orders domain.OrderService) *OrderHandler {
	return &OrderHandler{orders: orders}
}

// Create godoc
// @Summary      Checkout flash-sale tickets
// @Description  Atomically deducts ticket stock and creates an order. Requires an Idempotency-Key header to prevent duplicate orders.
// @Tags         Orders
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        Idempotency-Key  header    string                   true  "Unique per-request idempotency key (e.g. UUID)"
// @Param        request          body      domain.CreateOrderInput  true  "Order payload"
// @Success      201              {object}  response.Envelope{data=domain.Order}
// @Success      200              {object}  response.Envelope{data=domain.Order}
// @Failure      400              {object}  response.Envelope
// @Failure      401              {object}  response.Envelope
// @Failure      404              {object}  response.Envelope
// @Failure      409              {object}  response.Envelope
// @Router       /api/v1/orders [post]
func (h *OrderHandler) Create(c *gin.Context) {
	var input domain.CreateOrderInput
	if err := c.ShouldBindJSON(&input); err != nil {
		response.ErrorWithCode(c, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}

	userID := c.GetString(middleware.ContextUserIDKey)
	idempotencyKey := c.GetHeader("Idempotency-Key")

	order, created, err := h.orders.CreateOrder(c.Request.Context(), userID, idempotencyKey, input)
	if err != nil {
		response.DomainError(c, err)
		return
	}

	if !created {
		c.Header("X-Idempotency-Replayed", "true")
		response.OK(c, order)
		return
	}

	response.Created(c, order)
}

// ListMine godoc
// @Summary      List caller's orders
// @Description  Returns orders belonging to the authenticated user
// @Tags         Orders
// @Produce      json
// @Security     BearerAuth
// @Param        limit   query     int  false  "Page size (default 20, max 100)"
// @Param        offset  query     int  false  "Offset (default 0)"
// @Success      200     {object}  response.Envelope{data=[]domain.Order}
// @Failure      401     {object}  response.Envelope
// @Router       /api/v1/orders [get]
func (h *OrderHandler) ListMine(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	userID := c.GetString(middleware.ContextUserIDKey)

	orders, err := h.orders.ListMyOrders(c.Request.Context(), userID, limit, offset)
	if err != nil {
		response.DomainError(c, err)
		return
	}

	response.OK(c, orders)
}

// GetByID godoc
// @Summary      Get order details
// @Description  Returns an order owned by the caller (or any order for Admin)
// @Tags         Orders
// @Produce      json
// @Security     BearerAuth
// @Param        id   path      string  true  "Order UUID"
// @Success      200  {object}  response.Envelope{data=domain.Order}
// @Failure      400  {object}  response.Envelope
// @Failure      401  {object}  response.Envelope
// @Failure      403  {object}  response.Envelope
// @Failure      404  {object}  response.Envelope
// @Router       /api/v1/orders/{id} [get]
func (h *OrderHandler) GetByID(c *gin.Context) {
	userID := c.GetString(middleware.ContextUserIDKey)
	role := c.GetString(middleware.ContextUserRoleKey)

	order, err := h.orders.GetOrder(c.Request.Context(), userID, role, c.Param("id"))
	if err != nil {
		response.DomainError(c, err)
		return
	}

	response.OK(c, order)
}

// Pay godoc
// @Summary      Confirm order payment
// @Description  Simulates payment confirmation, transitioning order status from PENDING to PAID
// @Tags         Orders
// @Produce      json
// @Security     BearerAuth
// @Param        id   path      string  true  "Order UUID"
// @Success      200  {object}  response.Envelope{data=domain.Order}
// @Failure      400  {object}  response.Envelope
// @Failure      401  {object}  response.Envelope
// @Failure      403  {object}  response.Envelope
// @Failure      404  {object}  response.Envelope
// @Failure      409  {object}  response.Envelope
// @Router       /api/v1/orders/{id}/pay [post]
func (h *OrderHandler) Pay(c *gin.Context) {
	userID := c.GetString(middleware.ContextUserIDKey)

	order, err := h.orders.PayOrder(c.Request.Context(), userID, c.Param("id"))
	if err != nil {
		response.DomainError(c, err)
		return
	}

	response.OK(c, order)
}
