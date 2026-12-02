//go:build ee

package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// ImpersonationSession is one read-only "view as user" session.
type ImpersonationSession struct {
	ID            string     `json:"id" gorm:"type:uuid;primaryKey"`
	ActorUserID   string     `json:"actor_user_id" gorm:"type:uuid;not null"`
	TargetUserID  string     `json:"target_user_id" gorm:"type:uuid;not null"`
	Reason        string     `json:"reason" gorm:"not null"`
	CodeHash      string     `json:"-" gorm:"not null;uniqueIndex"`
	CodeExpiresAt time.Time  `json:"-" gorm:"not null"`
	CodeUsedAt    *time.Time `json:"code_used_at"`
	ExpiresAt     time.Time  `json:"expires_at" gorm:"not null"`
	EndedAt       *time.Time `json:"ended_at"`
	EndedBy       *string    `json:"ended_by"`
	CreatedAt     time.Time  `json:"created_at" gorm:"autoCreateTime"`
	// ActorEmail and TargetEmail are filled in for listings; not stored.
	ActorEmail  string `json:"actor_email,omitempty" gorm:"-"`
	TargetEmail string `json:"target_email,omitempty" gorm:"-"`
}

// TableName returns the impersonation sessions table.
func (ImpersonationSession) TableName() string { return "impersonation_sessions" }

// Active reports whether the session can still be used at now.
func (s *ImpersonationSession) Active(now time.Time) bool {
	return s != nil && s.EndedAt == nil && s.ExpiresAt.After(now)
}

// ImpersonationFilter narrows the session list. Empty fields match everything.
type ImpersonationFilter struct {
	ActorUserID  string
	TargetUserID string
	ActiveAt     *time.Time
}

// CreateImpersonation stores a new session and its audit event together.
func (r *AdminRepository) CreateImpersonation(ctx context.Context, session *ImpersonationSession, audit *AdminAuditEvent) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(session).Error; err != nil {
			return fmt.Errorf("create impersonation session: %w", err)
		}
		return insertAudit(tx, audit)
	})
}

// ClaimImpersonationCode marks a one-time code used and returns its session.
// It returns nil when the code is unknown, already used, expired, or its
// session has ended. The single conditional update makes the code single-use
// even under concurrent requests.
func (r *AdminRepository) ClaimImpersonationCode(ctx context.Context, codeHash string, now time.Time) (*ImpersonationSession, error) {
	var claimed *ImpersonationSession
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&ImpersonationSession{}).
			Where("code_hash = ? AND code_used_at IS NULL AND code_expires_at > ? AND ended_at IS NULL AND expires_at > ?", codeHash, now, now).
			Update("code_used_at", now)
		if result.Error != nil {
			return fmt.Errorf("claim impersonation code: %w", result.Error)
		}
		if result.RowsAffected == 0 {
			return nil
		}
		var session ImpersonationSession
		if err := tx.Where("code_hash = ?", codeHash).First(&session).Error; err != nil {
			return fmt.Errorf("load impersonation session: %w", err)
		}
		claimed = &session
		return nil
	})
	return claimed, err
}

// GetImpersonation returns a session by ID, or nil.
func (r *AdminRepository) GetImpersonation(ctx context.Context, id string) (*ImpersonationSession, error) {
	var session ImpersonationSession
	if err := r.db.WithContext(ctx).Where("id = ?", id).First(&session).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("get impersonation session: %w", err)
	}
	return &session, nil
}

// EndImpersonation ends an active session and records the audit event. It
// reports false when the session had already ended.
func (r *AdminRepository) EndImpersonation(ctx context.Context, id, endedBy string, now time.Time, audit *AdminAuditEvent) (bool, error) {
	ended := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&ImpersonationSession{}).
			Where("id = ? AND ended_at IS NULL", id).
			Updates(map[string]any{"ended_at": now, "ended_by": endedBy})
		if result.Error != nil {
			return fmt.Errorf("end impersonation session: %w", result.Error)
		}
		if result.RowsAffected == 0 {
			return nil
		}
		ended = true
		return insertAudit(tx, audit)
	})
	return ended, err
}

// ListImpersonations returns sessions newest first, one page at a time.
func (r *AdminRepository) ListImpersonations(ctx context.Context, filter ImpersonationFilter, cursor *AdminCursor, limit int) ([]ImpersonationSession, error) {
	query := r.db.WithContext(ctx).Model(&ImpersonationSession{})
	if filter.ActorUserID != "" {
		query = query.Where("actor_user_id = ?", filter.ActorUserID)
	}
	if filter.TargetUserID != "" {
		query = query.Where("target_user_id = ?", filter.TargetUserID)
	}
	if filter.ActiveAt != nil {
		query = query.Where("ended_at IS NULL AND expires_at > ?", *filter.ActiveAt)
	}
	var sessions []ImpersonationSession
	if err := afterCursor(query, "impersonation_sessions", cursor).Order("created_at DESC, id DESC").Limit(limit).Find(&sessions).Error; err != nil {
		return nil, fmt.Errorf("list impersonation sessions: %w", err)
	}
	return sessions, nil
}

// UserEmails returns the current email of each user ID that exists.
func (r *AdminRepository) UserEmails(ctx context.Context, ids []string) (map[string]string, error) {
	emails := map[string]string{}
	if len(ids) == 0 {
		return emails, nil
	}
	var rows []struct{ ID, Email string }
	if err := r.db.WithContext(ctx).Table("users").Select("id, email").Where("id IN ?", ids).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("load user emails: %w", err)
	}
	for _, row := range rows {
		emails[row.ID] = row.Email
	}
	return emails, nil
}
