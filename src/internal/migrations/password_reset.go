package migrations

import (
	"fmt"

	"github.com/Trycatch-tv/tryckers-backend/src/internal/models"
	"gorm.io/gorm"
)

// EnsurePasswordResetSchema creates the password_reset_tokens table, foreign key,
// indexes, and users.password_changed_at column idempotently (WI-012).
func EnsurePasswordResetSchema(db *gorm.DB) error {
	if err := db.AutoMigrate(&models.PasswordResetToken{}); err != nil {
		return fmt.Errorf("automigrate password_reset_tokens: %w", err)
	}

	if err := db.Exec(`
		ALTER TABLE users
		ADD COLUMN IF NOT EXISTS password_changed_at TIMESTAMPTZ;
	`).Error; err != nil {
		return fmt.Errorf("add password_changed_at column to users: %w", err)
	}

	if err := db.Exec(`
		DO $$
		BEGIN
			IF NOT EXISTS (
				SELECT 1
				FROM pg_constraint
				WHERE conname = 'fk_password_reset_tokens_user'
			) THEN
				ALTER TABLE password_reset_tokens
				ADD CONSTRAINT fk_password_reset_tokens_user
				FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;
			END IF;
		END$$;
	`).Error; err != nil {
		return fmt.Errorf("add fk_password_reset_tokens_user: %w", err)
	}

	return nil
}
