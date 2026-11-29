package worker_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Inf-R/blitzgate/internal/domain"
	"github.com/Inf-R/blitzgate/internal/worker"
	"github.com/Inf-R/blitzgate/pkg/crypto"
)

type spyWebhookRepo struct {
	delivery *domain.WebhookDelivery

	lastStatus       string
	lastAttemptCount int
	lastHTTPStatus   *int
	lastError        string
	lastNextRetryAt  *time.Time
}

func (s *spyWebhookRepo) CreateEndpoint(_ context.Context, _ *domain.WebhookEndpoint) error {
	return nil
}
func (s *spyWebhookRepo) ListEndpoints(_ context.Context, _, _ int) ([]domain.WebhookEndpoint, error) {
	return nil, nil
}
func (s *spyWebhookRepo) FindActiveEndpointsByEvent(_ context.Context, _ string) ([]domain.WebhookEndpoint, error) {
	return nil, nil
}
func (s *spyWebhookRepo) CreateDelivery(_ context.Context, _ *domain.WebhookDelivery) error {
	return nil
}
func (s *spyWebhookRepo) FindDeliveryWithEndpoint(_ context.Context, _ string) (*domain.WebhookDelivery, error) {
	return s.delivery, nil
}
func (s *spyWebhookRepo) ListDeliveries(_ context.Context, _ string, _, _ int) ([]domain.WebhookDelivery, error) {
	return nil, nil
}
func (s *spyWebhookRepo) MarkDeliverySuccess(_ context.Context, _ string, attemptCount int, httpStatus int) error {
	s.lastStatus = domain.WebhookStatusSuccess
	s.lastAttemptCount = attemptCount
	s.lastHTTPStatus = &httpStatus
	return nil
}
func (s *spyWebhookRepo) MarkDeliveryRetrying(_ context.Context, _ string, attemptCount int, httpStatus *int, errMsg string, nextRetryAt time.Time) error {
	s.lastStatus = domain.WebhookStatusRetrying
	s.lastAttemptCount = attemptCount
	s.lastHTTPStatus = httpStatus
	s.lastError = errMsg
	s.lastNextRetryAt = &nextRetryAt
	return nil
}
func (s *spyWebhookRepo) MarkDeliveryDeadLetter(_ context.Context, _ string, attemptCount int, httpStatus *int, errMsg string) error {
	s.lastStatus = domain.WebhookStatusDeadLetter
	s.lastAttemptCount = attemptCount
	s.lastHTTPStatus = httpStatus
	s.lastError = errMsg
	return nil
}
func (s *spyWebhookRepo) ResetDeliveryForReplay(_ context.Context, _ string, _ int) (*domain.WebhookDelivery, error) {
	return nil, nil
}

func TestWebhookProcessor_SuccessAndValidHMACSignature(t *testing.T) {
	secret := "whsec_super_secret_key"
	payload := json.RawMessage(`{"event":"order.paid","data":{"order_id":"ord-1"}}`)

	var receivedSig, receivedTS, receivedEvent, receivedID string
	var receivedBody []byte

	merchantSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedSig = r.Header.Get(worker.HeaderWebhookSignature)
		receivedTS = r.Header.Get(worker.HeaderWebhookTimestamp)
		receivedEvent = r.Header.Get(worker.HeaderWebhookEvent)
		receivedID = r.Header.Get(worker.HeaderWebhookDeliveryID)
		receivedBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer merchantSrv.Close()

	repo := &spyWebhookRepo{
		delivery: &domain.WebhookDelivery{
			ID:          "deliv-123",
			TargetURL:   merchantSrv.URL,
			SecretKey:   secret,
			EventType:   domain.WebhookEventOrderPaid,
			Payload:     payload,
			Status:      domain.WebhookStatusPending,
			MaxAttempts: 3,
		},
	}

	proc := worker.NewWebhookProcessor(repo, 2*time.Second, 5*time.Second, nil)
	if err := proc.Deliver(context.Background(), "deliv-123", 1, 3); err != nil {
		t.Fatalf("expected successful delivery, got err: %v", err)
	}

	if repo.lastStatus != domain.WebhookStatusSuccess || repo.lastAttemptCount != 1 {
		t.Fatalf("unexpected repo update: status=%s attempt=%d", repo.lastStatus, repo.lastAttemptCount)
	}
	if receivedEvent != domain.WebhookEventOrderPaid || receivedID != "deliv-123" {
		t.Fatalf("unexpected headers: event=%q id=%q", receivedEvent, receivedID)
	}

	// Verify HMAC-SHA256 signature over "<timestamp>.<raw_payload>"
	hexSig := strings.TrimPrefix(receivedSig, "sha256=")
	signedMsg := []byte(receivedTS + "." + string(receivedBody))
	if !crypto.VerifyHMACSHA256(signedMsg, secret, hexSig) {
		t.Fatalf("HMAC signature verification failed: sig=%q ts=%q", receivedSig, receivedTS)
	}
}

func TestWebhookProcessor_RetryAndDeadLetterTransition(t *testing.T) {
	failingMerchant := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer failingMerchant.Close()

	repo := &spyWebhookRepo{
		delivery: &domain.WebhookDelivery{
			ID:          "deliv-fail",
			TargetURL:   failingMerchant.URL,
			SecretKey:   "whsec_fail",
			EventType:   domain.WebhookEventOrderPaid,
			Payload:     json.RawMessage(`{"event":"order.paid"}`),
			Status:      domain.WebhookStatusPending,
			MaxAttempts: 3,
		},
	}

	proc := worker.NewWebhookProcessor(repo, 2*time.Second, 5*time.Second, nil)

	// Attempt 1 of 3 -> RETRYING
	if err := proc.Deliver(context.Background(), "deliv-fail", 1, 3); err == nil {
		t.Fatal("expected error on 500 response")
	}
	if repo.lastStatus != domain.WebhookStatusRetrying || repo.lastNextRetryAt == nil {
		t.Fatalf("expected RETRYING with next_retry_at, got status=%s next=%v", repo.lastStatus, repo.lastNextRetryAt)
	}

	// Attempt 3 of 3 -> DEAD_LETTER
	if err := proc.Deliver(context.Background(), "deliv-fail", 3, 3); err == nil {
		t.Fatal("expected error on final attempt")
	}
	if repo.lastStatus != domain.WebhookStatusDeadLetter || repo.lastAttemptCount != 3 {
		t.Fatalf("expected DEAD_LETTER on attempt 3, got status=%s attempt=%d", repo.lastStatus, repo.lastAttemptCount)
	}
}

func TestWebhookProcessor_ExponentialBackoff(t *testing.T) {
	proc := worker.NewWebhookProcessor(nil, 2*time.Second, 5*time.Second, nil)

	cases := []struct {
		attempt int
		want    time.Duration
	}{
		{1, 5 * time.Second},
		{2, 10 * time.Second},
		{3, 20 * time.Second},
		{4, 40 * time.Second},
		{20, 10 * time.Minute}, // capped
	}
	for _, tc := range cases {
		got := proc.RetryDelay(tc.attempt)
		if got != tc.want {
			t.Fatalf("RetryDelay(%d) = %v, want %v", tc.attempt, got, tc.want)
		}
	}
}
