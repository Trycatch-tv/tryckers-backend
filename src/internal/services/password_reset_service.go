package services

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/url"
	"strings"
	"time"

	apperrors "github.com/Trycatch-tv/tryckers-backend/src/internal/errors"
	"github.com/Trycatch-tv/tryckers-backend/src/internal/models"
	"github.com/Trycatch-tv/tryckers-backend/src/internal/repository"
	"github.com/Trycatch-tv/tryckers-backend/src/internal/services/email"
	"github.com/Trycatch-tv/tryckers-backend/src/internal/utils"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	resetTokenByteLength = 32
	ForgotPasswordNotice = "Si existe una cuenta asociada a este correo, recibirás un enlace para restablecer tu contraseña."
)

type PasswordResetRepositoryInterface interface {
	FindUserByEmailCI(email string) (models.User, error)
	ReplaceActiveToken(userID uuid.UUID, tokenHash string, expiresAt time.Time, now time.Time) error
	ConsumeTokenAndUpdatePassword(tokenHash string, newPasswordHash string, now time.Time) (models.User, error)
}

type PasswordResetService struct {
	Repo         PasswordResetRepositoryInterface
	EmailSender  email.EmailSender
	AppPublicURL string
	TTLMinutes   int
	NowFunc      func() time.Time
}

func (s *PasswordResetService) now() time.Time {
	if s.NowFunc != nil {
		return s.NowFunc()
	}
	return time.Now().UTC()
}

func (s *PasswordResetService) ttlMinutes() int {
	if s.TTLMinutes <= 0 {
		return 30
	}
	return s.TTLMinutes
}

// RequestPasswordReset generates a secure single-use reset token and sends the recovery email
// if the email matches an existing user. It never leaks whether the account exists.
func (s *PasswordResetService) RequestPasswordReset(ctx context.Context, rawEmail string) error {
	normalizedEmail := strings.ToLower(strings.TrimSpace(rawEmail))
	if normalizedEmail == "" {
		return apperrors.NewBadRequest("el correo electrónico es requerido")
	}

	user, err := s.Repo.FindUserByEmailCI(normalizedEmail)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// Do not reveal account existence.
			return nil
		}
		log.Printf("[password-reset] lookup error: %v", err)
		return nil
	}

	rawToken, tokenHash, err := generateResetToken()
	if err != nil {
		log.Printf("[password-reset] failed generating token for user=%s: %v", user.ID, err)
		return nil
	}

	now := s.now()
	ttl := s.ttlMinutes()
	expiresAt := now.Add(time.Duration(ttl) * time.Minute)

	if err := s.Repo.ReplaceActiveToken(user.ID, tokenHash, expiresAt, now); err != nil {
		log.Printf("[password-reset] failed persisting token for user=%s: %v", user.ID, err)
		return nil
	}

	resetURL := s.buildResetURL(rawToken)
	msg := email.BuildPasswordResetEmail(user.Email, user.Name, resetURL, ttl)
	if s.EmailSender != nil {
		if sendErr := s.EmailSender.Send(ctx, msg); sendErr != nil {
			// Log error without leaking account existence or raw token.
			log.Printf("[password-reset] failed sending recovery email for user=%s: %v", user.ID, sendErr)
			return nil
		}
	}

	return nil
}

// ResetPassword validates and atomically consumes the reset token, updates the password using bcrypt,
// invalidates prior JWT sessions via password_changed_at, and sends a confirmation email.
func (s *PasswordResetService) ResetPassword(ctx context.Context, rawToken, newPassword string) error {
	trimmedToken := strings.TrimSpace(rawToken)
	if trimmedToken == "" {
		return apperrors.NewBadRequest(repository.ErrResetTokenInvalidOrExpired.Error())
	}

	if len(newPassword) < 6 || len(newPassword) > 128 {
		return apperrors.NewBadRequest("la contraseña debe tener entre 6 y 128 caracteres")
	}

	tokenHash := HashResetToken(trimmedToken)
	hashedPassword, err := utils.HashPassword(newPassword)
	if err != nil {
		return apperrors.NewInternalError("error al procesar la contraseña", err)
	}

	user, err := s.Repo.ConsumeTokenAndUpdatePassword(tokenHash, string(hashedPassword), s.now())
	if err != nil {
		if errors.Is(err, repository.ErrResetTokenInvalidOrExpired) {
			return apperrors.NewBadRequest(repository.ErrResetTokenInvalidOrExpired.Error())
		}
		return apperrors.NewInternalError("error al restablecer la contraseña", err)
	}

	if s.EmailSender != nil && strings.TrimSpace(user.Email) != "" {
		confirmMsg := email.BuildPasswordChangedEmail(user.Email, user.Name)
		if sendErr := s.EmailSender.Send(ctx, confirmMsg); sendErr != nil {
			// Password is already updated; log non-fatal notification failure.
			log.Printf("[password-reset] failed sending confirmation email for user=%s: %v", user.ID, sendErr)
		}
	}

	return nil
}

func (s *PasswordResetService) buildResetURL(rawToken string) string {
	base := strings.TrimRight(strings.TrimSpace(s.AppPublicURL), "/")
	if base == "" {
		base = "http://localhost:4200"
	}
	return fmt.Sprintf("%s/auth/reset-password?token=%s", base, url.QueryEscape(rawToken))
}

func generateResetToken() (rawToken string, tokenHash string, err error) {
	buf := make([]byte, resetTokenByteLength)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	rawToken = base64.RawURLEncoding.EncodeToString(buf)
	tokenHash = HashResetToken(rawToken)
	return rawToken, tokenHash, nil
}

func HashResetToken(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(sum[:])
}
