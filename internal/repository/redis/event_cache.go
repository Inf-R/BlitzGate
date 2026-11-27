package redis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Inf-R/blitzgate/internal/domain"
	goredis "github.com/redis/go-redis/v9"
)

const (
	eventKeyPrefix   = "blitzgate:event:"
	eventListVerKey  = "blitzgate:events:list:ver"
	eventListPrefix  = "blitzgate:events:list:"
)

type EventCache struct {
	client *goredis.Client
	ttl    time.Duration
}

func NewEventCache(client *goredis.Client, ttl time.Duration) *EventCache {
	if ttl <= 0 {
		ttl = 15 * time.Second
	}
	return &EventCache{
		client: client,
		ttl:    ttl,
	}
}

func (c *EventCache) GetEvent(ctx context.Context, id string) (*domain.Event, bool, error) {
	raw, err := c.client.Get(ctx, eventKeyPrefix+id).Bytes()
	if err != nil {
		if errors.Is(err, goredis.Nil) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("redis get event: %w", err)
	}

	var ev domain.Event
	if err := json.Unmarshal(raw, &ev); err != nil {
		return nil, false, fmt.Errorf("unmarshal cached event: %w", err)
	}
	return &ev, true, nil
}

func (c *EventCache) SetEvent(ctx context.Context, event *domain.Event) error {
	raw, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("marshal event for cache: %w", err)
	}
	if err := c.client.Set(ctx, eventKeyPrefix+event.ID, raw, c.ttl).Err(); err != nil {
		return fmt.Errorf("redis set event: %w", err)
	}
	return nil
}

func (c *EventCache) listVersion(ctx context.Context) string {
	ver, err := c.client.Get(ctx, eventListVerKey).Result()
	if err != nil {
		return "0"
	}
	return ver
}

func (c *EventCache) listKey(ver string, limit, offset int) string {
	return fmt.Sprintf("%sv%s:%d:%d", eventListPrefix, ver, limit, offset)
}

func (c *EventCache) GetEventList(ctx context.Context, limit, offset int) ([]domain.Event, bool, error) {
	key := c.listKey(c.listVersion(ctx), limit, offset)
	raw, err := c.client.Get(ctx, key).Bytes()
	if err != nil {
		if errors.Is(err, goredis.Nil) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("redis get event list: %w", err)
	}

	var events []domain.Event
	if err := json.Unmarshal(raw, &events); err != nil {
		return nil, false, fmt.Errorf("unmarshal cached event list: %w", err)
	}
	return events, true, nil
}

func (c *EventCache) SetEventList(ctx context.Context, limit, offset int, events []domain.Event) error {
	raw, err := json.Marshal(events)
	if err != nil {
		return fmt.Errorf("marshal event list for cache: %w", err)
	}
	key := c.listKey(c.listVersion(ctx), limit, offset)
	if err := c.client.Set(ctx, key, raw, c.ttl).Err(); err != nil {
		return fmt.Errorf("redis set event list: %w", err)
	}
	return nil
}

func (c *EventCache) InvalidateEvent(ctx context.Context, eventID string) error {
	if eventID != "" {
		if err := c.client.Del(ctx, eventKeyPrefix+eventID).Err(); err != nil {
			return fmt.Errorf("redis del event cache: %w", err)
		}
	}
	return c.InvalidateAllLists(ctx)
}

// InvalidateAllLists bumps a single O(1) version counter instead of scanning keys.
func (c *EventCache) InvalidateAllLists(ctx context.Context) error {
	if err := c.client.Incr(ctx, eventListVerKey).Err(); err != nil {
		return fmt.Errorf("redis incr event list version: %w", err)
	}
	return nil
}
