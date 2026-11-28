//go:build integration

package integration_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Inf-R/blitzgate/internal/domain"
	"github.com/Inf-R/blitzgate/internal/repository/postgres"
	redisrepo "github.com/Inf-R/blitzgate/internal/repository/redis"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func getEnvOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func setupIntegrationDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := getEnvOrDefault("INTEGRATION_DATABASE_URL", "postgres://blitzgate:blitzgate_secret@localhost:5432/blitzgate?sslmode=disable")
	pool, err := postgres.NewPool(context.Background(), dsn, 60, 10)
	if err != nil {
		t.Fatalf("failed to connect to integration PostgreSQL: %v", err)
	}
	t.Cleanup(func() { pool.Close() })
	return pool
}

func seedTestUserAndEvent(t *testing.T, pool *pgxpool.Pool, stock int) (userID, eventID, tierID string) {
	t.Helper()
	ctx := context.Background()
	userRepo := postgres.NewUserRepository(pool)
	eventRepo := postgres.NewEventRepository(pool)

	user := &domain.User{
		Email:        fmt.Sprintf("integ_%s@example.com", uuid.NewString()),
		FullName:     "Integration Test User",
		PasswordHash: "$2a$10$dummyhashfortestingonly123456789012345678901234567890",
		Role:         domain.RoleAdmin,
	}
	if err := userRepo.Create(ctx, user); err != nil {
		t.Fatalf("seed user: %v", err)
	}

	now := time.Now().UTC()
	ev, err := eventRepo.CreateWithTiers(ctx, &domain.Event{
		Title:        "Integration Stress Event " + uuid.NewString()[:8],
		Description:  "Concurrency invariant verification",
		SaleStartsAt: now.Add(-5 * time.Minute),
		SaleEndsAt:   now.Add(1 * time.Hour),
		Status:       domain.EventStatusPublished,
		CreatedBy:    user.ID,
	}, []domain.TicketTier{
		{Name: "Flash Tier", PriceIDR: 150000, TotalStock: stock},
	})
	if err != nil {
		t.Fatalf("seed event: %v", err)
	}

	t.Cleanup(func() {
		cleanCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = pool.Exec(cleanCtx, `DELETE FROM orders WHERE ticket_tier_id = $1`, ev.Tiers[0].ID)
		_, _ = pool.Exec(cleanCtx, `DELETE FROM events WHERE id = $1`, ev.ID)
		_, _ = pool.Exec(cleanCtx, `DELETE FROM users WHERE id = $1`, user.ID)
	})

	return user.ID, ev.ID, ev.Tiers[0].ID
}

// TestConcurrentCheckout_ZeroOverselling launches 100 simultaneous goroutines competing
// for 25 tickets and verifies strict 0% overselling and exact stock accounting.
func TestConcurrentCheckout_ZeroOverselling(t *testing.T) {
	pool := setupIntegrationDB(t)
	const (
		initialStock = 25
		concurrency  = 100
	)
	userID, _, tierID := seedTestUserAndEvent(t, pool, initialStock)
	orderRepo := postgres.NewOrderRepository(pool)

	var (
		wg              sync.WaitGroup
		startBarrier    = make(chan struct{})
		successCount    atomic.Int32
		outOfStockCount atomic.Int32
		otherErrCount   atomic.Int32
	)

	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-startBarrier

			idemKey := fmt.Sprintf("stress-%d-%s", idx, uuid.NewString())
			_, created, err := orderRepo.CreateAtomic(context.Background(), userID, tierID, 1, idemKey)
			switch {
			case err == nil && created:
				successCount.Add(1)
			case errors.Is(err, domain.ErrOutOfStock):
				outOfStockCount.Add(1)
			default:
				otherErrCount.Add(1)
				t.Errorf("goroutine %d unexpected result: created=%v err=%v", idx, created, err)
			}
		}(i)
	}

	// Release all 100 goroutines at the exact same instant
	close(startBarrier)
	wg.Wait()

	if got := successCount.Load(); got != initialStock {
		t.Fatalf("overselling/underselling detected: expected %d successful orders, got %d", initialStock, got)
	}
	if got := outOfStockCount.Load(); got != concurrency-initialStock {
		t.Fatalf("expected %d ErrOutOfStock rejections, got %d", concurrency-initialStock, got)
	}
	if got := otherErrCount.Load(); got != 0 {
		t.Fatalf("expected 0 unexpected errors, got %d", got)
	}

	// Verify ground-truth invariants directly in PostgreSQL
	var remainingStock, totalOrders int
	if err := pool.QueryRow(context.Background(), `SELECT available_stock FROM ticket_tiers WHERE id = $1`, tierID).Scan(&remainingStock); err != nil {
		t.Fatalf("query remaining stock: %v", err)
	}
	if err := pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM orders WHERE ticket_tier_id = $1`, tierID).Scan(&totalOrders); err != nil {
		t.Fatalf("query total orders: %v", err)
	}

	if remainingStock != 0 {
		t.Fatalf("expected available_stock=0, got %d", remainingStock)
	}
	if totalOrders != initialStock {
		t.Fatalf("expected %d rows in orders table, got %d", initialStock, totalOrders)
	}
}

// TestConcurrentCheckout_DuplicateIdempotencyKeyRace fires 20 simultaneous requests with
// the exact same Idempotency-Key and verifies stock is deducted exactly once.
func TestConcurrentCheckout_DuplicateIdempotencyKeyRace(t *testing.T) {
	pool := setupIntegrationDB(t)
	const (
		initialStock = 10
		concurrency  = 20
	)
	userID, _, tierID := seedTestUserAndEvent(t, pool, initialStock)
	orderRepo := postgres.NewOrderRepository(pool)

	sharedIdemKey := "race-idem-" + uuid.NewString()
	var (
		wg           sync.WaitGroup
		startBarrier = make(chan struct{})
		createdTrue  atomic.Int32
		createdFalse atomic.Int32
		mu           sync.Mutex
		orderIDs     = make(map[string]struct{})
	)

	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-startBarrier

			order, created, err := orderRepo.CreateAtomic(context.Background(), userID, tierID, 1, sharedIdemKey)
			if err != nil {
				t.Errorf("goroutine %d unexpected error: %v", idx, err)
				return
			}
			if created {
				createdTrue.Add(1)
			} else {
				createdFalse.Add(1)
			}
			mu.Lock()
			orderIDs[order.ID] = struct{}{}
			mu.Unlock()
		}(i)
	}

	close(startBarrier)
	wg.Wait()

	if got := createdTrue.Load(); got != 1 {
		t.Fatalf("expected exactly 1 request with created=true, got %d", got)
	}
	if got := createdFalse.Load(); got != concurrency-1 {
		t.Fatalf("expected %d replayed requests, got %d", concurrency-1, got)
	}
	if len(orderIDs) != 1 {
		t.Fatalf("expected all 20 goroutines to receive the same order ID, got %d distinct IDs", len(orderIDs))
	}

	var remainingStock int
	if err := pool.QueryRow(context.Background(), `SELECT available_stock FROM ticket_tiers WHERE id = $1`, tierID).Scan(&remainingStock); err != nil {
		t.Fatalf("query remaining stock: %v", err)
	}
	if remainingStock != initialStock-1 {
		t.Fatalf("double stock deduction detected: expected available_stock=%d, got %d", initialStock-1, remainingStock)
	}
}

// TestRedisSlidingWindowRateLimiter_ConcurrentExactLimit fires 30 simultaneous requests
// against a limit of 10 and asserts atomic enforcement via the Redis Lua script.
func TestRedisSlidingWindowRateLimiter_ConcurrentExactLimit(t *testing.T) {
	addr := getEnvOrDefault("INTEGRATION_REDIS_ADDR", "localhost:6379")
	client, err := redisrepo.NewClient(context.Background(), addr, "", 0)
	if err != nil {
		t.Fatalf("connect integration Redis: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })

	limiter := redisrepo.NewSlidingWindowRateLimiter(client)
	key := "blitzgate:test:rl:" + uuid.NewString()
	t.Cleanup(func() { _ = client.Del(context.Background(), key).Err() })

	const (
		limit       = 10
		concurrency = 30
	)
	var (
		wg           sync.WaitGroup
		startBarrier = make(chan struct{})
		allowed      atomic.Int32
		denied       atomic.Int32
	)

	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-startBarrier

			res, err := limiter.Allow(context.Background(), key, limit, 30*time.Second)
			if err != nil {
				t.Errorf("goroutine %d rate limiter error: %v", idx, err)
				return
			}
			if res.Allowed {
				allowed.Add(1)
			} else {
				denied.Add(1)
			}
		}(i)
	}

	close(startBarrier)
	wg.Wait()

	if got := allowed.Load(); got != limit {
		t.Fatalf("atomic Lua rate limit breach: expected %d allowed, got %d", limit, got)
	}
	if got := denied.Load(); got != concurrency-limit {
		t.Fatalf("expected %d denied, got %d", concurrency-limit, got)
	}
}
