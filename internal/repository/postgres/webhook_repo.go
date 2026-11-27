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

type WebhookRepository struct {
	pool *pgxpool.Pool
}

func NewWebhookRepository(pool *pgxpool.Pool) *WebhookRepository {
	return &WebhookRepository{pool: pool}
}

func (r *WebhookRepository) CreateEndpoint(ctx context.Context, endpoint *domain.WebhookEndpoint) error {
	const query = `
		INSERT INTO webhook_endpoints (owner_id, target_url, secret_key, event_types, is_active)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, created_at, updated_at
	`
	err := r.pool.QueryRow(
		ctx, query,
		endpoint.OwnerID, endpoint.TargetURL, endpoint.SecretKey, endpoint.EventTypes, endpoint.IsActive,
	).Scan(&endpoint.ID, &endpoint.CreatedAt, &endpoint.UpdatedAt)
	if err != nil {
		return fmt.Errorf("insert webhook endpoint: %w", err)
	}
	return nil
}

func (r *WebhookRepository) ListEndpoints(ctx context.Context, limit, offset int) ([]domain.WebhookEndpoint, error) {
	const query = `
		SELECT id, owner_id, target_url, secret_key, event_types, is_active, created_at, updated_at
		FROM webhook_endpoints
		ORDER BY created_at DESC
		LIMIT $1 OFFSET $2
	`
	rows, err := r.pool.Query(ctx, query, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list webhook endpoints: %w", err)
	}
	defer rows.Close()

	endpoints := make([]domain.WebhookEndpoint, 0)
	for rows.Next() {
		var ep domain.WebhookEndpoint
		if err := rows.Scan(
			&ep.ID, &ep.OwnerID, &ep.TargetURL, &ep.SecretKey,
			&ep.EventTypes, &ep.IsActive, &ep.CreatedAt, &ep.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan webhook endpoint: %w", err)
		}
		endpoints = append(endpoints, ep)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate webhook endpoints: %w", err)
	}
	return endpoints, nil
}

func (r *WebhookRepository) FindActiveEndpointsByEvent(ctx context.Context, eventType string) ([]domain.WebhookEndpoint, error) {
	const query = `
		SELECT id, owner_id, target_url, secret_key, event_types, is_active, created_at, updated_at
		FROM webhook_endpoints
		WHERE is_active = TRUE AND $1 = ANY(event_types)
		ORDER BY created_at ASC
	`
	rows, err := r.pool.Query(ctx, query, eventType)
	if err != nil {
		return nil, fmt.Errorf("find active webhook endpoints: %w", err)
	}
	defer rows.Close()

	endpoints := make([]domain.WebhookEndpoint, 0)
	for rows.Next() {
		var ep domain.WebhookEndpoint
		if err := rows.Scan(
			&ep.ID, &ep.OwnerID, &ep.TargetURL, &ep.SecretKey,
			&ep.EventTypes, &ep.IsActive, &ep.CreatedAt, &ep.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan active webhook endpoint: %w", err)
		}
		endpoints = append(endpoints, ep)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate active webhook endpoints: %w", err)
	}
	return endpoints, nil
}

func (r *WebhookRepository) CreateDelivery(ctx context.Context, d *domain.WebhookDelivery) error {
	const query = `
		INSERT INTO webhook_deliveries (endpoint_id, order_id, event_type, payload, status, max_attempts)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, attempt_count, created_at, updated_at
	`
	err := r.pool.QueryRow(
		ctx, query,
		d.EndpointID, d.OrderID, d.EventType, []byte(d.Payload), d.Status, d.MaxAttempts,
	).Scan(&d.ID, &d.AttemptCount, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		return fmt.Errorf("insert webhook delivery: %w", err)
	}
	return nil
}

func (r *WebhookRepository) FindDeliveryWithEndpoint(ctx context.Context, deliveryID string) (*domain.WebhookDelivery, error) {
	const query = `
		SELECT
			wd.id, wd.endpoint_id, we.target_url, we.secret_key,
			wd.order_id, wd.event_type, wd.payload, wd.status,
			wd.attempt_count, wd.max_attempts, wd.last_http_status,
			wd.last_error, wd.next_retry_at, wd.created_at, wd.updated_at
		FROM webhook_deliveries wd
		JOIN webhook_endpoints we ON we.id = wd.endpoint_id
		WHERE wd.id = $1
	`
	var d domain.WebhookDelivery
	var rawPayload []byte
	err := r.pool.QueryRow(ctx, query, deliveryID).Scan(
		&d.ID, &d.EndpointID, &d.TargetURL, &d.SecretKey,
		&d.OrderID, &d.EventType, &rawPayload, &d.Status,
		&d.AttemptCount, &d.MaxAttempts, &d.LastHTTPStatus,
		&d.LastError, &d.NextRetryAt, &d.CreatedAt, &d.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("find webhook delivery with endpoint: %w", err)
	}
	d.Payload = rawPayload
	return &d, nil
}

func (r *WebhookRepository) ListDeliveries(ctx context.Context, status string, limit, offset int) ([]domain.WebhookDelivery, error) {
	const query = `
		SELECT
			wd.id, wd.endpoint_id, we.target_url,
			wd.order_id, wd.event_type, wd.payload, wd.status,
			wd.attempt_count, wd.max_attempts, wd.last_http_status,
			wd.last_error, wd.next_retry_at, wd.created_at, wd.updated_at
		FROM webhook_deliveries wd
		JOIN webhook_endpoints we ON we.id = wd.endpoint_id
		WHERE ($1 = '' OR wd.status = $1)
		ORDER BY wd.created_at DESC
		LIMIT $2 OFFSET $3
	`
	rows, err := r.pool.Query(ctx, query, status, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list webhook deliveries: %w", err)
	}
	defer rows.Close()

	deliveries := make([]domain.WebhookDelivery, 0)
	for rows.Next() {
		var d domain.WebhookDelivery
		var rawPayload []byte
		if err := rows.Scan(
			&d.ID, &d.EndpointID, &d.TargetURL,
			&d.OrderID, &d.EventType, &rawPayload, &d.Status,
			&d.AttemptCount, &d.MaxAttempts, &d.LastHTTPStatus,
			&d.LastError, &d.NextRetryAt, &d.CreatedAt, &d.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan webhook delivery: %w", err)
		}
		d.Payload = rawPayload
		deliveries = append(deliveries, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate webhook deliveries: %w", err)
	}
	return deliveries, nil
}

func (r *WebhookRepository) MarkDeliverySuccess(ctx context.Context, deliveryID string, attemptCount int, httpStatus int) error {
	const query = `
		UPDATE webhook_deliveries
		SET status = $2,
		    attempt_count = $3,
		    last_http_status = $4,
		    last_error = NULL,
		    next_retry_at = NULL,
		    updated_at = NOW()
		WHERE id = $1
	`
	if _, err := r.pool.Exec(ctx, query, deliveryID, domain.WebhookStatusSuccess, attemptCount, httpStatus); err != nil {
		return fmt.Errorf("mark delivery success: %w", err)
	}
	return nil
}

func (r *WebhookRepository) MarkDeliveryRetrying(
	ctx context.Context,
	deliveryID string,
	attemptCount int,
	httpStatus *int,
	errMsg string,
	nextRetryAt time.Time,
) error {
	const query = `
		UPDATE webhook_deliveries
		SET status = $2,
		    attempt_count = $3,
		    last_http_status = $4,
		    last_error = $5,
		    next_retry_at = $6,
		    updated_at = NOW()
		WHERE id = $1
	`
	if _, err := r.pool.Exec(ctx, query, deliveryID, domain.WebhookStatusRetrying, attemptCount, httpStatus, errMsg, nextRetryAt); err != nil {
		return fmt.Errorf("mark delivery retrying: %w", err)
	}
	return nil
}

func (r *WebhookRepository) MarkDeliveryDeadLetter(
	ctx context.Context,
	deliveryID string,
	attemptCount int,
	httpStatus *int,
	errMsg string,
) error {
	const query = `
		UPDATE webhook_deliveries
		SET status = $2,
		    attempt_count = $3,
		    last_http_status = $4,
		    last_error = $5,
		    next_retry_at = NULL,
		    updated_at = NOW()
		WHERE id = $1
	`
	if _, err := r.pool.Exec(ctx, query, deliveryID, domain.WebhookStatusDeadLetter, attemptCount, httpStatus, errMsg); err != nil {
		return fmt.Errorf("mark delivery dead letter: %w", err)
	}
	return nil
}

func (r *WebhookRepository) ResetDeliveryForReplay(ctx context.Context, deliveryID string, maxAttempts int) (*domain.WebhookDelivery, error) {
	const updateQuery = `
		UPDATE webhook_deliveries
		SET status = 'PENDING',
		    attempt_count = 0,
		    max_attempts = $2,
		    last_http_status = NULL,
		    last_error = NULL,
		    next_retry_at = NULL,
		    updated_at = NOW()
		WHERE id = $1 AND status = 'DEAD_LETTER'
		RETURNING id
	`
	var updatedID string
	err := r.pool.QueryRow(ctx, updateQuery, deliveryID, maxAttempts).Scan(&updatedID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// Check whether the delivery does not exist or is in a non-replayable status
			existing, findErr := r.FindDeliveryWithEndpoint(ctx, deliveryID)
			if findErr != nil {
				return nil, findErr
			}
			if existing.Status != domain.WebhookStatusDeadLetter {
				return nil, domain.ErrDeliveryNotReplayable
			}
			return nil, domain.ErrDeliveryNotReplayable
		}
		return nil, fmt.Errorf("reset delivery for replay: %w", err)
	}

	return r.FindDeliveryWithEndpoint(ctx, deliveryID)
}
