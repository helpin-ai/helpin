//go:build ee

package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/helpin-ai/helpin/server/internal/model"
)

var (
	ErrAdminProtectedUser = errors.New("this can't be done to a platform admin; suspend them or remove them from the admin list instead")
	// ErrAdminEmailTaken reports that another account already uses the address.
	ErrAdminEmailTaken = errors.New("email is already used by another account")
	// ErrAdminEmailUnchanged reports a change to the address the user already has.
	ErrAdminEmailUnchanged = errors.New("the new email matches the current one")
)

// AdminEmailChange describes one admin email change. Audit is written in the
// same transaction; its Changes are filled in here.
type AdminEmailChange struct {
	UserID       string
	NewEmail     string
	MarkVerified bool
	Now          time.Time
	Audit        *AdminAuditEvent
}

func lockedUser(tx *gorm.DB, id string) (*model.User, error) {
	var user model.User
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrAdminNotFound
	}
	return &user, err
}

func lockUnprotectedUser(tx *gorm.DB, id string) (*model.User, error) {
	user, err := lockedUser(tx, id)
	if err != nil {
		return nil, err
	}
	if user.IsPlatformAdmin {
		return nil, ErrAdminProtectedUser
	}
	return user, nil
}

// ChangeUserEmail moves a user to a new sign-in address. It clears the linked
// Google account (that identity belongs to the old address), signs the user
// out everywhere, updates the member rows that copy the address and records
// the audit event, all in one transaction. It returns the previous address.
func (r *AdminRepository) ChangeUserEmail(ctx context.Context, change AdminEmailChange) (string, *model.User, error) {
	var oldEmail string
	var updated model.User
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		user, err := lockUnprotectedUser(tx, change.UserID)
		if err != nil {
			return err
		}
		if strings.EqualFold(user.Email, change.NewEmail) {
			return ErrAdminEmailUnchanged
		}
		var taken int64
		if err := tx.Model(&model.User{}).
			Where("LOWER(email) = LOWER(?) AND id <> ?", change.NewEmail, user.ID).
			Count(&taken).Error; err != nil {
			return fmt.Errorf("check email availability: %w", err)
		}
		if taken > 0 {
			return ErrAdminEmailTaken
		}
		var verifiedAt *time.Time
		if change.MarkVerified {
			verifiedAt = &change.Now
		}
		if err := tx.Model(&model.User{}).Where("id = ?", user.ID).Updates(map[string]any{
			"email":               change.NewEmail,
			"email_verified_at":   verifiedAt,
			"google_subject":      nil,
			"sessions_revoked_at": change.Now,
		}).Error; err != nil {
			if isUniqueViolation(err) {
				return ErrAdminEmailTaken
			}
			return fmt.Errorf("update user email: %w", err)
		}
		if err := tx.Model(&model.WorkspaceMember{}).
			Where("user_id = ?", user.ID).
			Update("email", change.NewEmail).Error; err != nil {
			return fmt.Errorf("update workspace member email: %w", err)
		}
		// Links already mailed to the old address must not reopen the account.
		if err := expireAccountLinks(tx, user.ID, change.Now); err != nil {
			return err
		}
		if change.Audit != nil {
			ids, err := NewBillingRepository(tx).StripeCustomerIDsOwnedBy(ctx, user.ID)
			if err != nil {
				return fmt.Errorf("snapshot owned Stripe customers: %w", err)
			}
			change.Audit.Changes = map[string]any{
				"billing_customer_ids": ids,
				"email":                map[string]any{"from": user.Email, "to": change.NewEmail},
				"email_verified":       change.MarkVerified,
				"google_unlinked":      user.GoogleSubject != nil && *user.GoogleSubject != "",
				"sessions_revoked":     true,
			}
			if err := NewAdminRepository(tx).RecordBillingEmailAudit(ctx, change.Audit); err != nil {
				return err
			}
		}
		if err := tx.Where("id = ?", user.ID).First(&updated).Error; err != nil {
			return fmt.Errorf("reload user: %w", err)
		}
		oldEmail = user.Email
		return nil
	})
	if err != nil {
		return "", nil, err
	}
	return oldEmail, &updated, nil
}

// WithBillingEmailLock serializes reconciliation with email changes across API replicas.
func (r *AdminRepository) WithBillingEmailLock(ctx context.Context, id string, fn func(*AdminRepository, *BillingRepository, string) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		user, err := lockedUser(tx, id)
		if err != nil {
			return err
		}
		return fn(NewAdminRepository(tx), NewBillingRepository(tx), user.Email)
	})
}

// BillingEmailHistory returns only email changes and billing results in application order.
func (r *AdminRepository) BillingEmailHistory(ctx context.Context, id, changeAction, syncAction string) ([]AdminAuditEvent, error) {
	var events []AdminAuditEvent
	err := r.db.WithContext(ctx).Where("target_type = ? AND target_id = ? AND action IN ?", "user", id, []string{changeAction, syncAction}).Order("created_at ASC, id ASC").Find(&events).Error
	return events, err
}

// RevokeUserSessions signs a user out everywhere, cancels unused reset and
// verification links, and records the audit event.
func (r *AdminRepository) RevokeUserSessions(ctx context.Context, userID string, now time.Time, audit *AdminAuditEvent) error {
	return r.updateUserWithAudit(ctx, userID, map[string]any{"sessions_revoked_at": now}, &now, audit)
}

// ResetUserTwoFactor removes TOTP and recovery codes, signs the user out
// everywhere and records the audit event.
func (r *AdminRepository) ResetUserTwoFactor(ctx context.Context, userID string, now time.Time, audit *AdminAuditEvent) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := lockUnprotectedUser(tx, userID); err != nil {
			return err
		}
		return NewAdminRepository(tx).updateUserWithAudit(ctx, userID, map[string]any{
			"totp_secret_encrypted":    nil,
			"totp_verified":            false,
			"recovery_codes_encrypted": nil,
			"sessions_revoked_at":      now,
		}, &now, audit)
	})
}

// SuspendUser blocks every sign-in and token for the user, revokes their
// sessions and records the audit event.
func (r *AdminRepository) SuspendUser(ctx context.Context, userID string, now time.Time, audit *AdminAuditEvent) error {
	return r.updateUserWithAudit(ctx, userID, map[string]any{"suspended_at": now, "sessions_revoked_at": now}, &now, audit)
}

// UnsuspendUser lets the user sign in again and records the audit event.
func (r *AdminRepository) UnsuspendUser(ctx context.Context, userID string, audit *AdminAuditEvent) error {
	return r.updateUserWithAudit(ctx, userID, map[string]any{"suspended_at": nil}, nil, audit)
}

// updateUserWithAudit applies updates and the audit event together. A non-nil
// expireLinksAt also cancels the user's unused reset and verification links.
func (r *AdminRepository) updateUserWithAudit(ctx context.Context, userID string, updates map[string]any, expireLinksAt *time.Time, audit *AdminAuditEvent) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&model.User{}).Where("id = ?", userID).Updates(updates)
		if result.Error != nil {
			return fmt.Errorf("update user: %w", result.Error)
		}
		if result.RowsAffected == 0 {
			return ErrAdminNotFound
		}
		if expireLinksAt != nil {
			if err := expireAccountLinks(tx, userID, *expireLinksAt); err != nil {
				return err
			}
		}
		if audit == nil {
			return nil
		}
		return insertAudit(tx, audit)
	})
}

// expireAccountLinks marks every unused password reset and email
// verification link of the user as used.
func expireAccountLinks(tx *gorm.DB, userID string, now time.Time) error {
	for _, table := range []string{"password_reset_tokens", "email_verification_tokens"} {
		if err := tx.Table(table).Where("user_id = ? AND used_at IS NULL", userID).Update("used_at", now).Error; err != nil {
			return fmt.Errorf("expire %s: %w", table, err)
		}
	}
	return nil
}

func isUniqueViolation(err error) bool {
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "duplicate key") || strings.Contains(message, "unique constraint")
}

// RemoveUserPasskeys deletes every passkey of the user and records the audit
// event with how many were removed.
func (r *AdminRepository) RemoveUserPasskeys(ctx context.Context, userID string, audit *AdminAuditEvent) (int64, error) {
	var removed int64
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := lockUnprotectedUser(tx, userID); err != nil {
			return err
		}
		result := tx.Exec("DELETE FROM user_passkeys WHERE user_id = ?", userID)
		if result.Error != nil {
			return fmt.Errorf("remove passkeys: %w", result.Error)
		}
		removed = result.RowsAffected
		if audit == nil {
			return nil
		}
		audit.Changes = map[string]any{"passkeys_removed": removed}
		return insertAudit(tx, audit)
	})
	return removed, err
}

// RevokeAdminSessions ends every admin console session of the user issued
// before at (admin sign-out). App sessions are untouched.
func (r *AdminRepository) RevokeAdminSessions(ctx context.Context, userID string, at time.Time) error {
	if err := r.db.WithContext(ctx).Model(&model.User{}).Where("id = ?", userID).Update("admin_sessions_revoked_at", at).Error; err != nil {
		return fmt.Errorf("revoke admin sessions: %w", err)
	}
	return nil
}

// ClaimAdminTOTPStep records that the user's TOTP code for step was used. It
// reports false when that step or a later one was already used, so a code
// can't be replayed.
func (r *AdminRepository) ClaimAdminTOTPStep(ctx context.Context, userID string, step int64) (bool, error) {
	result := r.db.WithContext(ctx).Model(&model.User{}).
		Where("id = ? AND (admin_totp_last_step IS NULL OR admin_totp_last_step < ?)", userID, step).
		Update("admin_totp_last_step", step)
	if result.Error != nil {
		return false, fmt.Errorf("claim totp step: %w", result.Error)
	}
	return result.RowsAffected == 1, nil
}
