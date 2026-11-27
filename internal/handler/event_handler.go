package handler

import (
	"net/http"
	"strconv"

	"github.com/Inf-R/blitzgate/internal/domain"
	"github.com/Inf-R/blitzgate/internal/middleware"
	"github.com/Inf-R/blitzgate/pkg/response"
	"github.com/gin-gonic/gin"
)

type EventHandler struct {
	events domain.EventService
}

func NewEventHandler(events domain.EventService) *EventHandler {
	return &EventHandler{events: events}
}

// Create godoc
// @Summary      Create flash-sale event
// @Description  Creates a published event along with its ticket tiers (Admin only)
// @Tags         Events
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request  body      domain.CreateEventInput  true  "Event payload"
// @Success      201      {object}  response.Envelope{data=domain.Event}
// @Failure      400      {object}  response.Envelope
// @Failure      401      {object}  response.Envelope
// @Failure      403      {object}  response.Envelope
// @Router       /api/v1/events [post]
func (h *EventHandler) Create(c *gin.Context) {
	var input domain.CreateEventInput
	if err := c.ShouldBindJSON(&input); err != nil {
		response.ErrorWithCode(c, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}

	adminID := c.GetString(middleware.ContextUserIDKey)
	event, err := h.events.CreateEvent(c.Request.Context(), adminID, input)
	if err != nil {
		response.DomainError(c, err)
		return
	}

	response.Created(c, event)
}

// List godoc
// @Summary      List published events
// @Description  Returns published flash-sale events with ticket tiers and available stock
// @Tags         Events
// @Produce      json
// @Param        limit   query     int  false  "Page size (default 20, max 100)"
// @Param        offset  query     int  false  "Offset (default 0)"
// @Success      200     {object}  response.Envelope{data=[]domain.Event}
// @Router       /api/v1/events [get]
func (h *EventHandler) List(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))

	events, err := h.events.ListEvents(c.Request.Context(), limit, offset)
	if err != nil {
		response.DomainError(c, err)
		return
	}

	response.OK(c, events)
}

// GetByID godoc
// @Summary      Get event details
// @Description  Returns a single event and all its ticket tiers
// @Tags         Events
// @Produce      json
// @Param        id   path      string  true  "Event UUID"
// @Success      200  {object}  response.Envelope{data=domain.Event}
// @Failure      400  {object}  response.Envelope
// @Failure      404  {object}  response.Envelope
// @Router       /api/v1/events/{id} [get]
func (h *EventHandler) GetByID(c *gin.Context) {
	event, err := h.events.GetEvent(c.Request.Context(), c.Param("id"))
	if err != nil {
		response.DomainError(c, err)
		return
	}

	response.OK(c, event)
}
