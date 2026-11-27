package domain

import "context"

type HealthChecker interface {
	Ping(ctx context.Context) error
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
}

type OrderRepository interface {
	// CreateAtomic deducts stock atomically and creates an order inside a single transaction.
	// If an order already exists for (userID, idempotencyKey), it returns the existing order and created=false.
	CreateAtomic(ctx context.Context, userID, ticketTierID string, quantity int, idempotencyKey string) (order *Order, created bool, err error)
	FindByID(ctx context.Context, id string) (*Order, error)
	ListByUserID(ctx context.Context, userID string, limit, offset int) ([]Order, error)
	MarkPaid(ctx context.Context, orderID, userID string) (*Order, error)
}
