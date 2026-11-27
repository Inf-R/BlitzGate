package domain

import (
	"context"
	"time"
)

type HealthChecker interface {
	Ping(ctx context.Context) error
}

type RateLimitResult struct {
	Allowed    bool
	Remaining  int
	RetryAfter time.Duration
}

type RateLimiter interface {
	Allow(ctx context.Context, key string, limit int, window time.Duration) (RateLimitResult, error)
}

type EventCache interface {
	GetEvent(ctx context.Context, id string) (*Event, bool, error)
	SetEvent(ctx context.Context, event *Event) error
	GetEventList(ctx context.Context, limit, offset int) ([]Event, bool, error)
	SetEventList(ctx context.Context, limit, offset int, events []Event) error
	InvalidateEvent(ctx context.Context, eventID string) error
	InvalidateAllLists(ctx context.Context) error
}

type TaskEnqueuer interface {
	EnqueueWebhookDelivery(ctx context.Context, deliveryID string, maxAttempts int) error
}

type UserRepository interface {
	Create(ctx context.Context, user *User) error
	FindByEmail(ctx context.Context, email string) (*User, error)
	FindByID(ctx context.Context, id string) (*User, error)
}

type EventRepository interface {
	CreateWithTiers(ctx context.Context, event *Event, tiers []TicketTier) (*Event, error)
	ListPublished(ctx context.Context, limit, offset int) ([]Event, error)
	FindByIDWithTiers(ctx context.Context, id string) (*Event, error)
	FindEventIDByTierID(ctx context.Context, tierID string) (string, error)
}

type OrderRepository interface {
	// CreateAtomic deducts stock atomically and creates an order inside a single transaction.
	// If an order already exists for (userID, idempotencyKey), it returns the existing order and created=false.
	CreateAtomic(ctx context.Context, userID, ticketTierID string, quantity int, idempotencyKey string) (order *Order, created bool, err error)
	FindByID(ctx context.Context, id string) (*Order, error)
	ListByUserID(ctx context.Context, userID string, limit, offset int) ([]Order, error)
	MarkPaid(ctx context.Context, orderID, userID string) (*Order, error)
}

type WebhookRepository interface {
	CreateEndpoint(ctx context.Context, endpoint *WebhookEndpoint) error
	ListEndpoints(ctx context.Context, limit, offset int) ([]WebhookEndpoint, error)
	FindActiveEndpointsByEvent(ctx context.Context, eventType string) ([]WebhookEndpoint, error)

	CreateDelivery(ctx context.Context, delivery *WebhookDelivery) error
	FindDeliveryWithEndpoint(ctx context.Context, deliveryID string) (*WebhookDelivery, error)
	ListDeliveries(ctx context.Context, status string, limit, offset int) ([]WebhookDelivery, error)

	MarkDeliverySuccess(ctx context.Context, deliveryID string, attemptCount int, httpStatus int) error
	MarkDeliveryRetrying(ctx context.Context, deliveryID string, attemptCount int, httpStatus *int, errMsg string, nextRetryAt time.Time) error
	MarkDeliveryDeadLetter(ctx context.Context, deliveryID string, attemptCount int, httpStatus *int, errMsg string) error
	ResetDeliveryForReplay(ctx context.Context, deliveryID string, maxAttempts int) (*WebhookDelivery, error)
}
