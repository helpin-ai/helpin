package repository

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// EmailScope groups workspaces sharing a customer. Standalone workspaces have
// their own scope. Membership is resolved from the database, never the request.
type EmailScope struct {
	Key        string
	Workspaces []string
}

// SupportEmailScope serializes dispatch, live receipts and manual restoration
// across replicas. Acquire after the workspace routing lock, never before it.
func SupportEmailScope(db *gorm.DB, ws string, lock bool) (EmailScope, error) {
	var w model.Workspace
	if err := db.Select("id,organization_id").Where("id=?", ws).Take(&w).Error; err != nil {
		return EmailScope{}, err
	}
	scope := EmailScope{Key: "workspace:" + ws, Workspaces: []string{ws}}
	if w.OrganizationID != nil && *w.OrganizationID != "" {
		scope.Key = "organization:" + *w.OrganizationID
		scope.Workspaces = nil
		if err := db.Model(&model.Workspace{}).Where("organization_id=?", *w.OrganizationID).Pluck("id", &scope.Workspaces).Error; err != nil {
			return scope, err
		}
	}
	if lock && db.Dialector.Name() == "postgres" {
		if err := db.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", "support-email:"+scope.Key).Error; err != nil {
			return scope, err
		}
	}
	return scope, nil
}

// Latest returns an empty state for a customer with no previous incident.
func (s EmailScope) Latest(db *gorm.DB) (model.SupportEmailHealthChange, error) {
	var last model.SupportEmailHealthChange
	err := db.Where("scope=?", s.Key).Order("created_at DESC, id DESC").Limit(1).Find(&last).Error
	return last, err
}

// Outbound returns accepted envelopes only. A retry rejected by Postmark
// has no log and must never increase the denominator.
func (s EmailScope) Outbound(db *gorm.DB, since time.Time) *gorm.DB {
	return db.Model(&model.SupportEmailLog{}).Where("workspace_id IN ? AND direction='outbound' AND postmark_message_id IS NOT NULL AND created_at > ?", s.Workspaces, since)
}

// HardBounces returns deduplicated permanent recipient failures only.
func (s EmailScope) HardBounces(db *gorm.DB, since time.Time) *gorm.DB {
	return db.Model(&model.SupportDeliveryEvent{}).Where("workspace_id IN ? AND kind='bounce' AND reason='hard_bounce' AND address<>'' AND occurred_at > ?", s.Workspaces, since)
}

// ActiveEmailPauses excludes superseded incidents even after a later pause.
func ActiveEmailPauses(db *gorm.DB) *gorm.DB {
	return db.Model(&model.SupportEmailHealthChange{}).Where("status='paused' AND NOT EXISTS (SELECT 1 FROM support_email_health_changes newer WHERE newer.scope=support_email_health_changes.scope AND newer.created_at>support_email_health_changes.created_at)")
}

// LockEmailIncident resolves the current organization even if the workspace
// where the incident originated has since been deleted.
func LockEmailIncident(db *gorm.DB, id string) (EmailScope, model.SupportEmailHealthChange, error) {
	var change model.SupportEmailHealthChange
	if err := db.Where("id=?", id).Take(&change).Error; err != nil {
		return EmailScope{}, change, err
	}
	if db.Dialector.Name() == "postgres" {
		if err := db.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", "support-email:"+change.Scope).Error; err != nil {
			return EmailScope{}, change, err
		}
	}
	scope := EmailScope{Key: change.Scope}
	latest, err := scope.Latest(db)
	if err != nil {
		return scope, change, err
	}
	if latest.ID != id || latest.Status != "paused" {
		return scope, change, errors.New("pause no longer current")
	}
	return scope, change, nil
}

// EmailBounceRow is scoped to an accessible, non-anonymized conversation.
type EmailBounceRow struct {
	ID             string                `json:"id"`
	ConversationID string                `json:"conversation_id"`
	Address        string                `json:"address"`
	Reason         string                `json:"reason"`
	OccurredAt     time.Time             `json:"occurred_at"`
	BCC            model.DocsStringArray `gorm:"column:bcc_emails" json:"-"`
}

// RecentEmailBounces uses the inbox's mailbox rules. The service removes
// private envelope recipients before returning any rows.
func (r *SupportConversationRepository) RecentEmailBounces(ctx context.Context, ws, member, role string, since time.Time, offset int) ([]EmailBounceRow, error) {
	var rows []EmailBounceRow
	id := "CAST(l.id AS text)"
	if r.db.Dialector.Name() == "postgres" {
		id = "l.id::text"
	}
	q := r.db.WithContext(ctx).Table("support_delivery_events e").Select("e.id,l.conversation_id,e.address,e.reason,e.occurred_at,l.bcc_emails").
		Joins("JOIN support_email_logs l ON "+id+"=e.log_id AND l.workspace_id=e.workspace_id AND l.direction='outbound'").
		Joins("JOIN support_conversations c ON c.id=l.conversation_id AND c.workspace_id=l.workspace_id").
		Where("e.workspace_id=? AND e.kind='bounce' AND e.reason IN ('hard_bounce','soft_bounce') AND e.occurred_at>? AND c.anonymized_at IS NULL AND e.address<>''", ws, since)
	err := r.applyMailboxAccess(q, "c", member, role).Order("e.occurred_at DESC,e.id DESC").Offset(offset).Limit(51).Scan(&rows).Error
	return rows, err
}

// EmailHealthWorkspaces also finds customers whose rate was initially below
// the warning threshold. Older successful sends can expire before the bounces.
func EmailHealthWorkspaces(db *gorm.DB, since time.Time) ([]string, error) {
	var ids []string
	err := db.Raw(`
 SELECT DISTINCT e.workspace_id FROM support_delivery_events e
 JOIN workspaces w ON w.id=e.workspace_id
 WHERE e.kind='bounce' AND e.reason='hard_bounce' AND e.occurred_at>?
 UNION
 SELECT h.workspace_id FROM support_email_health_changes h
 JOIN workspaces w ON w.id=h.workspace_id
 WHERE h.status='warning' AND NOT EXISTS (
   SELECT 1 FROM support_email_health_changes newer
   WHERE newer.scope=h.scope AND newer.created_at>h.created_at
 )`, since).Scan(&ids).Error
	return ids, err
}

// AcceptedRecipientCount counts each accepted envelope once per recipient.
// PostgreSQL arrays avoid loading a customer's entire day of email into memory.
func (s EmailScope) AcceptedRecipientCount(db *gorm.DB, since time.Time) (int64, error) {
	var total int64
	if db.Dialector.Name() == "postgres" {
		err := s.Outbound(db, since).Select("COALESCE(SUM(1 + COALESCE(cardinality(cc_emails),0) + COALESCE(cardinality(bcc_emails),0)),0)").Scan(&total).Error
		return total, err
	}
	var logs []model.SupportEmailLog
	if err := s.Outbound(db, since).Select("cc_emails,bcc_emails").Find(&logs).Error; err != nil {
		return 0, err
	}
	for _, l := range logs {
		total += int64(1 + len(l.CCEmails) + len(l.BCCEmails))
	}
	return total, nil
}

// BounceCounts counts a spike by receipt time and the daily rate by the
// accepted envelope's send time to avoid mixing different cohorts.
func (s EmailScope) BounceCounts(db *gorm.DB, since, burstSince time.Time) (int64, int64, error) {
	var bounced, burst int64
	if err := s.HardBounces(db, burstSince).Count(&burst).Error; err != nil {
		return 0, 0, err
	}
	err := s.HardBounces(db, since).Where(`EXISTS (
 SELECT 1 FROM support_email_logs l
 WHERE CAST(l.id AS text)=support_delivery_events.log_id
 AND l.workspace_id=support_delivery_events.workspace_id
 AND l.direction='outbound' AND l.postmark_message_id IS NOT NULL AND l.created_at>?
 )`, since).Count(&bounced).Error
	return bounced, burst, err
}
