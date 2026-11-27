package domain

import (
	"encoding/json"
	"time"
)

const (
	RoleUser  = "USER"
	RoleAdmin = "ADMIN"

	EventStatusDraft     = "DRAFT"
	EventStatusPublished = "PUBLISHED"
	EventStatusEnded     = "ENDED"

	OrderStatusPending   = "PENDING"
	OrderStatusPaid      = "PAID"
	OrderStatusCancelled = "CANCELLED"
	OrderStatusExpired   = "EXPIRED"

	WebhookEventOrderPaid = "order.paid"

	WebhookStatusPending    = "PENDING"
	WebhookStatusSuccess    = "SUCCESS"
	WebhookStatusRetrying   = "RETRYING"
	WebhookStatusDeadLetter = "DEAD_LETTER"
)

type User struct {
	ID           string    `json:"id"`
	Email        string    `json:"email"`
	FullName     string    `json:"full_name"`
	PasswordHash string    `json:"-"`
	Role         string    `json:"role"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type Event struct {
	ID           string       `json:"id"`
	Title        string       `json:"title"`
	Description  string       `json:"description"`
	SaleStartsAt time.Time    `json:"sale_starts_at"`
	SaleEndsAt   time.Time    `json:"sale_ends_at"`
	Status       string       `json:"status"`
	CreatedBy    string       `json:"created_by"`
	Tiers        []TicketTier `json:"ticket_tiers,omitempty"`
	CreatedAt    time.Time    `json:"created_at"`
	UpdatedAt    time.Time    `json:"updated_at"`
}

type TicketTier struct {
	ID             string    `json:"id"`
	EventID        string    `json:"event_id"`
	Name           string    `json:"name"`
	PriceIDR       int64     `json:"price_idr"`
	TotalStock     int       `json:"total_stock"`
	AvailableStock int       `json:"available_stock"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type Order struct {
	ID             string     `json:"id"`
	UserID         string     `json:"user_id"`
	TicketTierID   string     `json:"ticket_tier_id"`
	Quantity       int        `json:"quantity"`
	TotalPriceIDR  int64      `json:"total_price_idr"`
	Status         string     `json:"status"`
	IdempotencyKey string     `json:"idempotency_key"`
	PaidAt         *time.Time `json:"paid_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type WebhookEndpoint struct {
	ID         string    `json:"id"`
	OwnerID    string    `json:"owner_id"`
	TargetURL  string    `json:"target_url"`
	SecretKey  string    `json:"secret_key,omitempty"`
	EventTypes []string  `json:"event_types"`
	IsActive   bool      `json:"is_active"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type WebhookDelivery struct {
	ID             string          `json:"id"`
	EndpointID     string          `json:"endpoint_id"`
	TargetURL      string          `json:"target_url,omitempty"`
	SecretKey      string          `json:"-"`
	OrderID        string          `json:"order_id"`
	EventType      string          `json:"event_type"`
	Payload        json.RawMessage `json:"payload" swaggertype:"object"`
	Status         string          `json:"status"`
	AttemptCount   int             `json:"attempt_count"`
	MaxAttempts    int             `json:"max_attempts"`
	LastHTTPStatus *int            `json:"last_http_status,omitempty"`
	LastError      *string         `json:"last_error,omitempty"`
	NextRetryAt    *time.Time      `json:"next_retry_at,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}
