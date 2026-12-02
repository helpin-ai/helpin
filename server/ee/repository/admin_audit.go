//go:build ee

package repository

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

// AdminAuditEvent is one admin console write. Rows are append-only.
type AdminAuditEvent struct {
	ID          string         `json:"id" gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	ActorUserID string         `json:"actor_user_id" gorm:"type:uuid;not null"`
	ActorEmail  string         `json:"actor_email" gorm:"not null"`
	Action      string         `json:"action" gorm:"not null"`
	TargetType  string         `json:"target_type" gorm:"not null"`
	TargetID    string         `json:"target_id" gorm:"not null"`
	Reason      string         `json:"reason" gorm:"not null"`
	Changes     map[string]any `json:"changes" gorm:"type:jsonb;serializer:json;not null"`
	RequestID   string         `json:"request_id,omitempty" gorm:"not null;default:''"`
	IP          string         `json:"ip,omitempty" gorm:"column:ip;not null;default:''"`
	UserAgent   string         `json:"user_agent,omitempty" gorm:"not null;default:''"`
	CreatedAt   time.Time      `json:"created_at" gorm:"autoCreateTime"`
}

// TableName returns the audit table.
func (AdminAuditEvent) TableName() string { return "admin_audit_events" }

// AdminAuditFilter narrows the audit log. Empty fields match everything.
type AdminAuditFilter struct {
	ActorUserID string
	TargetType  string
	TargetID    string
	Action      string
}

// AdminCursor pages admin lists newest first by (created_at, id).
type AdminCursor struct {
	CreatedAt time.Time
	ID        string
}

// ErrAdminCursorInvalid reports a cursor the client altered or truncated.
var ErrAdminCursorInvalid = errors.New("invalid cursor")

// EncodeAdminCursor returns the opaque cursor for the row after which the
// next page starts.
func EncodeAdminCursor(createdAt time.Time, id string) string {
	raw := createdAt.UTC().Format(time.RFC3339Nano) + "|" + id
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// DecodeAdminCursor parses a cursor from EncodeAdminCursor. Empty means the
// first page.
func DecodeAdminCursor(value string) (*AdminCursor, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return nil, ErrAdminCursorInvalid
	}
	createdAt, id, ok := strings.Cut(string(raw), "|")
	if !ok || id == "" {
		return nil, ErrAdminCursorInvalid
	}
	parsed, err := time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return nil, ErrAdminCursorInvalid
	}
	return &AdminCursor{CreatedAt: parsed, ID: id}, nil
}

// afterCursor keeps rows older than the cursor. table is a fixed identifier
// from this package, never user input.
func afterCursor(query *gorm.DB, table string, cursor *AdminCursor) *gorm.DB {
	if cursor == nil {
		return query
	}
	return query.Where(
		"("+table+".created_at < ? OR ("+table+".created_at = ? AND "+table+".id < ?))",
		cursor.CreatedAt, cursor.CreatedAt, cursor.ID,
	)
}

// RecordAudit stores an audit event on its own, for admin actions whose effect
// lives outside the database (an email sent, a Stripe update).
func (r *AdminRepository) RecordAudit(ctx context.Context, event *AdminAuditEvent) error {
	return insertAudit(r.db.WithContext(ctx), event)
}

// RecordBillingEmailAudit timestamps serialized email changes and billing updates on one clock.
func (r *AdminRepository) RecordBillingEmailAudit(ctx context.Context, event *AdminAuditEvent) error {
	tx := r.db.WithContext(ctx)
	// Reconciliation replays these events across API replicas. Use the database clock after acquiring the row lock.
	if tx.Dialector.Name() == "postgres" && event.CreatedAt.IsZero() {
		if err := tx.Raw("SELECT clock_timestamp()").Scan(&event.CreatedAt).Error; err != nil {
			return err
		}
	}
	return insertAudit(tx, event)
}

func insertAudit(tx *gorm.DB, event *AdminAuditEvent) error {
	if event == nil {
		return fmt.Errorf("audit event is required")
	}
	if event.Changes == nil {
		event.Changes = map[string]any{}
	}
	if err := tx.Create(event).Error; err != nil {
		return fmt.Errorf("record admin audit event: %w", err)
	}
	return nil
}

// ListAuditEvents returns audit events newest first, one page at a time.
func (r *AdminRepository) ListAuditEvents(ctx context.Context, filter AdminAuditFilter, cursor *AdminCursor, limit int) ([]AdminAuditEvent, error) {
	query := r.db.WithContext(ctx).Model(&AdminAuditEvent{})
	if filter.ActorUserID != "" {
		query = query.Where("actor_user_id = ?", filter.ActorUserID)
	}
	if filter.TargetType != "" {
		query = query.Where("target_type = ?", filter.TargetType)
	}
	if filter.TargetID != "" {
		query = query.Where("target_id = ?", filter.TargetID)
	}
	if filter.Action != "" {
		query = query.Where("action = ?", filter.Action)
	}
	var events []AdminAuditEvent
	err := afterCursor(query, "admin_audit_events", cursor).
		Order("created_at DESC, id DESC").
		Limit(limit).
		Find(&events).Error
	if err != nil {
		return nil, fmt.Errorf("list admin audit events: %w", err)
	}
	return events, nil
}

// LatestAuditEvent returns the newest event for a target and action, or nil.
func (r *AdminRepository) LatestAuditEvent(ctx context.Context, targetType, targetID, action string) (*AdminAuditEvent, error) {
	events, err := r.ListAuditEvents(ctx, AdminAuditFilter{TargetType: targetType, TargetID: targetID, Action: action}, nil, 1)
	if err != nil || len(events) == 0 {
		return nil, err
	}
	return &events[0], nil
}
