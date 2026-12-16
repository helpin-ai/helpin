package repository

import (
	"context"
	"slices"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// Apply the same mailbox predicate as the inbox before selecting a subject,
// message count, or date. Only include public messages that still exist.
func (r *SupportConversationRepository) ContactEmailLogs(ctx context.Context, ws, contact, address, conversation, member, role string) ([]model.SupportEmailLog, error) {
	q := r.db.WithContext(ctx).Table("support_email_logs AS l").
		Joins("JOIN support_conversations c ON c.workspace_id=l.workspace_id AND c.id=l.conversation_id").
		Where("l.workspace_id=? AND c.anonymized_at IS NULL AND c.merged_into_id IS NULL AND l.direction IN ?", ws, []string{"inbound", "outbound"})
	q = r.applyMailboxAccess(q, "c", member, role)
	if conversation != "" {
		q = q.Where("c.id=?", conversation)
	}
	if r.db.Dialector.Name() == "postgres" {
		q = q.Where(`(c.crm_contact_id=? OR lower(trim(l.from_email))=? OR lower(trim(l.to_email))=? OR EXISTS (SELECT 1 FROM unnest(l.cc_emails) a WHERE lower(trim(a))=?))`, contact, address, address, address).
			Where(`cardinality(l.message_ids)>0 AND NOT EXISTS (
   SELECT 1 FROM unnest(l.message_ids) m(id) WHERE NOT EXISTS (
    SELECT 1 FROM support_messages sm WHERE sm.workspace_id=l.workspace_id AND sm.conversation_id=l.conversation_id
    AND sm.id::text=m.id::text AND sm.is_internal=false AND sm.deleted_at IS NULL))`)
	}
	// The list needs a preview, never the raw provider payload or Bcc list.
	fields := "l.id,l.workspace_id,l.conversation_id,l.message_ids,l.from_email,l.from_display_name,l.to_email,l.cc_emails,l.direction,l.subject,l.rfc_message_id,l.status,l.created_at"
	if conversation == "" {
		fields += ",substr(l.stripped_text,1,300) AS stripped_text,substr(l.email_visible_text,1,300) AS email_visible_text"
	} else {
		fields += ",l.stripped_text,l.email_visible_text,l.html_body"
	}
	var logs []model.SupportEmailLog
	err := q.Select(fields).Order("l.created_at ASC,l.id ASC").Find(&logs).Error
	if err != nil || r.db.Dialector.Name() == "postgres" || len(logs) == 0 {
		return logs, err
	}
	// SQLite has no unnest for the text array storage used by Postgres.
	var ids []string
	for _, l := range logs {
		ids = append(ids, l.MessageIDs...)
	}
	var messages []model.SupportMessage
	if err = r.db.WithContext(ctx).Select("id,conversation_id").Where("workspace_id=? AND id IN ? AND is_internal=false", ws, ids).Find(&messages).Error; err != nil {
		return nil, err
	}
	public := map[string]string{}
	for _, msg := range messages {
		public[msg.ID] = msg.ConversationID
	}
	return slices.DeleteFunc(logs, func(l model.SupportEmailLog) bool {
		return len(l.MessageIDs) == 0 || slices.ContainsFunc(l.MessageIDs, func(id string) bool { return public[id] != l.ConversationID })
	}), nil
}
