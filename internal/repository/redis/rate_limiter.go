package redis

import (
	"context"
	"fmt"
	"time"

	"github.com/Inf-R/blitzgate/internal/domain"
	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
)

// slidingWindowScript enforces an atomic sliding-window rate limit using a Redis Sorted Set.
// Returns {allowed (1|0), remaining, retry_after_ms}.
var slidingWindowScript = goredis.NewScript(`
local key = KEYS[1]
local now_ms = tonumber(ARGV[1])
local window_ms = tonumber(ARGV[2])
local limit = tonumber(ARGV[3])
local member = ARGV[4]

local window_start = now_ms - window_ms
redis.call('ZREMRANGEBYSCORE', key, '-inf', window_start)

local current = redis.call('ZCARD', key)
if current >= limit then
	local oldest = redis.call('ZRANGE', key, 0, 0, 'WITHSCORES')
	local retry_after_ms = window_ms
	if #oldest >= 2 then
		retry_after_ms = math.max(1, tonumber(oldest[2]) + window_ms - now_ms)
	end
	return {0, 0, retry_after_ms}
end

redis.call('ZADD', key, now_ms, member)
redis.call('PEXPIRE', key, window_ms)
return {1, limit - current - 1, 0}
`)

type SlidingWindowRateLimiter struct {
	client *goredis.Client
}

func NewSlidingWindowRateLimiter(client *goredis.Client) *SlidingWindowRateLimiter {
	return &SlidingWindowRateLimiter{client: client}
}

func (l *SlidingWindowRateLimiter) Allow(
	ctx context.Context,
	key string,
	limit int,
	window time.Duration,
) (domain.RateLimitResult, error) {
	if limit <= 0 || window <= 0 {
		return domain.RateLimitResult{Allowed: true, Remaining: limit}, nil
	}

	nowMS := time.Now().UnixMilli()
	windowMS := window.Milliseconds()
	member := fmt.Sprintf("%d:%s", nowMS, uuid.NewString())

	res, err := slidingWindowScript.Run(ctx, l.client, []string{key}, nowMS, windowMS, limit, member).Int64Slice()
	if err != nil {
		return domain.RateLimitResult{}, fmt.Errorf("run rate limit lua script: %w", err)
	}
	if len(res) != 3 {
		return domain.RateLimitResult{}, fmt.Errorf("unexpected rate limit script result length: %d", len(res))
	}

	return domain.RateLimitResult{
		Allowed:    res[0] == 1,
		Remaining:  int(res[1]),
		RetryAfter: time.Duration(res[2]) * time.Millisecond,
	}, nil
}
