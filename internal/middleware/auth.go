package middleware

import (
	"net/http"
	"strings"

	"github.com/Inf-R/blitzgate/pkg/jwt"
	"github.com/Inf-R/blitzgate/pkg/response"
	"github.com/gin-gonic/gin"
)

const (
	ContextUserIDKey    = "auth_user_id"
	ContextUserEmailKey = "auth_user_email"
	ContextUserRoleKey  = "auth_user_role"
)

func Authenticate(jwtManager *jwt.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		if header == "" {
			response.ErrorWithCode(c, http.StatusUnauthorized, "UNAUTHORIZED", "missing Authorization header")
			c.Abort()
			return
		}

		parts := strings.SplitN(header, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || strings.TrimSpace(parts[1]) == "" {
			response.ErrorWithCode(c, http.StatusUnauthorized, "UNAUTHORIZED", "invalid Authorization header format")
			c.Abort()
			return
		}

		claims, err := jwtManager.Verify(strings.TrimSpace(parts[1]))
		if err != nil {
			response.ErrorWithCode(c, http.StatusUnauthorized, "INVALID_TOKEN", "invalid or expired access token")
			c.Abort()
			return
		}

		c.Set(ContextUserIDKey, claims.UserID)
		c.Set(ContextUserEmailKey, claims.Email)
		c.Set(ContextUserRoleKey, claims.Role)
		c.Next()
	}
}

func RequireRole(allowedRoles ...string) gin.HandlerFunc {
	allowed := make(map[string]struct{}, len(allowedRoles))
	for _, r := range allowedRoles {
		allowed[r] = struct{}{}
	}

	return func(c *gin.Context) {
		role := c.GetString(ContextUserRoleKey)
		if _, ok := allowed[role]; !ok {
			response.ErrorWithCode(c, http.StatusForbidden, "FORBIDDEN", "insufficient permissions")
			c.Abort()
			return
		}
		c.Next()
	}
}
