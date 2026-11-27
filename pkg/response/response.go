package response

import (
	"errors"
	"net/http"

	"github.com/Inf-R/blitzgate/internal/domain"
	"github.com/gin-gonic/gin"
)

const RequestIDKey = "request_id"

type Envelope struct {
	Success bool       `json:"success"`
	Data    any        `json:"data,omitempty"`
	Error   *ErrorBody `json:"error,omitempty"`
	Meta    *Meta      `json:"meta,omitempty"`
}

type ErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Meta struct {
	RequestID string `json:"request_id,omitempty"`
}

func requestMeta(c *gin.Context) *Meta {
	if rid, exists := c.Get(RequestIDKey); exists {
		if s, ok := rid.(string); ok && s != "" {
			return &Meta{RequestID: s}
		}
	}
	return nil
}

func OK(c *gin.Context, data any) {
	c.JSON(http.StatusOK, Envelope{
		Success: true,
		Data:    data,
		Meta:    requestMeta(c),
	})
}

func Created(c *gin.Context, data any) {
	c.JSON(http.StatusCreated, Envelope{
		Success: true,
		Data:    data,
		Meta:    requestMeta(c),
	})
}

func ErrorWithCode(c *gin.Context, status int, code, message string) {
	c.JSON(status, Envelope{
		Success: false,
		Error: &ErrorBody{
			Code:    code,
			Message: message,
		},
		Meta: requestMeta(c),
	})
}

func DomainError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		ErrorWithCode(c, http.StatusNotFound, "NOT_FOUND", err.Error())
	case errors.Is(err, domain.ErrEmailAlreadyExists):
		ErrorWithCode(c, http.StatusConflict, "EMAIL_ALREADY_EXISTS", err.Error())
	case errors.Is(err, domain.ErrInvalidCredentials):
		ErrorWithCode(c, http.StatusUnauthorized, "INVALID_CREDENTIALS", err.Error())
	case errors.Is(err, domain.ErrUnauthorized):
		ErrorWithCode(c, http.StatusUnauthorized, "UNAUTHORIZED", err.Error())
	case errors.Is(err, domain.ErrForbidden):
		ErrorWithCode(c, http.StatusForbidden, "FORBIDDEN", err.Error())
	case errors.Is(err, domain.ErrOutOfStock):
		ErrorWithCode(c, http.StatusConflict, "OUT_OF_STOCK", err.Error())
	case errors.Is(err, domain.ErrSaleNotActive):
		ErrorWithCode(c, http.StatusConflict, "SALE_NOT_ACTIVE", err.Error())
	case errors.Is(err, domain.ErrOrderAlreadyPaid):
		ErrorWithCode(c, http.StatusConflict, "ORDER_ALREADY_PAID", err.Error())
	case errors.Is(err, domain.ErrOrderNotPayable):
		ErrorWithCode(c, http.StatusConflict, "ORDER_NOT_PAYABLE", err.Error())
	case errors.Is(err, domain.ErrDeliveryNotReplayable):
		ErrorWithCode(c, http.StatusConflict, "DELIVERY_NOT_REPLAYABLE", err.Error())
	case errors.Is(err, domain.ErrMissingIdempotencyKey):
		ErrorWithCode(c, http.StatusBadRequest, "MISSING_IDEMPOTENCY_KEY", err.Error())
	case errors.Is(err, domain.ErrInvalidInput):
		ErrorWithCode(c, http.StatusBadRequest, "INVALID_INPUT", err.Error())
	default:
		ErrorWithCode(c, http.StatusInternalServerError, "INTERNAL_SERVER_ERROR", "an unexpected error occurred")
	}
}
