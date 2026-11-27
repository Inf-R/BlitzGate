package config

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	AppEnv            string
	AppPort           string
	LogLevel          string
	DatabaseURL       string
	DBMaxConns        int32
	DBMinConns        int32
	RedisAddr         string
	RedisPassword     string
	RedisDB           int
	JWTSecret         string
	JWTExpiresIn      time.Duration
	SeedAdminEmail    string
	SeedAdminPassword string

	// Rate limiting & caching
	RateLimitAuthMax     int
	RateLimitAuthWindow  time.Duration
	RateLimitOrderMax    int
	RateLimitOrderWindow time.Duration
	EventCacheTTL        time.Duration

	// Worker & webhook delivery
	WorkerConcurrency     int
	WebhookHTTPTimeout    time.Duration
	WebhookMaxAttempts    int
	WebhookRetryBaseDelay time.Duration
}

func Load() (*Config, error) {
	// Load .env if present (safe to ignore in production containers)
	_ = godotenv.Load()

	jwtTTL, err := parseDurationEnv("JWT_EXPIRES_IN", 24*time.Hour)
	if err != nil {
		return nil, err
	}
	dbMaxConns, err := parseInt32Env("DB_MAX_CONNS", 25)
	if err != nil {
		return nil, err
	}
	dbMinConns, err := parseInt32Env("DB_MIN_CONNS", 5)
	if err != nil {
		return nil, err
	}
	redisDB, err := parseIntEnv("REDIS_DB", 0)
	if err != nil {
		return nil, err
	}

	rlAuthMax, err := parseIntEnv("RATE_LIMIT_AUTH_MAX", 20)
	if err != nil {
		return nil, err
	}
	rlAuthWin, err := parseDurationEnv("RATE_LIMIT_AUTH_WINDOW", time.Minute)
	if err != nil {
		return nil, err
	}
	rlOrderMax, err := parseIntEnv("RATE_LIMIT_ORDER_MAX", 10)
	if err != nil {
		return nil, err
	}
	rlOrderWin, err := parseDurationEnv("RATE_LIMIT_ORDER_WINDOW", time.Minute)
	if err != nil {
		return nil, err
	}
	eventCacheTTL, err := parseDurationEnv("EVENT_CACHE_TTL", 15*time.Second)
	if err != nil {
		return nil, err
	}

	workerConc, err := parseIntEnv("WORKER_CONCURRENCY", 10)
	if err != nil {
		return nil, err
	}
	webhookTimeout, err := parseDurationEnv("WEBHOOK_HTTP_TIMEOUT", 5*time.Second)
	if err != nil {
		return nil, err
	}
	webhookMaxAttempts, err := parseIntEnv("WEBHOOK_MAX_ATTEMPTS", 5)
	if err != nil {
		return nil, err
	}
	if webhookMaxAttempts < 1 {
		webhookMaxAttempts = 1
	}
	webhookRetryBase, err := parseDurationEnv("WEBHOOK_RETRY_BASE_DELAY", 5*time.Second)
	if err != nil {
		return nil, err
	}

	cfg := &Config{
		AppEnv:                getEnv("APP_ENV", "development"),
		AppPort:               getEnv("APP_PORT", "8080"),
		LogLevel:              getEnv("LOG_LEVEL", "info"),
		DatabaseURL:           os.Getenv("DATABASE_URL"),
		DBMaxConns:            dbMaxConns,
		DBMinConns:            dbMinConns,
		RedisAddr:             getEnv("REDIS_ADDR", "localhost:6379"),
		RedisPassword:         os.Getenv("REDIS_PASSWORD"),
		RedisDB:               redisDB,
		JWTSecret:             os.Getenv("JWT_SECRET"),
		JWTExpiresIn:          jwtTTL,
		SeedAdminEmail:        os.Getenv("SEED_ADMIN_EMAIL"),
		SeedAdminPassword:     os.Getenv("SEED_ADMIN_PASSWORD"),
		RateLimitAuthMax:      rlAuthMax,
		RateLimitAuthWindow:   rlAuthWin,
		RateLimitOrderMax:     rlOrderMax,
		RateLimitOrderWindow:  rlOrderWin,
		EventCacheTTL:         eventCacheTTL,
		WorkerConcurrency:     workerConc,
		WebhookHTTPTimeout:    webhookTimeout,
		WebhookMaxAttempts:    webhookMaxAttempts,
		WebhookRetryBaseDelay: webhookRetryBase,
	}

	if cfg.DatabaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}
	if len(cfg.JWTSecret) < 16 {
		return nil, fmt.Errorf("JWT_SECRET must be at least 16 characters")
	}

	return cfg, nil
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func parseInt32Env(key string, fallback int32) (int32, error) {
	v := os.Getenv(key)
	if v == "" {
		return fallback, nil
	}
	n, err := strconv.ParseInt(v, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %w", key, err)
	}
	return int32(n), nil
}

func parseIntEnv(key string, fallback int) (int, error) {
	v := os.Getenv(key)
	if v == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %w", key, err)
	}
	return n, nil
}

func parseDurationEnv(key string, fallback time.Duration) (time.Duration, error) {
	v := os.Getenv(key)
	if v == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %w", key, err)
	}
	return d, nil
}
