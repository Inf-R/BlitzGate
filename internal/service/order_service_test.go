package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Inf-R/blitzgate/internal/domain"
	"github.com/Inf-R/blitzgate/internal/service"
	"github.com/google/uuid"
)

type stubOrderRepo struct {
	order   *domain.Order
	created bool
	err     error
}

func (s *stubOrderRepo) CreateAtomic(_ context.Context, userID, ticketTierID string, quantity int, idempotencyKey string) (*domain.Order, bool, error) {
	if s.err != nil {
		return nil, false, s.err
	}
	return &domain.Order{
		ID:             uuid.NewString(),
		UserID:         userID,
		TicketTierID:   ticketTierID,
		Quantity:       quantity,
		Status:         domain.OrderStatusPending,
		IdempotencyKey: idempotencyKey,
	}, s.created, nil
}

func (s *stubOrderRepo) FindByID(_ context.Context, _ string) (*domain.Order, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.order, nil
}

func (s *stubOrderRepo) ListByUserID(_ context.Context, _ string, _, _ int) ([]domain.Order, error) {
	return nil, s.err
}

func (s *stubOrderRepo) MarkPaid(_ context.Context, orderID, userID string) (*domain.Order, error) {
	if s.err != nil {
		return nil, s.err
	}
	return &domain.Order{
		ID:     orderID,
		UserID: userID,
		Status: domain.OrderStatusPaid,
	}, nil
}

type stubEventLookupRepo struct{ eventID string }

func (stubEventLookupRepo) CreateWithTiers(_ context.Context, e *domain.Event, _ []domain.TicketTier) (*domain.Event, error) {
	return e, nil
}
func (stubEventLookupRepo) ListPublished(_ context.Context, _, _ int) ([]domain.Event, error) {
	return nil, nil
}
func (stubEventLookupRepo) FindByIDWithTiers(_ context.Context, _ string) (*domain.Event, error) {
	return nil, nil
}
func (s stubEventLookupRepo) FindEventIDByTierID(_ context.Context, _ string) (string, error) {
	return s.eventID, nil
}

type spyEventCache struct {
	invalidatedEventID string
	invalidatedCount   int
}

func (s *spyEventCache) GetEvent(_ context.Context, _ string) (*domain.Event, bool, error) {
	return nil, false, nil
}
func (s *spyEventCache) SetEvent(_ context.Context, _ *domain.Event) error { return nil }
func (s *spyEventCache) GetEventList(_ context.Context, _, _ int) ([]domain.Event, bool, error) {
	return nil, false, nil
}
func (s *spyEventCache) SetEventList(_ context.Context, _, _ int, _ []domain.Event) error { return nil }
func (s *spyEventCache) InvalidateEvent(_ context.Context, eventID string) error {
	s.invalidatedEventID = eventID
	s.invalidatedCount++
	return nil
}
func (s *spyEventCache) InvalidateAllLists(_ context.Context) error { return nil }

type spyWebhookSvc struct {
	dispatchedOrderID string
}

func (s *spyWebhookSvc) RegisterEndpoint(_ context.Context, _ string, _ domain.CreateWebhookInput) (*domain.WebhookEndpoint, error) {
	return nil, nil
}
func (s *spyWebhookSvc) ListEndpoints(_ context.Context, _, _ int) ([]domain.WebhookEndpoint, error) {
	return nil, nil
}
func (s *spyWebhookSvc) ListDeliveries(_ context.Context, _ string, _, _ int) ([]domain.WebhookDelivery, error) {
	return nil, nil
}
func (s *spyWebhookSvc) DispatchOrderPaid(_ context.Context, order *domain.Order) error {
	s.dispatchedOrderID = order.ID
	return nil
}
func (s *spyWebhookSvc) ReplayDelivery(_ context.Context, _ string) (*domain.WebhookDelivery, error) {
	return nil, nil
}

func TestOrderService_CreateOrderValidationAndCacheInvalidation(t *testing.T) {
	cacheSpy := &spyEventCache{}
	eventID := uuid.NewString()
	svc := service.NewOrderService(
		&stubOrderRepo{created: true},
		stubEventLookupRepo{eventID: eventID},
		cacheSpy,
		nil,
		nil,
	)

	_, _, err := svc.CreateOrder(context.Background(), uuid.NewString(), "   ", domain.CreateOrderInput{
		TicketTierID: uuid.NewString(),
		Quantity:     1,
	})
	if !errors.Is(err, domain.ErrMissingIdempotencyKey) {
		t.Fatalf("expected ErrMissingIdempotencyKey, got %v", err)
	}

	_, _, err = svc.CreateOrder(context.Background(), uuid.NewString(), "idem-1", domain.CreateOrderInput{
		TicketTierID: "not-a-uuid",
		Quantity:     1,
	})
	if !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for bad UUID, got %v", err)
	}

	_, created, err := svc.CreateOrder(context.Background(), uuid.NewString(), "idem-2", domain.CreateOrderInput{
		TicketTierID: uuid.NewString(),
		Quantity:     2,
	})
	if err != nil || !created {
		t.Fatalf("expected successful order creation, got created=%v err=%v", created, err)
	}
	if cacheSpy.invalidatedCount != 1 || cacheSpy.invalidatedEventID != eventID {
		t.Fatalf("expected cache invalidation for event %s, got count=%d id=%s", eventID, cacheSpy.invalidatedCount, cacheSpy.invalidatedEventID)
	}
}

func TestOrderService_GetOrderOwnership(t *testing.T) {
	ownerID := uuid.NewString()
	otherUserID := uuid.NewString()
	orderID := uuid.NewString()

	svc := service.NewOrderService(
		&stubOrderRepo{
			order: &domain.Order{ID: orderID, UserID: ownerID, Status: domain.OrderStatusPending},
		},
		nil, nil, nil, nil,
	)

	// Owner can access
	if _, err := svc.GetOrder(context.Background(), ownerID, domain.RoleUser, orderID); err != nil {
		t.Fatalf("expected owner to access order, got %v", err)
	}

	// Another USER is forbidden (anti-IDOR)
	if _, err := svc.GetOrder(context.Background(), otherUserID, domain.RoleUser, orderID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for non-owner, got %v", err)
	}

	// ADMIN can access any order
	if _, err := svc.GetOrder(context.Background(), otherUserID, domain.RoleAdmin, orderID); err != nil {
		t.Fatalf("expected admin to access order, got %v", err)
	}
}

func TestOrderService_PayOrderDispatchesWebhook(t *testing.T) {
	webhookSpy := &spyWebhookSvc{}
	orderID := uuid.NewString()
	userID := uuid.NewString()

	svc := service.NewOrderService(&stubOrderRepo{}, nil, nil, webhookSpy, nil)
	order, err := svc.PayOrder(context.Background(), userID, orderID)
	if err != nil {
		t.Fatalf("PayOrder returned error: %v", err)
	}
	if order.Status != domain.OrderStatusPaid {
		t.Fatalf("expected PAID status, got %s", order.Status)
	}
	if webhookSpy.dispatchedOrderID != orderID {
		t.Fatalf("expected DispatchOrderPaid for %s, got %q", orderID, webhookSpy.dispatchedOrderID)
	}
}
