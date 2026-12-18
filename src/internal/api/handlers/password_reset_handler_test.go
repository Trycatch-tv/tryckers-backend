package handlers

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Trycatch-tv/tryckers-backend/src/internal/api/middlewares"
	"github.com/Trycatch-tv/tryckers-backend/src/internal/models"
	"github.com/Trycatch-tv/tryckers-backend/src/internal/services"
	"github.com/Trycatch-tv/tryckers-backend/src/internal/services/email"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type noopResetRepo struct{}

func (noopResetRepo) FindUserByEmailCI(string) (models.User, error) {
	return models.User{}, gorm.ErrRecordNotFound
}
func (noopResetRepo) ReplaceActiveToken(uuid.UUID, string, time.Time, time.Time) error { return nil }
func (noopResetRepo) ConsumeTokenAndUpdatePassword(string, string, time.Time) (models.User, error) {
	return models.User{}, nil
}

func TestPasswordResetHandler_UniformResponseAndRateLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := &services.PasswordResetService{
		Repo:        noopResetRepo{},
		EmailSender: email.NewMockEmailSender(),
	}
	handler := &PasswordResetHandler{Service: svc}
	limiter := middlewares.NewSlidingWindowRateLimiter(2, time.Minute)

	r := gin.New()
	r.POST("/api/v1/auth/forgot-password", middlewares.RateLimitMiddleware(limiter), handler.ForgotPassword)

	// Invalid email -> 400
	badReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/forgot-password", bytes.NewBufferString(`{"email":"not-an-email"}`))
	badReq.Header.Set("Content-Type", "application/json")
	badReq.RemoteAddr = "10.0.0.1:1234"
	badRec := httptest.NewRecorder()
	r.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid email, got %d", badRec.Code)
	}

	// Second request within limit -> 200 uniform response
	okReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/forgot-password", bytes.NewBufferString(`{"email":"user@trycatch.tv"}`))
	okReq.Header.Set("Content-Type", "application/json")
	okReq.RemoteAddr = "10.0.0.1:1234"
	okRec := httptest.NewRecorder()
	r.ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid email, got %d", okRec.Code)
	}

	// Third request from same IP exceeds limiter (2/min) -> 429
	limitReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/forgot-password", bytes.NewBufferString(`{"email":"user@trycatch.tv"}`))
	limitReq.Header.Set("Content-Type", "application/json")
	limitReq.RemoteAddr = "10.0.0.1:1234"
	limitRec := httptest.NewRecorder()
	r.ServeHTTP(limitRec, limitReq)
	if limitRec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 when rate limit exceeded, got %d", limitRec.Code)
	}
}
