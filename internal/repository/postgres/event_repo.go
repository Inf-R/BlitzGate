package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/Inf-R/blitzgate/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type EventRepository struct {
	pool *pgxpool.Pool
}

func NewEventRepository(pool *pgxpool.Pool) *EventRepository {
	return &EventRepository{pool: pool}
}

func (r *EventRepository) CreateWithTiers(ctx context.Context, event *domain.Event, tiers []domain.TicketTier) (*domain.Event, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const insertEvent = `
		INSERT INTO events (title, description, sale_starts_at, sale_ends_at, status, created_by)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, created_at, updated_at
	`
	err = tx.QueryRow(
		ctx, insertEvent,
		event.Title, event.Description, event.SaleStartsAt, event.SaleEndsAt, event.Status, event.CreatedBy,
	).Scan(&event.ID, &event.CreatedAt, &event.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("insert event: %w", err)
	}

	const insertTier = `
		INSERT INTO ticket_tiers (event_id, name, price_idr, total_stock, available_stock)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, created_at, updated_at
	`
	createdTiers := make([]domain.TicketTier, 0, len(tiers))
	for _, t := range tiers {
		tier := domain.TicketTier{
			EventID:        event.ID,
			Name:           t.Name,
			PriceIDR:       t.PriceIDR,
			TotalStock:     t.TotalStock,
			AvailableStock: t.TotalStock,
		}
		err = tx.QueryRow(
			ctx, insertTier,
			tier.EventID, tier.Name, tier.PriceIDR, tier.TotalStock, tier.AvailableStock,
		).Scan(&tier.ID, &tier.CreatedAt, &tier.UpdatedAt)
		if err != nil {
			return nil, fmt.Errorf("insert ticket tier: %w", err)
		}
		createdTiers = append(createdTiers, tier)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit create event tx: %w", err)
	}

	event.Tiers = createdTiers
	return event, nil
}

func (r *EventRepository) ListPublished(ctx context.Context, limit, offset int) ([]domain.Event, error) {
	const listQuery = `
		SELECT id, title, description, sale_starts_at, sale_ends_at, status, created_by, created_at, updated_at
		FROM events
		WHERE status = 'PUBLISHED'
		ORDER BY sale_starts_at ASC
		LIMIT $1 OFFSET $2
	`
	rows, err := r.pool.Query(ctx, listQuery, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}
	defer rows.Close()

	events := make([]domain.Event, 0)
	eventIDs := make([]string, 0)
	for rows.Next() {
		var e domain.Event
		if err := rows.Scan(
			&e.ID, &e.Title, &e.Description, &e.SaleStartsAt, &e.SaleEndsAt,
			&e.Status, &e.CreatedBy, &e.CreatedAt, &e.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan event: %w", err)
		}
		e.Tiers = []domain.TicketTier{}
		events = append(events, e)
		eventIDs = append(eventIDs, e.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate events: %w", err)
	}
	if len(events) == 0 {
		return events, nil
	}

	// Batch load ticket tiers to avoid N+1 queries
	const tiersQuery = `
		SELECT id, event_id, name, price_idr, total_stock, available_stock, created_at, updated_at
		FROM ticket_tiers
		WHERE event_id = ANY($1::uuid[])
		ORDER BY price_idr ASC
	`
	tierRows, err := r.pool.Query(ctx, tiersQuery, eventIDs)
	if err != nil {
		return nil, fmt.Errorf("batch load ticket tiers: %w", err)
	}
	defer tierRows.Close()

	tiersByEvent := make(map[string][]domain.TicketTier, len(events))
	for tierRows.Next() {
		var t domain.TicketTier
		if err := tierRows.Scan(
			&t.ID, &t.EventID, &t.Name, &t.PriceIDR, &t.TotalStock,
			&t.AvailableStock, &t.CreatedAt, &t.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan ticket tier: %w", err)
		}
		tiersByEvent[t.EventID] = append(tiersByEvent[t.EventID], t)
	}
	if err := tierRows.Err(); err != nil {
		return nil, fmt.Errorf("iterate ticket tiers: %w", err)
	}

	for i := range events {
		if ts, ok := tiersByEvent[events[i].ID]; ok {
			events[i].Tiers = ts
		}
	}

	return events, nil
}

func (r *EventRepository) FindByIDWithTiers(ctx context.Context, id string) (*domain.Event, error) {
	const eventQuery = `
		SELECT id, title, description, sale_starts_at, sale_ends_at, status, created_by, created_at, updated_at
		FROM events
		WHERE id = $1
	`
	var e domain.Event
	err := r.pool.QueryRow(ctx, eventQuery, id).Scan(
		&e.ID, &e.Title, &e.Description, &e.SaleStartsAt, &e.SaleEndsAt,
		&e.Status, &e.CreatedBy, &e.CreatedAt, &e.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("find event by id: %w", err)
	}

	const tiersQuery = `
		SELECT id, event_id, name, price_idr, total_stock, available_stock, created_at, updated_at
		FROM ticket_tiers
		WHERE event_id = $1
		ORDER BY price_idr ASC
	`
	rows, err := r.pool.Query(ctx, tiersQuery, e.ID)
	if err != nil {
		return nil, fmt.Errorf("find event tiers: %w", err)
	}
	defer rows.Close()

	e.Tiers = make([]domain.TicketTier, 0)
	for rows.Next() {
		var t domain.TicketTier
		if err := rows.Scan(
			&t.ID, &t.EventID, &t.Name, &t.PriceIDR, &t.TotalStock,
			&t.AvailableStock, &t.CreatedAt, &t.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan event tier: %w", err)
		}
		e.Tiers = append(e.Tiers, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate event tiers: %w", err)
	}

	return &e, nil
}

func (r *EventRepository) FindEventIDByTierID(ctx context.Context, tierID string) (string, error) {
	const query = `SELECT event_id FROM ticket_tiers WHERE id = $1`
	var eventID string
	if err := r.pool.QueryRow(ctx, query, tierID).Scan(&eventID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", domain.ErrNotFound
		}
		return "", fmt.Errorf("find event id by tier id: %w", err)
	}
	return eventID, nil
}
