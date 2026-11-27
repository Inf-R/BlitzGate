package middleware

import (
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/Inf-R/blitzgate/internal/domain"
	"github.com/Inf-R/blitzgate/pkg/response"
	"github.com/gin-gonic/gin"
)

func RateLimitByIP(limiter domain.RateLimiter, logger *slog.Logger, scope string, limit int, window time.Duration) gin.HandlerFunc {
	return rateLimit(limiter, logger, scope, limit, window, func(c *gin.Context) string {
		return "ip:" + c.ClientIP()
	})
}

func RateLimitByUser(limiter domain.RateLimiter, logger *slog.Logger, scope string, limit int, window time.Duration) gin.HandlerFunc {
	return rateLimit(limiter, logger, scope, limit, window, func(c *gin.Context) string {
		if uid := c.GetString(ContextUserIDKey); uid != "" {
			return "user:" + uid
		}
		return "ip:" + c.ClientIP()
	})
}

func rateLimit(
	limiter domain.RateLimiter,
	logger *slog.Logger,
	scope string,
	limit int,
	window time.Duration,
	keyFn func(*gin.Context) string,
) gin.HandlerFunc {
	return func(c *gin.Context) {
		if limiter == nil || limit <= 0 {
			c.Next()
			return
		}

		key := fmt.Sprintf("blitzgate:rl:%s:%s", scope, keyFn(c))
		res, err := limiter.Allow(c.Request.Context(), key, limit, window)
		if err != nil {
			// Fail open on transient Redis error so core traffic is not blocked unnecessarily
			if logger != nil {
				logger.Warn("rate limiter backend error, failing open",
					slog.String("scope", scope),
					slog.Any("error", err),
				)
			}
			c.Next()
			return
		}

		c.Header("X-RateLimit-Limit", strconv.Itoa(limit))
		c.Header("X-RateLimit-Remaining", strconv.Itoa(res.Remaining))

		if !res.Allowed {
			retrySeconds := int(math.Ceil(res.RetryAfter.Seconds()))
			if retrySeconds < 1 {
				retrySeconds = 1
			}
			c.Header("Retry-After", strconv.Itoa(retrySeconds))
			response.ErrorWithCode(
				c,
				http.StatusTooManyRequests,
				"RATE_LIMIT_EXCEEDED",
				fmt.Sprintf("too many requests; retry after %d seconds", retrySeconds),
			)
			c.Abort()
			return
		}

		c.Next()
	}
}
