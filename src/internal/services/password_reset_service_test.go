package services

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Trycatch-tv/tryckers-backend/src/internal/models"
	"github.com/Trycatch-tv/tryckers-backend/src/internal/repository"
	"github.com/Trycatch-tv/tryckers-backend/src/internal/services/email"
	"github.com/Trycatch-tv/tryckers-backend/src/internal/utils"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type memResetToken struct {
	id        uuid.UUID
	userID    uuid.UUID
	tokenHash string
	expiresAt time.Time
	usedAt    *time.Time
}

type inMemoryPasswordResetRepo struct {
	mu     sync.Mutex
	users  map[uuid.UUID]models.User
	tokens []*memResetToken
}

func newInMemoryPasswordResetRepo(users ...models.User) *inMemoryPasswordResetRepo {
	m := make(map[uuid.UUID]models.User)
	for _, u := range users {
		m[u.ID] = u
	}
	return &inMemoryPasswordResetRepo{users: m}
}

func (r *inMemoryPasswordResetRepo) FindUserByEmailCI(rawEmail string) (models.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	target := strings.ToLower(strings.TrimSpace(rawEmail))
	for _, u := range r.users {
		if strings.ToLower(strings.TrimSpace(u.Email)) == target {
			return u, nil
		}
	}
	return models.User{}, gorm.ErrRecordNotFound
}

func (r *inMemoryPasswordResetRepo) ReplaceActiveToken(userID uuid.UUID, tokenHash string, expiresAt time.Time, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, t := range r.tokens {
		if t.userID == userID && t.usedAt == nil {
			used := now
			t.usedAt = &used
		}
	}
	r.tokens = append(r.tokens, &memResetToken{
		id:        uuid.New(),
		userID:    userID,
		tokenHash: tokenHash,
		expiresAt: expiresAt,
	})
	return nil
}

func (r *inMemoryPasswordResetRepo) ConsumeTokenAndUpdatePassword(tokenHash string, newPasswordHash string, now time.Time) (models.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var matched *memResetToken
	for _, t := range r.tokens {
		if t.tokenHash == tokenHash {
			matched = t
			break
		}
	}
	if matched == nil || matched.usedAt != nil || !matched.expiresAt.After(now) {
		return models.User{}, repository.ErrResetTokenInvalidOrExpired
	}
	used := now
	matched.usedAt = &used
	for _, t := range r.tokens {
		if t.userID == matched.userID && t.usedAt == nil {
			t.usedAt = &used
		}
	}
	u, ok := r.users[matched.userID]
	if !ok {
		return models.User{}, repository.ErrResetTokenInvalidOrExpired
	}
	u.Password = newPasswordHash
	changed := now
	u.PasswordChangedAt = &changed
	r.users[matched.userID] = u
	return u, nil
}

func extractTokenFromMessage(t *testing.T, msg email.EmailMessage) string {
	t.Helper()
	idx := strings.Index(msg.TextBody, "token=")
	if idx == -1 {
		t.Fatalf("expected reset token in email text body: %s", msg.TextBody)
	}
	rest := msg.TextBody[idx+len("token="):]
	end := strings.IndexAny(rest, " \r\n\"'")
	if end != -1 {
		rest = rest[:end]
	}
	decoded, err := url.QueryUnescape(rest)
	if err != nil {
		t.Fatalf("failed unescaping token: %v", err)
	}
	return decoded
}

func TestPasswordResetService_FullFlowSingleUseAndConfirmation(t *testing.T) {
	oldHash, _ := utils.HashPassword("old-secret-123")
	user := models.User{
		ID:       uuid.New(),
		Name:     "Ada Lovelace",
		Email:    "ada@trycatch.tv",
		Password: string(oldHash),
	}
	repo := newInMemoryPasswordResetRepo(user)
	mockEmail := email.NewMockEmailSender()
	now := time.Date(2026, 12, 17, 15, 0, 0, 0, time.UTC)

	svc := &PasswordResetService{
		Repo:         repo,
		EmailSender:  mockEmail,
		AppPublicURL: "https://tryckers.trycatch.tv",
		TTLMinutes:   30,
		NowFunc:      func() time.Time { return now },
	}

	if err := svc.RequestPasswordReset(context.Background(), "ADA@trycatch.tv"); err != nil {
		t.Fatalf("RequestPasswordReset failed: %v", err)
	}
	if len(mockEmail.Messages) != 1 {
		t.Fatalf("expected 1 recovery email, got %d", len(mockEmail.Messages))
	}
	rawToken := extractTokenFromMessage(t, mockEmail.Messages[0])

	// Verify only hash is stored, never raw token.
	if repo.tokens[0].tokenHash == rawToken || repo.tokens[0].tokenHash != HashResetToken(rawToken) {
		t.Fatalf("expected stored token to be SHA-256 hash")
	}

	// Reset password within TTL succeeds.
	now = now.Add(10 * time.Minute)
	if err := svc.ResetPassword(context.Background(), rawToken, "new-secure-password"); err != nil {
		t.Fatalf("ResetPassword failed: %v", err)
	}

	updated := repo.users[user.ID]
	if !utils.ComparePassword(updated.Password, "new-secure-password") {
		t.Fatalf("expected new password to match bcrypt hash")
	}
	if utils.ComparePassword(updated.Password, "old-secret-123") {
		t.Fatalf("expected old password to be rejected")
	}
	if updated.PasswordChangedAt == nil {
		t.Fatalf("expected password_changed_at to be set")
	}
	if len(mockEmail.Messages) != 2 || !strings.Contains(mockEmail.Messages[1].Subject, "actualizada") {
		t.Fatalf("expected confirmation email after reset, got %+v", mockEmail.Messages)
	}

	// Reusing the same token must fail.
	if err := svc.ResetPassword(context.Background(), rawToken, "another-password"); err == nil {
		t.Fatalf("expected token reuse to be rejected")
	}
}

func TestPasswordResetService_ExpiryPreviousInvalidationConcurrencyAndSESFailure(t *testing.T) {
	user := models.User{ID: uuid.New(), Name: "Dev", Email: "dev@trycatch.tv"}
	repo := newInMemoryPasswordResetRepo(user)
	mockEmail := email.NewMockEmailSender()
	now := time.Date(2026, 12, 17, 15, 0, 0, 0, time.UTC)

	svc := &PasswordResetService{
		Repo:         repo,
		EmailSender:  mockEmail,
		AppPublicURL: "https://tryckers.trycatch.tv",
		TTLMinutes:   30,
		NowFunc:      func() time.Time { return now },
	}

	// 1. Unknown email returns nil without sending email (anti-enumeration).
	if err := svc.RequestPasswordReset(context.Background(), "nobody@trycatch.tv"); err != nil {
		t.Fatalf("expected nil for unknown email, got: %v", err)
	}
	if len(mockEmail.Messages) != 0 {
		t.Fatalf("expected 0 emails for unknown email")
	}

	// 2. Request twice -> first token is invalidated, second works.
	_ = svc.RequestPasswordReset(context.Background(), user.Email)
	firstToken := extractTokenFromMessage(t, mockEmail.Messages[0])
	_ = svc.RequestPasswordReset(context.Background(), user.Email)
	secondToken := extractTokenFromMessage(t, mockEmail.Messages[1])

	if err := svc.ResetPassword(context.Background(), firstToken, "new-pass-123"); err == nil {
		t.Fatalf("expected first superseded token to be rejected")
	}

	// 3. Concurrency: only 1 of 5 concurrent resets with the same valid token succeeds.
	var wg sync.WaitGroup
	var successCount int
	var mu sync.Mutex
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := svc.ResetPassword(context.Background(), secondToken, "concurrent-pass"); err == nil {
				mu.Lock()
				successCount++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if successCount != 1 {
		t.Fatalf("expected exactly 1 concurrent reset success, got %d", successCount)
	}

	// 4. Expired token rejected after TTL.
	_ = svc.RequestPasswordReset(context.Background(), user.Email)
	expToken := extractTokenFromMessage(t, mockEmail.Messages[len(mockEmail.Messages)-1])
	now = now.Add(31 * time.Minute)
	if err := svc.ResetPassword(context.Background(), expToken, "late-pass-123"); err == nil {
		t.Fatalf("expected expired token to be rejected")
	}

	// 5. Temporary SES failure does not leak account info.
	mockEmail.SendErr = errors.New("ses throttled")
	if err := svc.RequestPasswordReset(context.Background(), user.Email); err != nil {
		t.Fatalf("expected controlled nil response on temporary SES failure, got: %v", err)
	}
}
