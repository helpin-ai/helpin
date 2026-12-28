package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// VerificationContext binds a challenge to the live conversation and latest session.
type VerificationContext struct {
	Conversation model.SupportConversation
	Session      *model.SupportWidgetSession
	Proof        model.SupportEmailVerification
}

// VerificationForConversation reads only the current session, never another
// conversation with a matching email. Callers must authorize access first.
func (r *SupportConversationRepository) VerificationForConversation(ctx context.Context, workspace, id string, lock bool) (*VerificationContext, error) {
	db := r.db.WithContext(ctx)
	q := db.Where("workspace_id = ? AND id = ? AND merged_into_id IS NULL AND anonymized_at IS NULL AND channel = 'widget'", workspace, id)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var v VerificationContext
	if err := q.Take(&v.Conversation).Error; err != nil {
		return nil, err
	}
	var session model.SupportWidgetSession
	sessions := db.Where("workspace_id = ? AND conversation_id = ?", workspace, id).Order("created_at DESC, id DESC")
	if lock {
		sessions = sessions.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := sessions.Take(&session).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return &v, nil
		}
		return nil, err
	}
	v.Session = &session
	err := db.Where("workspace_id = ? AND conversation_id = ?", workspace, id).Take(&v.Proof).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	return &v, nil
}

// ChangeVerification serializes reservations and code attempts across API replicas.
// Transactions never wait for the email provider.
func (r *SupportConversationRepository) ChangeVerification(ctx context.Context, workspace, id string, change func(*gorm.DB, *VerificationContext) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := LockSupportRouting(tx, workspace); err != nil {
			return err
		}
		v, err := r.WithTx(tx).VerificationForConversation(ctx, workspace, id, true)
		if err != nil {
			return err
		}
		if err := change(tx, v); err != nil {
			return err
		}
		if v.Proof.ConversationID != id || v.Proof.WorkspaceID != workspace {
			return gorm.ErrInvalidData
		}
		return tx.Save(&v.Proof).Error
	})
}

// ReserveVerificationSend runs under the workspace routing lock. An abandoned
// provider request still consumes its budget to avoid automatic retry storms.
func ReserveVerificationSend(tx *gorm.DB, workspace, key string, now time.Time) (bool, error) {
	db := tx.Model(&model.SupportVerificationSend{}).Where("workspace_id = ?", workspace)
	if err := db.Session(&gorm.Session{}).Where("created_at < ?", now.Add(-time.Hour)).Delete(&model.SupportVerificationSend{}).Error; err != nil {
		return false, err
	}
	var usage struct {
		Total     int
		Recipient int
		Recent    int
	}
	if err := db.Select("COUNT(*) AS total, COUNT(CASE WHEN recipient_key = ? THEN 1 END) AS recipient, COUNT(CASE WHEN recipient_key = ? AND created_at > ? THEN 1 END) AS recent", key, key, now.Add(-time.Minute)).Scan(&usage).Error; err != nil {
		return false, err
	}
	if usage.Total >= 100 || usage.Recipient >= 5 || usage.Recent > 0 {
		return false, nil
	}
	return true, tx.Create(&model.SupportVerificationSend{ID: uuid.NewString(), WorkspaceID: workspace, RecipientKey: key, CreatedAt: now}).Error
}
