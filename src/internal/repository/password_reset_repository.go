package repository

import (
	"errors"
	"strings"
	"time"

	"github.com/Trycatch-tv/tryckers-backend/src/internal/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	ErrResetTokenInvalidOrExpired = errors.New("el enlace de recuperación es inválido, expiró o ya fue utilizado")
)

type PasswordResetRepository struct {
	DB *gorm.DB
}

func (r *PasswordResetRepository) FindUserByEmailCI(email string) (models.User, error) {
	var user models.User
	normalized := strings.ToLower(strings.TrimSpace(email))
	err := r.DB.Where("LOWER(TRIM(email)) = ?", normalized).First(&user).Error
	return user, err
}

// ReplaceActiveToken invalidates any previously unused tokens for userID and inserts the new hashed token atomically.
func (r *PasswordResetRepository) ReplaceActiveToken(userID uuid.UUID, tokenHash string, expiresAt time.Time, now time.Time) error {
	return r.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.PasswordResetToken{}).
			Where("user_id = ? AND used_at IS NULL", userID).
			Update("used_at", now).Error; err != nil {
			return err
		}

		record := models.PasswordResetToken{
			ID:        uuid.New(),
			UserID:    userID,
			TokenHash: tokenHash,
			ExpiresAt: expiresAt,
			CreatedAt: now,
		}
		return tx.Create(&record).Error
	})
}

// ConsumeTokenAndUpdatePassword atomically consumes the token, updates the user's password hash,
// sets password_changed_at to invalidate prior JWT sessions, and returns the updated user.
func (r *PasswordResetRepository) ConsumeTokenAndUpdatePassword(tokenHash string, newPasswordHash string, now time.Time) (models.User, error) {
	var updatedUser models.User

	err := r.DB.Transaction(func(tx *gorm.DB) error {
		var token models.PasswordResetToken
		if err := tx.Where("token_hash = ?", tokenHash).First(&token).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrResetTokenInvalidOrExpired
			}
			return err
		}

		if token.UsedAt != nil || !token.ExpiresAt.After(now) {
			return ErrResetTokenInvalidOrExpired
		}

		// Atomic single-use guard: only one concurrent caller can transition used_at from NULL.
		res := tx.Model(&models.PasswordResetToken{}).
			Where("id = ? AND used_at IS NULL AND expires_at > ?", token.ID, now).
			Update("used_at", now)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrResetTokenInvalidOrExpired
		}

		// Invalidate any other unused tokens for the same user as well.
		if err := tx.Model(&models.PasswordResetToken{}).
			Where("user_id = ? AND used_at IS NULL", token.UserID).
			Update("used_at", now).Error; err != nil {
			return err
		}

		userRes := tx.Model(&models.User{}).
			Where("id = ?", token.UserID).
			Updates(map[string]interface{}{
				"password":            newPasswordHash,
				"password_changed_at": now,
				"updated_at":          now,
			})
		if userRes.Error != nil {
			return userRes.Error
		}
		if userRes.RowsAffected != 1 {
			return ErrResetTokenInvalidOrExpired
		}

		return tx.First(&updatedUser, "id = ?", token.UserID).Error
	})

	if err != nil {
		return models.User{}, err
	}
	return updatedUser, nil
}
