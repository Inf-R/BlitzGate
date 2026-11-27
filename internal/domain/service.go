package domain

import (
	"context"
	"time"
)

type RegisterInput struct {
	Email    string `json:"email" binding:"required,email"`
	FullName string `json:"full_name" binding:"required,min=2,max=100"`
	Password string `json:"password" binding:"required,min=8,max=72"`
}

type LoginInput struct {
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required"`
}

type AuthResponse struct {
	AccessToken string    `json:"access_token"`
	TokenType   string    `json:"token_type"`
	ExpiresAt   time.Time `json:"expires_at"`
	User        User      `json:"user"`
}

type CreateTicketTierInput struct {
	Name       string `json:"name" binding:"required,min=2,max=80"`
	PriceIDR   int64  `json:"price_idr" binding:"gte=0"`
	TotalStock int    `json:"total_stock" binding:"required,gt=0"`
}

type CreateEventInput struct {
	Title        string                  `json:"title" binding:"required,min=3,max=150"`
	Description  string                  `json:"description" binding:"max=2000"`
	SaleStartsAt time.Time               `json:"sale_starts_at" binding:"required"`
	SaleEndsAt   time.Time               `json:"sale_ends_at" binding:"required,gtfield=SaleStartsAt"`
	Tiers        []CreateTicketTierInput `json:"ticket_tiers" binding:"required,min=1,dive"`
}

type CreateOrderInput struct {
	TicketTierID string `json:"ticket_tier_id" binding:"required,uuid"`
	Quantity     int    `json:"quantity" binding:"required,min=1,max=10"`
}

type CreateWebhookInput struct {
	TargetURL  string   `json:"target_url" binding:"required,url"`
	EventTypes []string `json:"event_types"`
}

type AuthService interface {
	Register(ctx context.Context, input RegisterInput) (*AuthResponse, error)
	Login(ctx context.Context, input LoginInput) (*AuthResponse, error)
	EnsureSeedAdmin(ctx context.Context, email, password string) error
}

type EventService interface {
	CreateEvent(ctx context.Context, adminID string, input CreateEventInput) (*Event, error)
	ListEvents(ctx context.Context, limit, offset int) ([]Event, error)
	GetEvent(ctx context.Context, id string) (*Event, error)
}

type OrderService interface {
	CreateOrder(ctx context.Context, userID, idempotencyKey string, input CreateOrderInput) (*Order, bool, error)
	GetOrder(ctx context.Context, userID, role, orderID string) (*Order, error)
	ListMyOrders(ctx context.Context, userID string, limit, offset int) ([]Order, error)
	PayOrder(ctx context.Context, userID, orderID string) (*Order, error)
}

type WebhookService interface {
	RegisterEndpoint(ctx context.Context, ownerID string, input CreateWebhookInput) (*WebhookEndpoint, error)
	ListEndpoints(ctx context.Context, limit, offset int) ([]WebhookEndpoint, error)
	ListDeliveries(ctx context.Context, status string, limit, offset int) ([]WebhookDelivery, error)
	DispatchOrderPaid(ctx context.Context, order *Order) error
	ReplayDelivery(ctx context.Context, deliveryID string) (*WebhookDelivery, error)
}
