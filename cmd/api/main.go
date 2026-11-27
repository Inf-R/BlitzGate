package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	_ "github.com/Inf-R/blitzgate/docs"
	"github.com/Inf-R/blitzgate/internal/config"
	"github.com/Inf-R/blitzgate/internal/handler"
	"github.com/Inf-R/blitzgate/internal/repository/postgres"
	"github.com/Inf-R/blitzgate/internal/service"
	"github.com/Inf-R/blitzgate/pkg/jwt"
	"github.com/gin-gonic/gin"
)

// @title           BlitzGate API
// @version         1.0
// @description     High-concurrency Flash-Sale Ticketing & Reliable Webhook Delivery Engine.
// @BasePath        /
// @securityDefinitions.apikey BearerAuth
// @in              header
// @name            Authorization
// @description     Enter your JWT token as: Bearer <token>
func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("failed to load configuration", slog.Any("error", err))
		os.Exit(1)
	}

	logger := newLogger(cfg.LogLevel)
	slog.SetDefault(logger)

	if cfg.AppEnv == "production" {
		gin.SetMode(gin.ReleaseMode)
	}

	ctx := context.Background()
	pool, err := postgres.NewPool(ctx, cfg.DatabaseURL, cfg.DBMaxConns, cfg.DBMinConns)
	if err != nil {
		logger.Error("failed to connect to PostgreSQL", slog.Any("error", err))
		os.Exit(1)
	}
	defer pool.Close()

	// Repositories
	userRepo := postgres.NewUserRepository(pool)
	eventRepo := postgres.NewEventRepository(pool)
	orderRepo := postgres.NewOrderRepository(pool)
	healthChecker := postgres.NewHealthChecker(pool)

	// Utilities & Services
	jwtManager := jwt.NewManager(cfg.JWTSecret, cfg.JWTExpiresIn)
	authSvc := service.NewAuthService(userRepo, jwtManager)
	eventSvc := service.NewEventService(eventRepo)
	orderSvc := service.NewOrderService(orderRepo)

	if cfg.AppEnv != "production" {
		if err := authSvc.EnsureSeedAdmin(ctx, cfg.SeedAdminEmail, cfg.SeedAdminPassword); err != nil {
			logger.Warn("admin seed skipped or failed", slog.Any("error", err))
		}
	}

	// HTTP Router
	router := handler.NewRouter(handler.RouterDeps{
		Logger:     logger,
		JWTManager: jwtManager,
		Health:     handler.NewHealthHandler(healthChecker),
		Auth:       handler.NewAuthHandler(authSvc),
		Events:     handler.NewEventHandler(eventSvc),
		Orders:     handler.NewOrderHandler(orderSvc),
	})

	srv := &http.Server{
		Addr:              ":" + cfg.AppPort,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		logger.Info("starting BlitzGate API server",
			slog.String("port", cfg.AppPort),
			slog.String("env", cfg.AppEnv),
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http server exited unexpectedly", slog.Any("error", err))
			os.Exit(1)
		}
	}()

	// Graceful shutdown on SIGINT/SIGTERM
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	sig := <-quit
	logger.Info("shutting down server", slog.String("signal", sig.String()))

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", slog.Any("error", err))
		os.Exit(1)
	}
	logger.Info("server stopped cleanly")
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
