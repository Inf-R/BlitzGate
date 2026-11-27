package handler

import (
	"log/slog"
	"time"

	"github.com/Inf-R/blitzgate/internal/domain"
	"github.com/Inf-R/blitzgate/internal/middleware"
	"github.com/Inf-R/blitzgate/pkg/jwt"
	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

type RateLimitConfig struct {
	AuthMax     int
	AuthWindow  time.Duration
	OrderMax    int
	OrderWindow time.Duration
}

type RouterDeps struct {
	Logger      *slog.Logger
	JWTManager  *jwt.Manager
	RateLimiter domain.RateLimiter
	RateLimits  RateLimitConfig
	Health      *HealthHandler
	Auth        *AuthHandler
	Events      *EventHandler
	Orders      *OrderHandler
	Webhooks    *WebhookHandler
}

func NewRouter(deps RouterDeps) *gin.Engine {
	r := gin.New()
	r.Use(
		middleware.RequestID(),
		middleware.StructuredLogger(deps.Logger),
		gin.Recovery(),
	)

	r.GET("/health", deps.Health.Check)
	r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))

	v1 := r.Group("/api/v1")
	{
		authGroup := v1.Group("/auth")
		authGroup.Use(middleware.RateLimitByIP(
			deps.RateLimiter,
			deps.Logger,
			"auth",
			deps.RateLimits.AuthMax,
			deps.RateLimits.AuthWindow,
		))
		{
			authGroup.POST("/register", deps.Auth.Register)
			authGroup.POST("/login", deps.Auth.Login)
		}

		eventsGroup := v1.Group("/events")
		{
			eventsGroup.GET("", deps.Events.List)
			eventsGroup.GET("/:id", deps.Events.GetByID)
			eventsGroup.POST(
				"",
				middleware.Authenticate(deps.JWTManager),
				middleware.RequireRole(domain.RoleAdmin),
				deps.Events.Create,
			)
		}

		ordersGroup := v1.Group("/orders")
		ordersGroup.Use(middleware.Authenticate(deps.JWTManager))
		{
			ordersGroup.POST(
				"",
				middleware.RateLimitByUser(
					deps.RateLimiter,
					deps.Logger,
					"orders_create",
					deps.RateLimits.OrderMax,
					deps.RateLimits.OrderWindow,
				),
				deps.Orders.Create,
			)
			ordersGroup.GET("", deps.Orders.ListMine)
			ordersGroup.GET("/:id", deps.Orders.GetByID)
			ordersGroup.POST("/:id/pay", deps.Orders.Pay)
		}

		if deps.Webhooks != nil {
			webhooksGroup := v1.Group("/webhooks")
			webhooksGroup.Use(
				middleware.Authenticate(deps.JWTManager),
				middleware.RequireRole(domain.RoleAdmin),
			)
			{
				webhooksGroup.POST("", deps.Webhooks.RegisterEndpoint)
				webhooksGroup.GET("", deps.Webhooks.ListEndpoints)
				webhooksGroup.GET("/deliveries", deps.Webhooks.ListDeliveries)
				webhooksGroup.POST("/deliveries/:id/replay", deps.Webhooks.ReplayDelivery)
			}
		}
	}

	return r
}
