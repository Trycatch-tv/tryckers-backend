package handlers

import (
	"net/http"

	"github.com/Trycatch-tv/tryckers-backend/src/internal/dtos"
	"github.com/Trycatch-tv/tryckers-backend/src/internal/services"
	"github.com/gin-gonic/gin"
)

type PasswordResetHandler struct {
	Service *services.PasswordResetService
}

// ForgotPassword godoc
// @Summary      Request password reset
// @Description  Sends a temporary password recovery link if the email matches an existing account
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        request  body      dtos.ForgotPasswordRequest  true  "Account email"
// @Success      200      {object}  map[string]string           "Uniform confirmation message"
// @Failure      400      {object}  ErrorResponse               "Invalid email format"
// @Failure      429      {object}  ErrorResponse               "Too many requests"
// @Router       /auth/forgot-password [post]
func (h *PasswordResetHandler) ForgotPassword(c *gin.Context) {
	var req dtos.ForgotPasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		HandleBadRequest(c, "ingresa un correo electrónico válido")
		return
	}

	if err := h.Service.RequestPasswordReset(c.Request.Context(), req.Email); err != nil {
		HandleError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": services.ForgotPasswordNotice,
	})
}

// ResetPassword godoc
// @Summary      Reset password with temporary token
// @Description  Validates a single-use recovery token, updates the password, and invalidates prior sessions
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        request  body      dtos.ResetPasswordRequest  true  "Reset token and new password"
// @Success      200      {object}  map[string]string          "Password updated confirmation"
// @Failure      400      {object}  ErrorResponse              "Invalid, expired, or used token / invalid password"
// @Failure      429      {object}  ErrorResponse              "Too many requests"
// @Router       /auth/reset-password [post]
func (h *PasswordResetHandler) ResetPassword(c *gin.Context) {
	var req dtos.ResetPasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		HandleBadRequest(c, "el token y una contraseña válida (mínimo 6 caracteres) son requeridos")
		return
	}

	if err := h.Service.ResetPassword(c.Request.Context(), req.Token, req.Password); err != nil {
		HandleError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "Tu contraseña ha sido restablecida correctamente. Ya puedes iniciar sesión.",
	})
}
