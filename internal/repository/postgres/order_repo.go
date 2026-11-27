package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Inf-R/blitzgate/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type OrderRepository struct {
	pool *pgxpool.Pool
}

func NewOrderRepository(pool *pgxpool.Pool) *OrderRepository {
	return &OrderRepository{pool: pool}
}

func (r *OrderRepository) CreateAtomic(
	ctx context.Context,
	userID, ticketTierID string,
	quantity int,
	idempotencyKey string,
) (*domain.Order, bool, error) {
	// Fast-path idempotency check before opening a write transaction
	if existing, err := r.findByIdempotencyKey(ctx, userID, idempotencyKey); err == nil {
		return existing, false, nil
	} else if !errors.Is(err, domain.ErrNotFound) {
		return nil, false, err
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("begin order tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 1. Validate tier existence and active flash-sale window
	const checkEventQuery = `
		SELECT e.status, e.sale_starts_at, e.sale_ends_at
		FROM ticket_tiers tt
		JOIN events e ON e.id = tt.event_id
		WHERE tt.id = $1
	`
	var eventStatus string
	var saleStartsAt, saleEndsAt time.Time
	err = tx.QueryRow(ctx, checkEventQuery, ticketTierID).Scan(&eventStatus, &saleStartsAt, &saleEndsAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, false, domain.ErrNotFound
		}
		return nil, false, fmt.Errorf("check ticket tier event: %w", err)
	}

	now := time.Now().UTC()
	if eventStatus != domain.EventStatusPublished || now.Before(saleStartsAt) || now.After(saleEndsAt) {
		return nil, false, domain.ErrSaleNotActive
	}

	// 2. Atomic conditional stock deduction (prevents overselling under high concurrency)
	const deductStockQuery = `
		UPDATE ticket_tiers
		SET available_stock = available_stock - $1, updated_at = NOW()
		WHERE id = $2 AND available_stock >= $1
		RETURNING price_idr
	`
	var priceIDR int64
	err = tx.QueryRow(ctx, deductStockQuery, quantity, ticketTierID).Scan(&priceIDR)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, false, domain.ErrOutOfStock
		}
		return nil, false, fmt.Errorf("deduct stock atomically: %w", err)
	}

	// 3. Insert order with ON CONFLICT guard against simultaneous duplicate idempotency keys
	totalPrice := priceIDR * int64(quantity)
	const insertOrderQuery = `
		INSERT INTO orders (user_id, ticket_tier_id, quantity, total_price_idr, status, idempotency_key)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (user_id, idempotency_key) DO NOTHING
		RETURNING id, user_id, ticket_tier_id, quantity, total_price_idr, status, idempotency_key, paid_at, created_at, updated_at
	`
	var order domain.Order
	err = tx.QueryRow(
		ctx, insertOrderQuery,
		userID, ticketTierID, quantity, totalPrice, domain.OrderStatusPending, idempotencyKey,
	).Scan(
		&order.ID, &order.UserID, &order.TicketTierID, &order.Quantity,
		&order.TotalPriceIDR, &order.Status, &order.IdempotencyKey,
		&order.PaidAt, &order.CreatedAt, &order.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// Concurrent duplicate request with same idempotency key: rollback stock deduction and return original order
			_ = tx.Rollback(ctx)
			existing, findErr := r.findByIdempotencyKey(ctx, userID, idempotencyKey)
			if findErr != nil {
				return nil, false, findErr
			}
			return existing, false, nil
		}
		return nil, false, fmt.Errorf("insert order: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, false, fmt.Errorf("commit order tx: %w", err)
	}

	return &order, true, nil
}

func (r *OrderRepository) findByIdempotencyKey(ctx context.Context, userID, key string) (*domain.Order, error) {
	const query = `
		SELECT id, user_id, ticket_tier_id, quantity, total_price_idr, status, idempotency_key, paid_at, created_at, updated_at
		FROM orders
		WHERE user_id = $1 AND idempotency_key = $2
	`
	var o domain.Order
	err := r.pool.QueryRow(ctx, query, userID, key).Scan(
		&o.ID, &o.UserID, &o.TicketTierID, &o.Quantity,
		&o.TotalPriceIDR, &o.Status, &o.IdempotencyKey,
		&o.PaidAt, &o.CreatedAt, &o.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("find order by idempotency key: %w", err)
	}
	return &o, nil
}

func (r *OrderRepository) FindByID(ctx context.Context, id string) (*domain.Order, error) {
	const query = `
		SELECT id, user_id, ticket_tier_id, quantity, total_price_idr, status, idempotency_key, paid_at, created_at, updated_at
		FROM orders
		WHERE id = $1
	`
	var o domain.Order
	err := r.pool.QueryRow(ctx, query, id).Scan(
		&o.ID, &o.UserID, &o.TicketTierID, &o.Quantity,
		&o.TotalPriceIDR, &o.Status, &o.IdempotencyKey,
		&o.PaidAt, &o.CreatedAt, &o.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("find order by id: %w", err)
	}
	return &o, nil
}

func (r *OrderRepository) ListByUserID(ctx context.Context, userID string, limit, offset int) ([]domain.Order, error) {
	const query = `
		SELECT id, user_id, ticket_tier_id, quantity, total_price_idr, status, idempotency_key, paid_at, created_at, updated_at
		FROM orders
		WHERE user_id = $1
		ORDER BY created_at DESC
		LIMIT $2 OFFSET $3
	`
	rows, err := r.pool.Query(ctx, query, userID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list orders by user: %w", err)
	}
	defer rows.Close()

	orders := make([]domain.Order, 0)
	for rows.Next() {
		var o domain.Order
		if err := rows.Scan(
			&o.ID, &o.UserID, &o.TicketTierID, &o.Quantity,
			&o.TotalPriceIDR, &o.Status, &o.IdempotencyKey,
			&o.PaidAt, &o.CreatedAt, &o.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan order: %w", err)
		}
		orders = append(orders, o)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate orders: %w", err)
	}
	return orders, nil
}

func (r *OrderRepository) MarkPaid(ctx context.Context, orderID, userID string) (*domain.Order, error) {
	const updateQuery = `
		UPDATE orders
		SET status = 'PAID', paid_at = NOW(), updated_at = NOW()
		WHERE id = $1 AND user_id = $2 AND status = 'PENDING'
		RETURNING id, user_id, ticket_tier_id, quantity, total_price_idr, status, idempotency_key, paid_at, created_at, updated_at
	`
	var o domain.Order
	err := r.pool.QueryRow(ctx, updateQuery, orderID, userID).Scan(
		&o.ID, &o.UserID, &o.TicketTierID, &o.Quantity,
		&o.TotalPriceIDR, &o.Status, &o.IdempotencyKey,
		&o.PaidAt, &o.CreatedAt, &o.UpdatedAt,
	)
	if err == nil {
		return &o, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("mark order paid: %w", err)
	}

	// Determine exact reason why transition did not happen
	existing, findErr := r.FindByID(ctx, orderID)
	if findErr != nil {
		return nil, findErr
	}
	if existing.UserID != userID {
		return nil, domain.ErrForbidden
	}
	if existing.Status == domain.OrderStatusPaid {
		return nil, domain.ErrOrderAlreadyPaid
	}
	return nil, domain.ErrOrderNotPayable
}
