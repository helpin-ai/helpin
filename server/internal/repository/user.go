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

// UserRepository handles database operations for the users table.
type UserRepository struct {
	db *gorm.DB
}

// NewUserRepository creates a new UserRepository.
func NewUserRepository(db *gorm.DB) *UserRepository {
	return &UserRepository{db: db}
}

// Create inserts a new user and returns the created user.
func (r *UserRepository) Create(ctx context.Context, email, passwordHash, fullName string) (*model.User, error) {
	user := &model.User{
		Email:        email,
		PasswordHash: passwordHash,
		FullName:     fullName,
	}
	return r.CreateUser(ctx, user)
}

// CreateUser inserts a new user row using the provided model.
func (r *UserRepository) CreateUser(ctx context.Context, user *model.User) (*model.User, error) {
	if err := r.db.WithContext(ctx).Create(user).Error; err != nil {
		return nil, fmt.Errorf("create user: %w", err)
	}
	return user, nil
}

// GetByEmail looks up a user by their email address, case-insensitively.
//
// The lookup is case-insensitive because email addresses are case-insensitive
// for routing purposes and callers normalize input to lowercase, while some
// legacy rows were stored with mixed case. A case-sensitive match would miss
// those rows and cause auth flows to mint duplicate accounts for the same
// person (see the users table's case-sensitive uniqueness gap).
//
// Results are ordered by id so that, in the (transient) event that duplicate
// case-variant rows still exist, the lookup deterministically resolves to the
// lowest-id row — the same account the merge migration keeps as the survivor.
func (r *UserRepository) GetByEmail(ctx context.Context, email string) (*model.User, error) {
	user := &model.User{}
	err := r.db.WithContext(ctx).Where("LOWER(email) = LOWER(?)", email).Order("id").First(user).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("get user by email: %w", err)
	}
	return user, nil
}

// GetByID looks up a user by their ID.
func (r *UserRepository) GetByID(ctx context.Context, id string) (*model.User, error) {
	user := &model.User{}
	err := r.db.WithContext(ctx).Where("id = ?", id).First(user).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("get user by id: %w", err)
	}
	return user, nil
}

// SyncPlatformAdmins makes the configured lists the source of truth: listed
// operators and support staff with a verified email become platform admins
// with that role, an address on both lists becomes an operator, and every
// other user loses admin access. Empty lists revoke all grants.
func (r *UserRepository) SyncPlatformAdmins(ctx context.Context, operators, support []string) (changed, revoked int64, err error) {
	operatorEmails := normalizedEmails(operators)
	isOperator := make(map[string]bool, len(operatorEmails))
	for _, email := range operatorEmails {
		isOperator[email] = true
	}
	var supportEmails []string
	for _, email := range normalizedEmails(support) {
		if !isOperator[email] {
			supportEmails = append(supportEmails, email)
		}
	}
	everyone := append(append([]string{}, operatorEmails...), supportEmails...)
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, group := range []struct {
			emails []string
			role   string
		}{{operatorEmails, model.PlatformRoleOperator}, {supportEmails, model.PlatformRoleSupport}} {
			// An empty IN list would match nothing anyway; skip the query.
			if len(group.emails) == 0 {
				continue
			}
			// Only verified addresses: an unclaimed listed address must not become
			// an admin just because someone signed up with it.
			result := tx.Model(&model.User{}).
				Where("lower(email) IN ? AND email_verified_at IS NOT NULL", group.emails).
				Where("is_platform_admin = ? OR platform_role IS NULL OR platform_role <> ?", false, group.role).
				Updates(map[string]any{"is_platform_admin": true, "platform_role": group.role})
			if result.Error != nil {
				return fmt.Errorf("grant platform %s: %w", group.role, result.Error)
			}
			changed += result.RowsAffected
		}
		grants := tx.Model(&model.User{}).Where("is_platform_admin = ? OR platform_role IS NOT NULL", true)
		if len(everyone) > 0 {
			grants = grants.Where("lower(email) NOT IN ? OR email_verified_at IS NULL", everyone)
		}
		result := grants.Updates(map[string]any{"is_platform_admin": false, "platform_role": nil})
		if result.Error != nil {
			return fmt.Errorf("revoke platform admin: %w", result.Error)
		}
		revoked = result.RowsAffected
		return nil
	})
	return changed, revoked, err
}

func normalizedEmails(emails []string) []string {
	normalized := make([]string, 0, len(emails))
	seen := make(map[string]struct{}, len(emails))
	for _, email := range emails {
		cleaned := strings.ToLower(strings.TrimSpace(email))
		if cleaned == "" {
			continue
		}
		if _, ok := seen[cleaned]; ok {
			continue
		}
		seen[cleaned] = struct{}{}
		normalized = append(normalized, cleaned)
	}
	return normalized
}

// Update modifies a user's profile fields.
func (r *UserRepository) Update(ctx context.Context, id string, fullName, avatarURL, avatarStyle, avatarSeed, avatarBackgroundMode, avatarBackgroundColor, defaultWorkspaceID *string) (*model.User, error) {
	updates := map[string]interface{}{}
	if fullName != nil {
		updates["full_name"] = *fullName
	}
	if avatarURL != nil {
		updates["avatar_url"] = *avatarURL
	}
	if avatarStyle != nil {
		updates["avatar_style"] = *avatarStyle
	}
	if avatarSeed != nil {
		updates["avatar_seed"] = *avatarSeed
	}
	if avatarBackgroundMode != nil {
		updates["avatar_background_mode"] = *avatarBackgroundMode
	}
	if avatarBackgroundColor != nil {
		updates["avatar_background_color"] = *avatarBackgroundColor
	}
	if defaultWorkspaceID != nil {
		updates["default_workspace_id"] = *defaultWorkspaceID
	}

	if err := r.db.WithContext(ctx).Model(&model.User{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return nil, fmt.Errorf("update user: %w", err)
	}

	user := &model.User{}
	if err := r.db.WithContext(ctx).Where("id = ?", id).First(user).Error; err != nil {
		return nil, fmt.Errorf("update user: %w", err)
	}
	return user, nil
}

// UpdatePassword updates a user's password hash.
func (r *UserRepository) UpdatePassword(ctx context.Context, id, passwordHash string) error {
	return r.db.WithContext(ctx).Model(&model.User{}).Where("id = ?", id).Update("password_hash", passwordHash).Error
}

func (r *UserRepository) ResetPasswordAndRevoke(ctx context.Context, id, hash string, now time.Time) error {
	return r.db.WithContext(ctx).Model(&model.User{}).Where("id = ?", id).Updates(map[string]any{"password_hash": hash, "sessions_revoked_at": now}).Error
}

// MarkEmailVerified marks a user's email as verified if it has not already
// been verified, which also lifts a pending signup verification.
func (r *UserRepository) MarkEmailVerified(ctx context.Context, id string, verifiedAt time.Time) (*model.User, error) {
	if err := r.db.WithContext(ctx).
		Model(&model.User{}).
		Where("id = ? AND email_verified_at IS NULL", id).
		Updates(map[string]any{"email_verified_at": verifiedAt, "signup_verification_pending": false}).Error; err != nil {
		return nil, fmt.Errorf("mark email verified: %w", err)
	}
	return r.GetByID(ctx, id)
}

// GetByIDForUpdate serializes identity and recovery changes within a transaction.
func (r *UserRepository) GetByIDForUpdate(ctx context.Context, id string) (*model.User, error) {
	return NewUserRepository(r.db.Clauses(clause.Locking{Strength: "UPDATE"})).GetByID(ctx, id)
}

// LinkGoogleSubject binds a verified Google identity to an independently verified account.
func (r *UserRepository) LinkGoogleSubject(ctx context.Context, id, subject string) (*model.User, error) {
	err := r.db.WithContext(ctx).Model(&model.User{}).Where("id = ?", id).
		Updates(map[string]any{"google_subject": subject, "sessions_revoked_at": time.Now().UTC()}).Error
	if err != nil {
		return nil, err
	}
	return r.GetByID(ctx, id)
}

// UpsertTwoFactor stores the current encrypted TOTP secret and recovery codes.
func (r *UserRepository) UpsertTwoFactor(ctx context.Context, id string, secretEncrypted *string, verified bool, recoveryCodesEncrypted *string) (*model.User, error) {
	updates := map[string]interface{}{
		"totp_secret_encrypted":    secretEncrypted,
		"totp_verified":            verified,
		"recovery_codes_encrypted": recoveryCodesEncrypted,
	}

	if err := r.db.WithContext(ctx).Model(&model.User{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return nil, fmt.Errorf("upsert user 2fa: %w", err)
	}
	return r.GetByID(ctx, id)
}

// UpdateRecoveryCodes replaces the encrypted recovery codes for a user.
func (r *UserRepository) UpdateRecoveryCodes(ctx context.Context, id string, recoveryCodesEncrypted *string) (*model.User, error) {
	updates := map[string]interface{}{
		"recovery_codes_encrypted": recoveryCodesEncrypted,
	}
	if err := r.db.WithContext(ctx).Model(&model.User{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return nil, fmt.Errorf("update user recovery codes: %w", err)
	}
	return r.GetByID(ctx, id)
}

// MarkTwoFactorVerified activates TOTP for the user.
func (r *UserRepository) MarkTwoFactorVerified(ctx context.Context, id string) (*model.User, error) {
	if err := r.db.WithContext(ctx).Model(&model.User{}).Where("id = ?", id).Update("totp_verified", true).Error; err != nil {
		return nil, fmt.Errorf("mark user 2fa verified: %w", err)
	}
	return r.GetByID(ctx, id)
}

// ClearTwoFactor removes all stored 2FA state from the user.
func (r *UserRepository) ClearTwoFactor(ctx context.Context, id string) (*model.User, error) {
	updates := map[string]interface{}{
		"totp_secret_encrypted":    nil,
		"totp_verified":            false,
		"recovery_codes_encrypted": nil,
	}
	if err := r.db.WithContext(ctx).Model(&model.User{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return nil, fmt.Errorf("clear user 2fa: %w", err)
	}
	return r.GetByID(ctx, id)
}

// WithTx runs fn in a transaction and passes a repository bound to that transaction.
func (r *UserRepository) WithTx(ctx context.Context, fn func(txRepo *UserRepository, tx *gorm.DB) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(NewUserRepository(tx), tx)
	})
}
