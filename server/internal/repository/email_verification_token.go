package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm"
)

// EmailVerificationTokenRepository handles email verification token persistence.
type EmailVerificationTokenRepository struct {
	db *gorm.DB
}

func NewEmailVerificationTokenRepository(db *gorm.DB) *EmailVerificationTokenRepository {
	return &EmailVerificationTokenRepository{db: db}
}

func (r *EmailVerificationTokenRepository) Create(ctx context.Context, token *model.EmailVerificationToken) error {
	if err := r.db.WithContext(ctx).Create(token).Error; err != nil {
		return fmt.Errorf("create email verification token: %w", err)
	}
	return nil
}

func (r *EmailVerificationTokenRepository) GetByTokenHash(ctx context.Context, tokenHash string) (*model.EmailVerificationToken, error) {
	var token model.EmailVerificationToken
	err := r.db.WithContext(ctx).
		Where("token_hash = ?", tokenHash).
		First(&token).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("get email verification token: %w", err)
	}
	return &token, nil
}

// IssuedSince is called under the account lock so concurrent resends share a cooldown.
func (r *EmailVerificationTokenRepository) IssuedSince(ctx context.Context, userID string, version int64, since time.Time) (bool, error) {
	var token model.EmailVerificationToken
	result := r.db.WithContext(ctx).Select("id").
		Where("user_id = ? AND account_version = ? AND created_at > ?", userID, version, since).
		Limit(1).Find(&token)
	if result.Error != nil {
		return false, fmt.Errorf("check verification cooldown: %w", result.Error)
	}
	return result.RowsAffected > 0, nil
}

func (r *EmailVerificationTokenRepository) InvalidateAllForUser(ctx context.Context, userID string, accountVersion int64, usedAt time.Time) error {
	if err := r.db.WithContext(ctx).
		Model(&model.EmailVerificationToken{}).
		Where("user_id = ? AND used_at IS NULL", userID).
		Where("account_version = ?", accountVersion).Update("used_at", usedAt).Error; err != nil {
		return fmt.Errorf("invalidate email verification tokens: %w", err)
	}
	return nil
}

func (r *EmailVerificationTokenRepository) WithTx(ctx context.Context, fn func(txRepo *EmailVerificationTokenRepository, tx *gorm.DB) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(NewEmailVerificationTokenRepository(tx), tx)
	})
}
