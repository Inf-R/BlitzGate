package main

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/Inf-R/blitzgate/internal/config"
	"github.com/Inf-R/blitzgate/internal/repository/postgres"
	redisrepo "github.com/Inf-R/blitzgate/internal/repository/redis"
	"github.com/Inf-R/blitzgate/internal/worker"
	"github.com/hibiken/asynq"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("failed to load configuration", slog.Any("error", err))
		os.Exit(1)
	}

	logger := newLogger(cfg.LogLevel)
	slog.SetDefault(logger)

	ctx := context.Background()
	pool, err := postgres.NewPool(ctx, cfg.DatabaseURL, cfg.DBMaxConns, cfg.DBMinConns)
	if err != nil {
		logger.Error("worker failed to connect to PostgreSQL", slog.Any("error", err))
		os.Exit(1)
	}
	defer pool.Close()

	webhookRepo := postgres.NewWebhookRepository(pool)
	processor := worker.NewWebhookProcessor(
		webhookRepo,
		cfg.WebhookHTTPTimeout,
		cfg.WebhookRetryBaseDelay,
		logger,
	)

	srv := asynq.NewServer(
		asynq.RedisClientOpt{
			Addr:     cfg.RedisAddr,
			Password: cfg.RedisPassword,
			DB:       cfg.RedisDB,
		},
		asynq.Config{
			Concurrency: cfg.WorkerConcurrency,
			Queues: map[string]int{
				redisrepo.QueueWebhooks: 10,
			},
			RetryDelayFunc: func(n int, _ error, _ *asynq.Task) time.Duration {
				return processor.RetryDelay(n)
			},
			ShutdownTimeout: 15 * time.Second,
		},
	)

	mux := asynq.NewServeMux()
	mux.HandleFunc(redisrepo.TaskTypeWebhookDeliver, processor.ProcessTask)

	logger.Info("starting BlitzGate Worker service",
		slog.Int("concurrency", cfg.WorkerConcurrency),
		slog.Duration("webhook_timeout", cfg.WebhookHTTPTimeout),
		slog.Duration("retry_base_delay", cfg.WebhookRetryBaseDelay),
		slog.String("env", cfg.AppEnv),
	)

	// Run blocks until SIGINT/SIGTERM and performs graceful shutdown automatically
	if err := srv.Run(mux); err != nil {
		logger.Error("worker server exited with error", slog.Any("error", err))
		os.Exit(1)
	}
	logger.Info("worker stopped cleanly")
}

func newLogger(levelStr string) *slog.Logger {
	var level slog.Level
	switch strings.ToLower(levelStr) {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	default:
		level = slog.LevelInfo
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
}
