package handler

import (
	"net/http"

	"github.com/Inf-R/blitzgate/internal/domain"
	"github.com/Inf-R/blitzgate/pkg/response"
	"github.com/gin-gonic/gin"
)

type AuthHandler struct {
	auth domain.AuthService
}

func NewAuthHandler(auth domain.AuthService) *AuthHandler {
	return &AuthHandler{auth: auth}
}

// Register godoc
// @Summary      Register a new user
// @Description  Creates a new buyer account and returns a JWT access token
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        request  body      domain.RegisterInput  true  "Registration payload"
// @Success      201      {object}  response.Envelope{data=domain.AuthResponse}
// @Failure      400      {object}  response.Envelope
// @Failure      409      {object}  response.Envelope
// @Router       /api/v1/auth/register [post]
func (h *AuthHandler) Register(c *gin.Context) {
	var input domain.RegisterInput
	if err := c.ShouldBindJSON(&input); err != nil {
		response.ErrorWithCode(c, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}

	res, err := h.auth.Register(c.Request.Context(), input)
	if err != nil {
		response.DomainError(c, err)
		return
	}

	response.Created(c, res)
}

// Login godoc
// @Summary      Authenticate user
// @Description  Validates credentials and returns a JWT access token
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        request  body      domain.LoginInput  true  "Login payload"
// @Success      200      {object}  response.Envelope{data=domain.AuthResponse}
// @Failure      400      {object}  response.Envelope
// @Failure      401      {object}  response.Envelope
// @Router       /api/v1/auth/login [post]
func (h *AuthHandler) Login(c *gin.Context) {
	var input domain.LoginInput
	if err := c.ShouldBindJSON(&input); err != nil {
		response.ErrorWithCode(c, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}

	res, err := h.auth.Login(c.Request.Context(), input)
	if err != nil {
		response.DomainError(c, err)
		return
	}

	response.OK(c, res)
}
