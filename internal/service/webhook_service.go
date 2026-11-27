package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/Inf-R/blitzgate/internal/domain"
	"github.com/Inf-R/blitzgate/pkg/crypto"
	"github.com/google/uuid"
)

var supportedWebhookEvents = map[string]struct{}{
	domain.WebhookEventOrderPaid: {},
}

var validDeliveryStatuses = map[string]struct{}{
	domain.WebhookStatusPending:    {},
	domain.WebhookStatusSuccess:    {},
	domain.WebhookStatusRetrying:   {},
	domain.WebhookStatusDeadLetter: {},
}

type WebhookService struct {
	repo        domain.WebhookRepository
	enqueuer    domain.TaskEnqueuer
	maxAttempts int
	logger      *slog.Logger
}

func NewWebhookService(
	repo domain.WebhookRepository,
	enqueuer domain.TaskEnqueuer,
	maxAttempts int,
	logger *slog.Logger,
) *WebhookService {
	if maxAttempts < 1 {
		maxAttempts = 5
	}
	return &WebhookService{
		repo:        repo,
		enqueuer:    enqueuer,
		maxAttempts: maxAttempts,
		logger:      logger,
	}
}

func (s *WebhookService) RegisterEndpoint(ctx context.Context, ownerID string, input domain.CreateWebhookInput) (*domain.WebhookEndpoint, error) {
	targetURL := strings.TrimSpace(input.TargetURL)
	parsed, err := url.ParseRequestURI(targetURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("%w: target_url must be a valid http or https URL", domain.ErrInvalidInput)
	}

	eventTypes := input.EventTypes
	if len(eventTypes) == 0 {
		eventTypes = []string{domain.WebhookEventOrderPaid}
	}
	seen := make(map[string]struct{}, len(eventTypes))
	normalized := make([]string, 0, len(eventTypes))
	for _, et := range eventTypes {
		et = strings.TrimSpace(et)
		if _, ok := supportedWebhookEvents[et]; !ok {
			return nil, fmt.Errorf("%w: unsupported webhook event type %q", domain.ErrInvalidInput, et)
		}
		if _, dup := seen[et]; !dup {
			seen[et] = struct{}{}
			normalized = append(normalized, et)
		}
	}

	secretHex, err := crypto.GenerateSecret(24)
	if err != nil {
		return nil, err
	}

	ep := &domain.WebhookEndpoint{
		OwnerID:    ownerID,
		TargetURL:  targetURL,
		SecretKey:  "whsec_" + secretHex,
		EventTypes: normalized,
		IsActive:   true,
	}

	if err := s.repo.CreateEndpoint(ctx, ep); err != nil {
		return nil, err
	}
	return ep, nil
}

func (s *WebhookService) ListEndpoints(ctx context.Context, limit, offset int) ([]domain.WebhookEndpoint, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}

	endpoints, err := s.repo.ListEndpoints(ctx, limit, offset)
	if err != nil {
		return nil, err
	}

	// Mask signing secrets on list responses
	for i := range endpoints {
		endpoints[i].SecretKey = maskSecret(endpoints[i].SecretKey)
	}
	return endpoints, nil
}

func (s *WebhookService) ListDeliveries(ctx context.Context, status string, limit, offset int) ([]domain.WebhookDelivery, error) {
	status = strings.ToUpper(strings.TrimSpace(status))
	if status != "" {
		if _, ok := validDeliveryStatuses[status]; !ok {
			return nil, fmt.Errorf("%w: invalid delivery status %q", domain.ErrInvalidInput, status)
		}
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}

	return s.repo.ListDeliveries(ctx, status, limit, offset)
}

func (s *WebhookService) DispatchOrderPaid(ctx context.Context, order *domain.Order) error {
	endpoints, err := s.repo.FindActiveEndpointsByEvent(ctx, domain.WebhookEventOrderPaid)
	if err != nil {
		return fmt.Errorf("find subscribed webhook endpoints: %w", err)
	}
	if len(endpoints) == 0 {
		return nil
	}

	payloadStruct := map[string]any{
		"event":      domain.WebhookEventOrderPaid,
		"created_at": time.Now().UTC().Format(time.RFC3339Nano),
		"data": map[string]any{
			"order_id":        order.ID,
			"user_id":         order.UserID,
			"ticket_tier_id":  order.TicketTierID,
			"quantity":        order.Quantity,
			"total_price_idr": order.TotalPriceIDR,
			"status":          order.Status,
			"paid_at":         order.PaidAt,
		},
	}
	payloadBytes, err := json.Marshal(payloadStruct)
	if err != nil {
		return fmt.Errorf("marshal webhook payload: %w", err)
	}

	var firstErr error
	for _, ep := range endpoints {
		delivery := &domain.WebhookDelivery{
			EndpointID:  ep.ID,
			OrderID:     order.ID,
			EventType:   domain.WebhookEventOrderPaid,
			Payload:     payloadBytes,
			Status:      domain.WebhookStatusPending,
			MaxAttempts: s.maxAttempts,
		}
		if err := s.repo.CreateDelivery(ctx, delivery); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if s.enqueuer != nil {
			if err := s.enqueuer.EnqueueWebhookDelivery(ctx, delivery.ID, delivery.MaxAttempts); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				if s.logger != nil {
					s.logger.Error("failed to enqueue webhook delivery",
						slog.String("delivery_id", delivery.ID),
						slog.Any("error", err),
					)
				}
			}
		}
	}

	return firstErr
}

func (s *WebhookService) ReplayDelivery(ctx context.Context, deliveryID string) (*domain.WebhookDelivery, error) {
	if _, err := uuid.Parse(deliveryID); err != nil {
		return nil, fmt.Errorf("%w: invalid delivery id", domain.ErrInvalidInput)
	}

	delivery, err := s.repo.ResetDeliveryForReplay(ctx, deliveryID, s.maxAttempts)
	if err != nil {
		return nil, err
	}

	if s.enqueuer != nil {
		if err := s.enqueuer.EnqueueWebhookDelivery(ctx, delivery.ID, delivery.MaxAttempts); err != nil {
			return nil, fmt.Errorf("re-enqueue replayed delivery: %w", err)
		}
	}

	return delivery, nil
}

func maskSecret(secret string) string {
	if len(secret) <= 10 {
		return "****"
	}
	return secret[:6] + "****" + secret[len(secret)-4:]
}
