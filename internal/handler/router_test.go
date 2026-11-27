package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Inf-R/blitzgate/internal/domain"
	"github.com/Inf-R/blitzgate/internal/handler"
	"github.com/Inf-R/blitzgate/pkg/jwt"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type stubHealthChecker struct{ err error }

func (s stubHealthChecker) Ping(_ context.Context) error { return s.err }

type stubRateLimiter struct {
	allow bool
}

func (s stubRateLimiter) Allow(_ context.Context, _ string, _ int, _ time.Duration) (domain.RateLimitResult, error) {
	if !s.allow {
		return domain.RateLimitResult{Allowed: false, Remaining: 0, RetryAfter: 12 * time.Second}, nil
	}
	return domain.RateLimitResult{Allowed: true, Remaining: 9, RetryAfter: 0}, nil
}

type stubAuthService struct{}

func (stubAuthService) Register(_ context.Context, in domain.RegisterInput) (*domain.AuthResponse, error) {
	return &domain.AuthResponse{AccessToken: "tok", TokenType: "Bearer", User: domain.User{Email: in.Email}}, nil
}
func (stubAuthService) Login(_ context.Context, _ domain.LoginInput) (*domain.AuthResponse, error) {
	return &domain.AuthResponse{AccessToken: "tok", TokenType: "Bearer"}, nil
}
func (stubAuthService) EnsureSeedAdmin(_ context.Context, _, _ string) error { return nil }

type stubEventService struct{}

func (stubEventService) CreateEvent(_ context.Context, _ string, in domain.CreateEventInput) (*domain.Event, error) {
	return &domain.Event{ID: uuid.NewString(), Title: in.Title}, nil
}
func (stubEventService) ListEvents(_ context.Context, _, _ int) ([]domain.Event, error) {
	return []domain.Event{}, nil
}
func (stubEventService) GetEvent(_ context.Context, id string) (*domain.Event, error) {
	return &domain.Event{ID: id}, nil
}

type stubOrderService struct {
	created bool
}

func (s stubOrderService) CreateOrder(_ context.Context, userID, key string, in domain.CreateOrderInput) (*domain.Order, bool, error) {
	if key == "" {
		return nil, false, domain.ErrMissingIdempotencyKey
	}
	return &domain.Order{
		ID:             uuid.NewString(),
		UserID:         userID,
		TicketTierID:   in.TicketTierID,
		Quantity:       in.Quantity,
		IdempotencyKey: key,
		Status:         domain.OrderStatusPending,
	}, s.created, nil
}
func (stubOrderService) GetOrder(_ context.Context, _, _, id string) (*domain.Order, error) {
	return &domain.Order{ID: id}, nil
}
func (stubOrderService) ListMyOrders(_ context.Context, _ string, _, _ int) ([]domain.Order, error) {
	return []domain.Order{}, nil
}
func (stubOrderService) PayOrder(_ context.Context, _, id string) (*domain.Order, error) {
	return &domain.Order{ID: id, Status: domain.OrderStatusPaid}, nil
}

type stubWebhookService struct{}

func (stubWebhookService) RegisterEndpoint(_ context.Context, ownerID string, in domain.CreateWebhookInput) (*domain.WebhookEndpoint, error) {
	return &domain.WebhookEndpoint{ID: uuid.NewString(), OwnerID: ownerID, TargetURL: in.TargetURL, SecretKey: "whsec_stub"}, nil
}
func (stubWebhookService) ListEndpoints(_ context.Context, _, _ int) ([]domain.WebhookEndpoint, error) {
	return []domain.WebhookEndpoint{}, nil
}
func (stubWebhookService) ListDeliveries(_ context.Context, _ string, _, _ int) ([]domain.WebhookDelivery, error) {
	return []domain.WebhookDelivery{}, nil
}
func (stubWebhookService) DispatchOrderPaid(_ context.Context, _ *domain.Order) error { return nil }
func (stubWebhookService) ReplayDelivery(_ context.Context, id string) (*domain.WebhookDelivery, error) {
	return &domain.WebhookDelivery{ID: id, Status: domain.WebhookStatusPending}, nil
}

func newTestRouter(dbErr, redisErr error, orderCreated bool, limiter domain.RateLimiter) (*gin.Engine, *jwt.Manager) {
	gin.SetMode(gin.TestMode)
	jwtMgr := jwt.NewManager("test-secret-key-for-router-tests", time.Hour)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	r := handler.NewRouter(handler.RouterDeps{
		Logger:      logger,
		JWTManager:  jwtMgr,
		RateLimiter: limiter,
		RateLimits: handler.RateLimitConfig{
			AuthMax:     10,
			AuthWindow:  time.Minute,
			OrderMax:    10,
			OrderWindow: time.Minute,
		},
		Health:   handler.NewHealthHandler(stubHealthChecker{err: dbErr}, stubHealthChecker{err: redisErr}),
		Auth:     handler.NewAuthHandler(stubAuthService{}),
		Events:   handler.NewEventHandler(stubEventService{}),
		Orders:   handler.NewOrderHandler(stubOrderService{created: orderCreated}),
		Webhooks: handler.NewWebhookHandler(stubWebhookService{}),
	})
	return r, jwtMgr
}

func TestHealthEndpoint(t *testing.T) {
	r, _ := newTestRouter(nil, nil, true, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/health", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", w.Code)
	}

	rDBDown, _ := newTestRouter(errors.New("db down"), nil, true, nil)
	w2 := httptest.NewRecorder()
	rDBDown.ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/health", nil))
	if w2.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when DB is down, got %d", w2.Code)
	}

	rRedisDown, _ := newTestRouter(nil, errors.New("redis down"), true, nil)
	w3 := httptest.NewRecorder()
	rRedisDown.ServeHTTP(w3, httptest.NewRequest(http.MethodGet, "/health", nil))
	if w3.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when Redis is down, got %d", w3.Code)
	}
}

func TestAdminGuardBlocksRegularUser(t *testing.T) {
	r, jwtMgr := newTestRouter(nil, nil, true, nil)
	userTok, _, _ := jwtMgr.Generate(uuid.NewString(), "user@example.com", domain.RoleUser)

	// Events creation blocked for USER
	req := httptest.NewRequest(http.MethodPost, "/api/v1/events", bytes.NewBufferString(`{}`))
	req.Header.Set("Authorization", "Bearer "+userTok)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for USER creating event, got %d", w.Code)
	}

	// Webhook listing blocked for USER
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/webhooks", nil)
	req2.Header.Set("Authorization", "Bearer "+userTok)
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)
	if w2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for USER listing webhooks, got %d", w2.Code)
	}
}

func TestOrderRateLimitReturns429(t *testing.T) {
	r, jwtMgr := newTestRouter(nil, nil, true, stubRateLimiter{allow: false})
	userTok, _, _ := jwtMgr.Generate(uuid.NewString(), "user@example.com", domain.RoleUser)

	body, _ := json.Marshal(domain.CreateOrderInput{
		TicketTierID: uuid.NewString(),
		Quantity:     1,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/orders", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+userTok)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "req-rl-1")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 Too Many Requests, got %d (%s)", w.Code, w.Body.String())
	}
	if w.Header().Get("Retry-After") == "" || w.Header().Get("X-RateLimit-Limit") != "10" {
		t.Fatalf("expected rate limit headers, got Limit=%q Retry-After=%q",
			w.Header().Get("X-RateLimit-Limit"), w.Header().Get("Retry-After"))
	}
}

func TestOrderIdempotencyReplayHeader(t *testing.T) {
	r, jwtMgr := newTestRouter(nil, nil, false, stubRateLimiter{allow: true})
	userTok, _, _ := jwtMgr.Generate(uuid.NewString(), "user@example.com", domain.RoleUser)

	body, _ := json.Marshal(domain.CreateOrderInput{
		TicketTierID: uuid.NewString(),
		Quantity:     2,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/orders", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+userTok)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "req-unique-123")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK on idempotency replay, got %d (%s)", w.Code, w.Body.String())
	}
	if w.Header().Get("X-Idempotency-Replayed") != "true" {
		t.Fatal("expected X-Idempotency-Replayed header to be true")
	}
}
