package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/Inf-R/blitzgate/internal/domain"
	"github.com/google/uuid"
)

type OrderService struct {
	orders domain.OrderRepository
}

func NewOrderService(orders domain.OrderRepository) *OrderService {
	return &OrderService{orders: orders}
}

func (s *OrderService) CreateOrder(
	ctx context.Context,
	userID, idempotencyKey string,
	input domain.CreateOrderInput,
) (*domain.Order, bool, error) {
	key := strings.TrimSpace(idempotencyKey)
	if key == "" {
		return nil, false, domain.ErrMissingIdempotencyKey
	}
	if len(key) > 128 {
		return nil, false, fmt.Errorf("%w: Idempotency-Key must be at most 128 characters", domain.ErrInvalidInput)
	}
	if _, err := uuid.Parse(input.TicketTierID); err != nil {
		return nil, false, fmt.Errorf("%w: invalid ticket_tier_id", domain.ErrInvalidInput)
	}
	if input.Quantity <= 0 || input.Quantity > 10 {
		return nil, false, fmt.Errorf("%w: quantity must be between 1 and 10", domain.ErrInvalidInput)
	}

	return s.orders.CreateAtomic(ctx, userID, input.TicketTierID, input.Quantity, key)
}

func (s *OrderService) GetOrder(ctx context.Context, userID, role, orderID string) (*domain.Order, error) {
	if _, err := uuid.Parse(orderID); err != nil {
		return nil, fmt.Errorf("%w: invalid order id", domain.ErrInvalidInput)
	}

	order, err := s.orders.FindByID(ctx, orderID)
	if err != nil {
		return nil, err
	}

	// Enforce ownership unless caller is ADMIN (prevents IDOR)
	if order.UserID != userID && role != domain.RoleAdmin {
		return nil, domain.ErrForbidden
	}

	return order, nil
}

func (s *OrderService) ListMyOrders(ctx context.Context, userID string, limit, offset int) ([]domain.Order, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	return s.orders.ListByUserID(ctx, userID, limit, offset)
}

func (s *OrderService) PayOrder(ctx context.Context, userID, orderID string) (*domain.Order, error) {
	if _, err := uuid.Parse(orderID); err != nil {
		return nil, fmt.Errorf("%w: invalid order id", domain.ErrInvalidInput)
	}

	// Outbound webhook dispatch for "order.paid" events hooks in after payment confirmation.
	return s.orders.MarkPaid(ctx, orderID, userID)
}
