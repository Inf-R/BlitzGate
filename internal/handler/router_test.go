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

func newTestRouter(healthErr error, orderCreated bool) (*gin.Engine, *jwt.Manager) {
	gin.SetMode(gin.TestMode)
	jwtMgr := jwt.NewManager("test-secret-key-for-router-tests", time.Hour)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	r := handler.NewRouter(handler.RouterDeps{
		Logger:     logger,
		JWTManager: jwtMgr,
		Health:     handler.NewHealthHandler(stubHealthChecker{err: healthErr}),
		Auth:       handler.NewAuthHandler(stubAuthService{}),
		Events:     handler.NewEventHandler(stubEventService{}),
		Orders:     handler.NewOrderHandler(stubOrderService{created: orderCreated}),
	})
	return r, jwtMgr
}

func TestHealthEndpoint(t *testing.T) {
	r, _ := newTestRouter(nil, true)
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", w.Code)
	}

	rDown, _ := newTestRouter(errors.New("db down"), true)
	w2 := httptest.NewRecorder()
	rDown.ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/health", nil))
	if w2.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 Service Unavailable, got %d", w2.Code)
	}
}

func TestAdminGuardBlocksRegularUser(t *testing.T) {
	r, jwtMgr := newTestRouter(nil, true)
	userTok, _, _ := jwtMgr.Generate(uuid.NewString(), "user@example.com", domain.RoleUser)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/events", bytes.NewBufferString(`{}`))
	req.Header.Set("Authorization", "Bearer "+userTok)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for USER creating event, got %d", w.Code)
	}
}

func TestOrderIdempotencyReplayHeader(t *testing.T) {
	r, jwtMgr := newTestRouter(nil, false) // simulate replay (created=false)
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
