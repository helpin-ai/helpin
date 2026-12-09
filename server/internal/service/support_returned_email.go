package service

import (
	"context"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// captureReturnedEmail records the provider's copy against the authored reply.
// Only the message's own RFC ID is evidence of a copy. References identify parents.
func (s *EmailFallbackService) captureReturnedEmail(ctx context.Context, workspaceID string, route *model.SupportEmailRoute, payload model.PostmarkInboundPayload, raw string) (bool, error) {
	rfc := inboundHeaderMessageID(payload)
	id := helpinEmailLogIDFromMessageID(rfc)
	if id == "" {
		return false, nil
	}
	var matched bool
	var changed bool
	var convID, messageID string
	err := s.convRepo.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// The sender holds this lock until its outbound log commits.
		if workspaceID != "" {
			if err := repository.LockSupportRouting(tx, workspaceID); err != nil {
				return err
			}
		}
		var sent model.SupportEmailLog
		q := tx.Where("id = ? AND direction = ? AND rfc_message_id = ?", id, "outbound", rfc)
		if workspaceID != "" {
			q = q.Where("workspace_id = ?", workspaceID)
		}
		if res := q.Limit(1).Find(&sent); res.Error != nil {
			return res.Error
		}
		if sent.ID == "" || len(sent.MessageIDs) == 0 || !strings.EqualFold(inboundEmailAddress(payload), sent.FromEmail) {
			return nil
		}
		matched = true
		workspaceID, convID, messageID = sent.WorkspaceID, sent.ConversationID, sent.MessageIDs[len(sent.MessageIDs)-1]
		var conv model.SupportConversation
		if res := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "anonymized_at").Where("workspace_id = ? AND id = ?", workspaceID, convID).Limit(1).Find(&conv); res.Error != nil {
			return res.Error
		}
		if conv.ID == "" || conv.AnonymizedAt != nil {
			return nil
		}
		received := s.now()
		if t := parseInboundWebhookReceivedAt(payload); t != nil {
			received = *t
		}
		receipt := model.SupportEmailLog{
			ID:          inboundStableID("returned:" + workspaceID + ":" + rfc + ":" + payload.MessageID),
			WorkspaceID: workspaceID, ConversationID: convID, Direction: "returned", Status: "received",
			MessageIDs: model.DocsStringArray{messageID}, RFCMessageID: rfc,
			FromEmail: inboundEmailAddress(payload), ToEmail: strings.TrimSpace(payload.To), CCEmails: inboundCCEmails(payload), BCCEmails: inboundBCCEmails(payload),
			ReplyTo: payload.ReplyTo, Subject: payload.Subject, InReplyTo: normalizeRFCHeaderValue(inboundHeaderValue(payload.Headers, "In-Reply-To")),
			ReferencesHeader: inboundHeaderValue(payload.Headers, "References"), RecipientAddress: strings.TrimSpace(payload.OriginalRecipient), RawBody: raw, CreatedAt: received,
		}
		if route != nil && route.ID != "" {
			receipt.EmailRouteID = &route.ID
		}
		if payload.MessageID != "" {
			receipt.PostmarkMessageID = &payload.MessageID
		}
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&receipt)
		if result.Error != nil {
			return result.Error
		}
		changed = result.RowsAffected > 0
		if changed && receipt.PostmarkMessageID != nil && s.webhookRepo != nil {
			return tx.Model(&model.SupportEmailWebhookEvent{}).Where("event_type = 'inbound' AND postmark_message_id = ? AND (workspace_id IS NULL OR workspace_id = ?)", *receipt.PostmarkMessageID, workspaceID).
				Updates(map[string]any{"workspace_id": workspaceID, "conversation_id": convID, "email_log_id": receipt.ID}).Error
		}
		return nil
	})
	if err == nil && changed {
		s.publishMessageUpdated(workspaceID, convID, messageID, "email:returned")
	}
	return matched, err
}

// attachReturnedEmails is only called for staff transcripts. A copy is delivery
// information attached to one authored message, even for a batched send.
func attachReturnedEmails(messages []model.SupportMessage, logs []model.SupportEmailLog) {
	byMessage := make(map[string][]model.SupportReturnedEmail)
	for _, log := range logs {
		if log.Direction != "returned" || len(log.MessageIDs) != 1 {
			continue
		}
		id := log.MessageIDs[0]
		byMessage[id] = append(byMessage[id], model.SupportReturnedEmail{ReceivedAt: log.CreatedAt, From: log.FromEmail, To: log.ToEmail, CC: log.CCEmails, BCC: log.BCCEmails, MessageID: log.RFCMessageID, InReplyTo: log.InReplyTo, Recipient: log.RecipientAddress})
	}
	for i := range messages {
		messages[i].ReturnedEmails = byMessage[messages[i].ID]
	}
}
