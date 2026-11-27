package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Inf-R/blitzgate/internal/domain"
	"github.com/Inf-R/blitzgate/internal/service"
	"github.com/google/uuid"
)

type stubWebhookRepo struct {
	endpoints       []domain.WebhookEndpoint
	createdDelivery *domain.WebhookDelivery
	replayDelivery  *domain.WebhookDelivery
	replayErr       error
}

func (s *stubWebhookRepo) CreateEndpoint(_ context.Context, ep *domain.WebhookEndpoint) error {
	ep.ID = uuid.NewString()
	s.endpoints = append(s.endpoints, *ep)
	return nil
}
func (s *stubWebhookRepo) ListEndpoints(_ context.Context, _, _ int) ([]domain.WebhookEndpoint, error) {
	out := make([]domain.WebhookEndpoint, len(s.endpoints))
	copy(out, s.endpoints)
	return out, nil
}
func (s *stubWebhookRepo) FindActiveEndpointsByEvent(_ context.Context, _ string) ([]domain.WebhookEndpoint, error) {
	return s.endpoints, nil
}
func (s *stubWebhookRepo) CreateDelivery(_ context.Context, d *domain.WebhookDelivery) error {
	d.ID = uuid.NewString()
	s.createdDelivery = d
	return nil
}
func (s *stubWebhookRepo) FindDeliveryWithEndpoint(_ context.Context, _ string) (*domain.WebhookDelivery, error) {
	return nil, domain.ErrNotFound
}
func (s *stubWebhookRepo) ListDeliveries(_ context.Context, _ string, _, _ int) ([]domain.WebhookDelivery, error) {
	return nil, nil
}
func (s *stubWebhookRepo) MarkDeliverySuccess(_ context.Context, _ string, _ int, _ int) error {
	return nil
}
func (s *stubWebhookRepo) MarkDeliveryRetrying(_ context.Context, _ string, _ int, _ *int, _ string, _ time.Time) error {
	return nil
}
func (s *stubWebhookRepo) MarkDeliveryDeadLetter(_ context.Context, _ string, _ int, _ *int, _ string) error {
	return nil
}
func (s *stubWebhookRepo) ResetDeliveryForReplay(_ context.Context, id string, maxAttempts int) (*domain.WebhookDelivery, error) {
	if s.replayErr != nil {
		return nil, s.replayErr
	}
	if s.replayDelivery != nil {
		return s.replayDelivery, nil
	}
	return &domain.WebhookDelivery{ID: id, Status: domain.WebhookStatusPending, MaxAttempts: maxAttempts}, nil
}

type spyTaskEnqueuer struct {
	enqueuedIDs []string
}

func (s *spyTaskEnqueuer) EnqueueWebhookDelivery(_ context.Context, deliveryID string, _ int) error {
	s.enqueuedIDs = append(s.enqueuedIDs, deliveryID)
	return nil
}

func TestWebhookService_RegisterAndMaskSecret(t *testing.T) {
	repo := &stubWebhookRepo{}
	enq := &spyTaskEnqueuer{}
	svc := service.NewWebhookService(repo, enq, 5, nil)

	// Invalid URL scheme rejected
	if _, err := svc.RegisterEndpoint(context.Background(), uuid.NewString(), domain.CreateWebhookInput{
		TargetURL: "ftp://merchant.example/hook",
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for ftp scheme, got %v", err)
	}

	// Valid registration generates whsec_ secret
	ep, err := svc.RegisterEndpoint(context.Background(), uuid.NewString(), domain.CreateWebhookInput{
		TargetURL: "https://merchant.example/webhooks/blitzgate",
	})
	if err != nil {
		t.Fatalf("RegisterEndpoint failed: %v", err)
	}
	if !strings.HasPrefix(ep.SecretKey, "whsec_") || len(ep.SecretKey) < 20 {
		t.Fatalf("unexpected generated secret: %q", ep.SecretKey)
	}

	// Listing masks secrets
	list, err := svc.ListEndpoints(context.Background(), 20, 0)
	if err != nil || len(list) != 1 {
		t.Fatalf("ListEndpoints failed: len=%d err=%v", len(list), err)
	}
	if list[0].SecretKey == ep.SecretKey || !strings.Contains(list[0].SecretKey, "****") {
		t.Fatalf("expected masked secret in list, got %q", list[0].SecretKey)
	}
}

func TestWebhookService_DispatchAndReplay(t *testing.T) {
	repo := &stubWebhookRepo{
		endpoints: []domain.WebhookEndpoint{
			{ID: uuid.NewString(), TargetURL: "https://merchant.example/hook", SecretKey: "whsec_test", EventTypes: []string{domain.WebhookEventOrderPaid}, IsActive: true},
		},
	}
	enq := &spyTaskEnqueuer{}
	svc := service.NewWebhookService(repo, enq, 3, nil)

	err := svc.DispatchOrderPaid(context.Background(), &domain.Order{
		ID:            uuid.NewString(),
		UserID:        uuid.NewString(),
		TicketTierID:  uuid.NewString(),
		Quantity:      2,
		TotalPriceIDR: 500000,
		Status:        domain.OrderStatusPaid,
	})
	if err != nil {
		t.Fatalf("DispatchOrderPaid failed: %v", err)
	}
	if repo.createdDelivery == nil || len(enq.enqueuedIDs) != 1 || enq.enqueuedIDs[0] != repo.createdDelivery.ID {
		t.Fatalf("expected 1 enqueued delivery, got %+v", enq.enqueuedIDs)
	}

	replayID := uuid.NewString()
	replayed, err := svc.ReplayDelivery(context.Background(), replayID)
	if err != nil {
		t.Fatalf("ReplayDelivery failed: %v", err)
	}
	if replayed.ID != replayID || len(enq.enqueuedIDs) != 2 || enq.enqueuedIDs[1] != replayID {
		t.Fatalf("expected replayed delivery to be re-enqueued, got %+v", enq.enqueuedIDs)
	}
}
