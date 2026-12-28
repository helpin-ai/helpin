package repository

import (
	"context"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm"
)

// DeliveryEvidence is internal. Never expose the envelope or contact fields in a settings response.
type DeliveryEvidence struct {
	ID             string
	Kind           string
	Address        string
	Reason         string
	OccurredAt     time.Time
	ConversationID string
	Subject        string
	CustomerEmail  string
	ToEmail        string
	CCEmails       model.DocsStringArray
	BCCEmails      model.DocsStringArray
}

func (r *SupportConversationRepository) deliveryConversations(ctx context.Context, ws, member, role string) *gorm.DB {
	q := r.db.WithContext(ctx).Table("support_conversations c").
		Where("c.workspace_id=? AND c.anonymized_at IS NULL AND c.merged_into_id IS NULL", ws).
		Where("c.id NOT IN ("+sampleSupportTree+"SELECT id FROM samples)", ws, model.SampleEntitySupportConversation, ws)
	return r.applyMailboxAccess(q, "c", member, role)
}

// SettingsDeliveryEvents reads public envelope candidates in the requesting mailbox scope.
// A single-recipient Postmark rejection has no accepted log. Only its original
// conversation can vouch for the address. The caller also checks To/Cc and Bcc.
func (r *SupportConversationRepository) SettingsDeliveryEvents(ctx context.Context, ws, member, role string, since time.Time, includeBlocks bool) ([]DeliveryEvidence, error) {
	var rows []DeliveryEvidence
	q := r.deliveryConversations(ctx, ws, member, role).
		Select("e.id,e.kind,e.address,e.reason,e.occurred_at,c.id AS conversation_id,c.subject,c.customer_email,l.to_email,l.cc_emails,l.bcc_emails").
		Joins("JOIN support_delivery_events e ON e.workspace_id=c.workspace_id AND e.conversation_id=CAST(c.id AS text)").
		Joins("LEFT JOIN support_email_logs l ON l.workspace_id=c.workspace_id AND l.conversation_id=c.id AND CAST(l.id AS text)=e.log_id AND l.direction='outbound'").
		Where("e.address<>''")
	if includeBlocks {
		q = q.Where(`(l.id IS NOT NULL AND (e.kind='spam_complaint' OR (e.kind='bounce' AND (e.reason<>'soft_bounce' OR e.occurred_at>?))))
			OR (e.kind='inactive' AND e.source='postmark' AND COALESCE(e.log_id,'')='')`, since)
	} else {
		q = q.Where("l.id IS NOT NULL AND e.kind='bounce' AND e.reason IN ('hard_bounce','soft_bounce') AND e.occurred_at>?", since)
	}
	err := q.Scan(&rows).Error
	return rows, err
}

// Legacy delivery flags predate the event ledger. An invalid contact on its own
// never grants access to an address. Only match the public primary recipient of
// an accessible, real Support conversation.
func (r *SupportConversationRepository) LegacyDeliveryRecipients(ctx context.Context, ws, member, role string) ([]DeliveryEvidence, error) {
	var rows []DeliveryEvidence
	err := r.deliveryConversations(ctx, ws, member, role).
		Select("c.id AS conversation_id,c.subject,lower(trim(c.customer_email)) AS address").
		Where(`EXISTS (SELECT 1 FROM crm_contacts p WHERE p.workspace_id=c.workspace_id
          AND p.email_status=? AND lower(trim(p.email))=lower(trim(c.customer_email)) AND `+NotSampleDataSQL("p.id")+`)`, model.CRMContactEmailStatusInvalid).
		Order("c.updated_at DESC, c.id DESC").Scan(&rows).Error
	return rows, err
}

// SequenceOptOuts returns only workspace-wide sequence suppressions. No
// mailbox contents, enrollment tokens, or private account data are needed.
func (r *CRMOutreachRepository) SequenceOptOuts(ctx context.Context, ws string) ([]model.CRMEmailSuppression, error) {
	var rows []model.CRMEmailSuppression
	err := r.db.WithContext(ctx).Select("email,created_at").Where("workspace_id=?", ws).Find(&rows).Error
	return rows, err
}
