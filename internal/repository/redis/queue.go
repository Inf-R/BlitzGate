package redis

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hibiken/asynq"
)

const (
	TaskTypeWebhookDeliver = "webhook:deliver"
	QueueWebhooks          = "webhooks"
)

type WebhookDeliverPayload struct {
	DeliveryID string `json:"delivery_id"`
}

type AsynqEnqueuer struct {
	client *asynq.Client
}

func NewAsynqEnqueuer(addr, password string, db int) *AsynqEnqueuer {
	client := asynq.NewClient(asynq.RedisClientOpt{
		Addr:     addr,
		Password: password,
		DB:       db,
	})
	return &AsynqEnqueuer{client: client}
}

func (e *AsynqEnqueuer) Close() error {
	return e.client.Close()
}

func (e *AsynqEnqueuer) EnqueueWebhookDelivery(ctx context.Context, deliveryID string, maxAttempts int) error {
	body, err := json.Marshal(WebhookDeliverPayload{DeliveryID: deliveryID})
	if err != nil {
		return fmt.Errorf("marshal webhook task payload: %w", err)
	}

	// Asynq MaxRetry counts retries AFTER the initial attempt.
	maxRetry := maxAttempts - 1
	if maxRetry < 0 {
		maxRetry = 0
	}

	task := asynq.NewTask(TaskTypeWebhookDeliver, body)
	if _, err := e.client.EnqueueContext(
		ctx,
		task,
		asynq.Queue(QueueWebhooks),
		asynq.MaxRetry(maxRetry),
	); err != nil {
		return fmt.Errorf("enqueue webhook delivery task: %w", err)
	}

	return nil
}
