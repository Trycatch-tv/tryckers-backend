package models

import (
	"time"

	"github.com/google/uuid"
)

// PasswordResetToken stores hashed single-use password recovery tokens.
type PasswordResetToken struct {
	ID        uuid.UUID  `gorm:"type:uuid;default:uuid_generate_v4();primaryKey" json:"id"`
	UserID    uuid.UUID  `gorm:"type:uuid;not null;index:idx_password_reset_tokens_user_used" json:"user_id"`
	TokenHash string     `gorm:"size:64;not null;uniqueIndex:idx_password_reset_tokens_hash" json:"-"`
	ExpiresAt time.Time  `gorm:"not null;index:idx_password_reset_tokens_expires_at" json:"expires_at"`
	UsedAt    *time.Time `gorm:"index:idx_password_reset_tokens_user_used" json:"used_at"`
	CreatedAt time.Time  `gorm:"not null;autoCreateTime" json:"created_at"`
}

func (PasswordResetToken) TableName() string {
	return "password_reset_tokens"
}
