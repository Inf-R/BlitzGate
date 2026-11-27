package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/Inf-R/blitzgate/internal/domain"
	redisrepo "github.com/Inf-R/blitzgate/internal/repository/redis"
	"github.com/Inf-R/blitzgate/pkg/crypto"
	"github.com/hibiken/asynq"
)

const (
	HeaderWebhookEvent      = "X-Webhook-Event"
	HeaderWebhookDeliveryID = "X-Webhook-Delivery-ID"
	HeaderWebhookTimestamp  = "X-Webhook-Timestamp"
	HeaderWebhookSignature  = "X-Webhook-Signature"

	maxRetryDelayCap = 10 * time.Minute
)

type WebhookProcessor struct {
	repo           domain.WebhookRepository
	httpClient     *http.Client
	retryBaseDelay time.Duration
	logger         *slog.Logger
}

func NewWebhookProcessor(
	repo domain.WebhookRepository,
	httpTimeout time.Duration,
	retryBaseDelay time.Duration,
	logger *slog.Logger,
) *WebhookProcessor {
	if httpTimeout <= 0 {
		httpTimeout = 5 * time.Second
	}
	if retryBaseDelay <= 0 {
		retryBaseDelay = 5 * time.Second
	}
	return &WebhookProcessor{
		repo: repo,
		httpClient: &http.Client{
			Timeout: httpTimeout,
		},
		retryBaseDelay: retryBaseDelay,
		logger:         logger,
	}
}

// RetryDelay computes exponential backoff delay: baseDelay * 2^(attempt-1), capped at 10 minutes.
func (p *WebhookProcessor) RetryDelay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	multiplier := math.Pow(2, float64(attempt-1))
	delay := time.Duration(float64(p.retryBaseDelay) * multiplier)
	if delay > maxRetryDelayCap || delay <= 0 {
		return maxRetryDelayCap
	}
	return delay
}

func (p *WebhookProcessor) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var payload redisrepo.WebhookDeliverPayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		return fmt.Errorf("%w: invalid webhook task payload: %v", asynq.SkipRetry, err)
	}

	retried, _ := asynq.GetRetryCount(ctx)
	maxRetry, ok := asynq.GetMaxRetry(ctx)
	attempt := retried + 1
	maxAttempts := 1
	if ok {
		maxAttempts = maxRetry + 1
	}

	return p.Deliver(ctx, payload.DeliveryID, attempt, maxAttempts)
}

func (p *WebhookProcessor) Deliver(ctx context.Context, deliveryID string, attempt, maxAttempts int) error {
	delivery, err := p.repo.FindDeliveryWithEndpoint(ctx, deliveryID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return fmt.Errorf("%w: delivery %s not found", asynq.SkipRetry, deliveryID)
		}
		return err
	}

	// Idempotent guard: do not re-send already succeeded deliveries
	if delivery.Status == domain.WebhookStatusSuccess {
		return nil
	}

	if maxAttempts < 1 {
		maxAttempts = delivery.MaxAttempts
		if maxAttempts < 1 {
			maxAttempts = 1
		}
	}

	timestamp := strconv.FormatInt(time.Now().UTC().Unix(), 10)
	// Sign "<timestamp>.<raw_payload>" to bind payload integrity and prevent replay attacks
	signedMessage := make([]byte, 0, len(timestamp)+1+len(delivery.Payload))
	signedMessage = append(signedMessage, timestamp...)
	signedMessage = append(signedMessage, '.')
	signedMessage = append(signedMessage, delivery.Payload...)
	signature := "sha256=" + crypto.SignHMACSHA256(signedMessage, delivery.SecretKey)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, delivery.TargetURL, bytes.NewReader(delivery.Payload))
	if err != nil {
		return p.handleFailure(ctx, delivery, attempt, maxAttempts, nil, fmt.Sprintf("build request: %v", err))
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "BlitzGate-Webhook/1.0")
	req.Header.Set(HeaderWebhookEvent, delivery.EventType)
	req.Header.Set(HeaderWebhookDeliveryID, delivery.ID)
	req.Header.Set(HeaderWebhookTimestamp, timestamp)
	req.Header.Set(HeaderWebhookSignature, signature)

	start := time.Now()
	resp, err := p.httpClient.Do(req)
	latencyMS := float64(time.Since(start).Microseconds()) / 1000.0
	if err != nil {
		return p.handleFailure(ctx, delivery, attempt, maxAttempts, nil, fmt.Sprintf("http delivery failed: %v", err))
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()

	status := resp.StatusCode
	if status >= 200 && status < 300 {
		if err := p.repo.MarkDeliverySuccess(ctx, delivery.ID, attempt, status); err != nil {
			return fmt.Errorf("persist webhook success: %w", err)
		}
		if p.logger != nil {
			p.logger.Info("webhook_delivered",
				slog.String("delivery_id", delivery.ID),
				slog.String("target_url", delivery.TargetURL),
				slog.Int("attempt", attempt),
				slog.Int("http_status", status),
				slog.Float64("latency_ms", latencyMS),
			)
		}
		return nil
	}

	return p.handleFailure(
		ctx,
		delivery,
		attempt,
		maxAttempts,
		&status,
		fmt.Sprintf("target responded with non-2xx HTTP status %d", status),
	)
}

func (p *WebhookProcessor) handleFailure(
	ctx context.Context,
	delivery *domain.WebhookDelivery,
	attempt, maxAttempts int,
	httpStatus *int,
	errMsg string,
) error {
	if attempt >= maxAttempts {
		if dbErr := p.repo.MarkDeliveryDeadLetter(ctx, delivery.ID, attempt, httpStatus, errMsg); dbErr != nil {
			return fmt.Errorf("mark delivery dead letter: %w (cause: %s)", dbErr, errMsg)
		}
		if p.logger != nil {
			p.logger.Error("webhook_dead_lettered",
				slog.String("delivery_id", delivery.ID),
				slog.String("target_url", delivery.TargetURL),
				slog.Int("attempt", attempt),
				slog.Int("max_attempts", maxAttempts),
				slog.String("reason", errMsg),
			)
		}
		return fmt.Errorf("webhook moved to dead letter after %d attempts: %s", attempt, errMsg)
	}

	delay := p.RetryDelay(attempt)
	nextRetryAt := time.Now().UTC().Add(delay)
	if dbErr := p.repo.MarkDeliveryRetrying(ctx, delivery.ID, attempt, httpStatus, errMsg, nextRetryAt); dbErr != nil {
		return fmt.Errorf("mark delivery retrying: %w (cause: %s)", dbErr, errMsg)
	}

	if p.logger != nil {
		p.logger.Warn("webhook_retry_scheduled",
			slog.String("delivery_id", delivery.ID),
			slog.String("target_url", delivery.TargetURL),
			slog.Int("attempt", attempt),
			slog.Int("max_attempts", maxAttempts),
			slog.Duration("retry_delay", delay),
			slog.String("reason", errMsg),
		)
	}
	return errors.New(errMsg)
}
