package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// Only internal, constant aliases and JSON keys may be passed here.
func screeningField(db *gorm.DB, alias, key string) string {
	metadata := alias + ".metadata"
	if db.Dialector.Name() == "sqlite" {
		return "json_extract(CASE WHEN json_valid(" + metadata + ") THEN " + metadata + " ELSE '{}' END, '$.support_screening." + key + "')"
	}
	return metadata + "->'support_screening'->>'" + key + "'"
}

func applyScreeningFilter(query *gorm.DB, alias, filter string) *gorm.DB {
	action := screeningField(query, "screened", "action")
	resolution := screeningField(query, "screened", "resolution")
	base := "EXISTS (SELECT 1 FROM support_messages screened WHERE screened.workspace_id = " + alias + ".workspace_id AND screened.conversation_id = " + alias + ".id AND screened.deleted_at IS NULL AND NOT screened.is_internal AND screened.sender_type = 'customer' AND "
	switch filter {
	case model.ScreeningReview, model.ScreeningSuppress:
		return query.Where(base+action+" = ? AND "+resolution+" IS NULL)", filter)
	case "reviewed":
		return query.Where(base + action + " IN ('review','suppress') AND " + resolution + " IS NOT NULL)")
	default:
		return query.Where("1 = 0")
	}
}

// RecordScreeningReview marks an explicit selection of held messages under
// the conversation lock. A concurrent arrival cannot be included by accident.
// The original action remains immutable so retries never replay old work.
func (r *SupportConversationRepository) RecordScreeningReview(ctx context.Context, workspaceID, conversationID, userID, memberID, role string, ids []string, resolution string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := LockSupportRouting(tx, workspaceID); err != nil {
			return err
		}
		visible := tx.Model(&model.SupportConversation{}).
			Where("workspace_id = ? AND id = ? AND merged_into_id IS NULL AND anonymized_at IS NULL", workspaceID, conversationID)
		visible = r.WithTx(tx).applyMailboxAccess(visible, "support_conversations", memberID, role)
		var c model.SupportConversation
		if err := visible.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Take(&c).Error; err != nil {
			return err
		}
		var messages []model.SupportMessage
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "metadata").
			Where("workspace_id = ? AND conversation_id = ? AND sender_type = 'customer' AND NOT is_internal AND id IN ?", workspaceID, conversationID, ids).
			Order("id").Find(&messages).Error
		if err != nil {
			return err
		}
		if len(messages) != len(ids) {
			return gorm.ErrRecordNotFound
		}
		now := time.Now().UTC()
		for i := range messages {
			msg := &messages[i]
			d := msg.ScreeningDecision()
			if !msg.StopsAutomation() || d.Reason == "invalid_decision" {
				return gorm.ErrRecordNotFound
			}
			if d.Resolution != "" {
				if d.Resolution == resolution {
					continue
				}
				return gorm.ErrRecordNotFound
			}
			d.Resolution, d.ReviewedAt, d.ReviewedBy = resolution, &now, userID
			if err := msg.SetScreeningDecision(d); err != nil {
				return err
			}
			if err := tx.Model(msg).Where("workspace_id = ? AND conversation_id = ?", workspaceID, conversationID).UpdateColumn("metadata", msg.Metadata).Error; err != nil {
				return fmt.Errorf("save screening review: %w", err)
			}
		}
		return nil
	})
}

// SupportScreeningCount groups saved decisions without returning customer data.
type SupportScreeningCount struct {
	Channel    string `json:"channel"`
	Action     string `json:"action"`
	Reason     string `json:"reason"`
	Resolution string `json:"resolution,omitempty"`
	Count      int64  `json:"count"`
}

// ScreeningCounts applies the same mailbox visibility as the conversation list.
func (r *SupportConversationRepository) ScreeningCounts(ctx context.Context, workspaceID, memberID, role string, since time.Time) ([]SupportScreeningCount, error) {
	rows := []SupportScreeningCount{}
	q := r.db.WithContext(ctx).Table("support_conversations AS c").
		Joins("JOIN support_messages m ON m.workspace_id = c.workspace_id AND m.conversation_id = c.id").
		Where("c.workspace_id = ? AND c.merged_into_id IS NULL AND c.anonymized_at IS NULL AND m.deleted_at IS NULL AND NOT m.is_internal AND m.sender_type = 'customer' AND m.created_at >= ?", workspaceID, since)
	q = r.applyMailboxAccess(q, "c", memberID, role)
	action, reason, resolution := screeningField(q, "m", "action"), screeningField(q, "m", "reason"), screeningField(q, "m", "resolution")
	err := q.Select("COALESCE(m.via_channel,c.channel) AS channel, " + action + " AS action, " + reason + " AS reason, COALESCE(" + resolution + ",'') AS resolution, count(*) AS count").
		Where(action + " IS NOT NULL").Group("1,2,3,4").Order("1,2,3,4").Scan(&rows).Error
	return rows, err
}
