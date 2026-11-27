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

func (s *stubOrderRepo) MarkPaid(_ context.Context, _, _ string) (*domain.Order, error) {
	return s.order, s.err
}

func TestOrderService_CreateOrderValidation(t *testing.T) {
	svc := service.NewOrderService(&stubOrderRepo{created: true})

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
}

func TestOrderService_GetOrderOwnership(t *testing.T) {
	ownerID := uuid.NewString()
	otherUserID := uuid.NewString()
	orderID := uuid.NewString()

	svc := service.NewOrderService(&stubOrderRepo{
		order: &domain.Order{ID: orderID, UserID: ownerID, Status: domain.OrderStatusPending},
	})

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
