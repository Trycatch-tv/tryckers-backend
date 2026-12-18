package middlewares

import (
	"net/http"
	"strings"
	"time"

	"github.com/Trycatch-tv/tryckers-backend/src/internal/utils"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// PasswordChangeLookup returns the timestamp of the user's last password change, if any.
type PasswordChangeLookup func(userID uuid.UUID) (*time.Time, error)

func AuthMiddleware(lookups ...PasswordChangeLookup) gin.HandlerFunc {
	var lookup PasswordChangeLookup
	if len(lookups) > 0 {
		lookup = lookups[0]
	}

	return func(ctx *gin.Context) {
		authHeader := ctx.GetHeader("Authorization")
		parts := strings.Split(authHeader, " ")

		if len(parts) != 2 || parts[0] != "Bearer" || strings.TrimSpace(parts[1]) == "" {
			ctx.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"error": "Authorization header must be in format 'Bearer <token>'",
			})
			return
		}

		token := parts[1]
		claims, err := utils.VerifyToken(token)
		if err != nil {
			ctx.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"error": "token invalid",
			})
			return
		}

		if tokenType, ok := claims["type"].(string); !ok || tokenType != "access" {
			ctx.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"error": "token invalid",
			})
			return
		}

		userId, okUser := claims["sub"].(string)
		role, okRole := claims["role"].(string)
		if !okUser || strings.TrimSpace(userId) == "" || !okRole || strings.TrimSpace(role) == "" {
			ctx.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"error": "token invalid",
			})
			return
		}

		if lookup != nil {
			if uid, parseErr := uuid.Parse(userId); parseErr == nil {
				if changedAt, lookupErr := lookup(uid); lookupErr == nil && changedAt != nil {
					if iatFloat, okIat := claims["iat"].(float64); !okIat || int64(iatFloat) < changedAt.Unix() {
						ctx.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
							"error": "sesión invalidada por cambio de contraseña",
						})
						return
					}
				}
			}
		}

		ctx.Set("userId", userId)
		ctx.Set("role", role)

		ctx.Next()
	}
}
