package domain

import "errors"

var (
	ErrNotFound              = errors.New("resource not found")
	ErrEmailAlreadyExists    = errors.New("email already registered")
	ErrInvalidCredentials    = errors.New("invalid email or password")
	ErrUnauthorized          = errors.New("unauthorized")
	ErrForbidden             = errors.New("forbidden")
	ErrOutOfStock            = errors.New("requested ticket quantity is no longer available")
	ErrSaleNotActive         = errors.New("event ticket sale is not currently active")
	ErrOrderAlreadyPaid      = errors.New("order has already been paid")
	ErrOrderNotPayable       = errors.New("order is not in a payable state")
	ErrInvalidInput          = errors.New("invalid input")
	ErrMissingIdempotencyKey = errors.New("Idempotency-Key header is required")
	ErrDeliveryNotReplayable = errors.New("only DEAD_LETTER webhook deliveries can be replayed")
)
