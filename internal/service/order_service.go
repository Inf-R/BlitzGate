package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/Inf-R/blitzgate/internal/domain"
	"github.com/google/uuid"
)

type OrderService struct {
	orders     domain.OrderRepository
	events     domain.EventRepository
	eventCache domain.EventCache
	webhooks   domain.WebhookService
	logger     *slog.Logger
}

func NewOrderService(
	orders domain.OrderRepository,
	events domain.EventRepository,
	eventCache domain.EventCache,
	webhooks domain.WebhookService,
	logger *slog.Logger,
) *OrderService {
	return &OrderService{
		orders:     orders,
		events:     events,
		eventCache: eventCache,
		webhooks:   webhooks,
		logger:     logger,
	}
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

	order, created, err := s.orders.CreateAtomic(ctx, userID, input.TicketTierID, input.Quantity, key)
	if err != nil {
		return nil, false, err
	}

	// Invalidate cached event stock after a new atomic deduction
	if created && s.eventCache != nil {
		var eventID string
		if s.events != nil {
			if id, findErr := s.events.FindEventIDByTierID(ctx, input.TicketTierID); findErr == nil {
				eventID = id
			}
		}
		if cacheErr := s.eventCache.InvalidateEvent(ctx, eventID); cacheErr != nil && s.logger != nil {
			s.logger.Warn("failed to invalidate event cache after order",
				slog.String("order_id", order.ID),
				slog.Any("error", cacheErr),
			)
		}
	}

	return order, created, nil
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

	order, err := s.orders.MarkPaid(ctx, orderID, userID)
	if err != nil {
		return nil, err
	}

	// Dispatch asynchronous outbound webhook jobs without blocking payment confirmation
	if s.webhooks != nil {
		if dispatchErr := s.webhooks.DispatchOrderPaid(ctx, order); dispatchErr != nil && s.logger != nil {
			s.logger.Error("failed to dispatch order.paid webhooks",
				slog.String("order_id", order.ID),
				slog.Any("error", dispatchErr),
			)
		}
	}

	return order, nil
}
