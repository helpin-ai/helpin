package service

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

// The provider uses Email on bounces and Recipient on deliveries. Never apply
// an ambiguous failure to the primary contact of a multi-recipient envelope.
type deliveryReceipt struct {
	RecordType                                                             string
	MessageID, MessageStream, Recipient, Email, Type, Description, Details string
	ReceivedAt, DeliveredAt, BouncedAt                                     string
	ID, ServerID                                                           json.Number
	Inactive, CanActivate                                                  bool
}

func (s *EmailFallbackService) ProcessOpenEvent(ctx context.Context, p model.PostmarkOpenPayload, raw string) error {
	return s.receiveDelivery(ctx, "open", p, raw)
}
func (s *EmailFallbackService) ProcessDeliveryEvent(ctx context.Context, p model.PostmarkDeliveryPayload, raw string) error {
	return s.receiveDelivery(ctx, "delivery", p, raw)
}
func (s *EmailFallbackService) ProcessBounceEvent(ctx context.Context, p model.PostmarkBouncePayload, raw string) error {
	return s.receiveDelivery(ctx, "bounce", p, raw)
}
func (s *EmailFallbackService) ProcessSpamComplaintEvent(ctx context.Context, p model.PostmarkSpamComplaintPayload, raw string) error {
	return s.receiveDelivery(ctx, "spam_complaint", p, raw)
}

func (s *EmailFallbackService) receiveDelivery(ctx context.Context, kind string, payload any, raw string) error {
	if s == nil || s.emailLogRepo == nil {
		return nil
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	var p deliveryReceipt
	if err = json.Unmarshal(b, &p); err != nil {
		return err
	}
	if strings.TrimSpace(raw) == "" {
		raw = string(b)
	}
	p.MessageID = strings.TrimSpace(p.MessageID)
	at := parsePostmarkTimestamp(p.BouncedAt)
	if kind == "open" {
		at = parsePostmarkTimestamp(p.ReceivedAt)
	}
	if kind == "delivery" {
		at = parsePostmarkTimestamp(p.DeliveredAt)
	}
	var log *model.SupportEmailLog
	if p.MessageID != "" {
		log, err = s.emailLogRepo.GetByPostmarkMessageID(ctx, p.MessageID)
		if err != nil {
			return err
		}
	}
	if log != nil {
		conv, err := s.findConversationByID(ctx, log.ConversationID)
		if err != nil {
			return err
		}
		if conv == nil || conv.AnonymizedAt != nil {
			return nil
		}
	}
	if err = s.recordWebhookEvent(ctx, kind, p.MessageID, p.MessageStream, raw, nil, log, at); err != nil {
		return err
	}
	if log == nil {
		return nil
	}
	return s.applyDeliveryReceipt(ctx, log, kind, p, at, false)
}

// Project previously recorded receipts only after their transport log exists. A
// crash between projecting and linking is harmless because event IDs are stable.
func (s *EmailFallbackService) reconcileDeliveryReceipts(ctx context.Context) {
	if s.webhookRepo == nil || s.emailLogRepo == nil || s.convRepo == nil {
		return
	}
	db := s.convRepo.DB().WithContext(ctx)
	var rows []model.SupportEmailWebhookEvent
	if err := db.Table("support_email_webhook_events AS w").Select("w.*").
		Joins("JOIN support_email_logs l ON l.postmark_message_id=w.postmark_message_id AND l.direction='outbound'").
		Where("w.projection_state IN ('','pending') AND w.provider='postmark' AND w.event_type IN ? AND (w.workspace_id IS NULL OR w.workspace_id=l.workspace_id) AND (w.email_log_id IS NULL OR w.email_log_id=l.id) AND (w.conversation_id IS NULL OR w.conversation_id=l.conversation_id)", []string{"delivery", "open", "bounce", "spam_complaint"}).
		Order("w.created_at").Limit(100).Find(&rows).Error; err != nil {
		s.logger.ErrorContext(ctx, "load early email receipts", "error", err)
		return
	}
	for _, r := range rows {
		var p deliveryReceipt
		if json.Unmarshal([]byte(r.RawPayload), &p) != nil || p.MessageID == "" || p.MessageID != derefString(r.PostmarkMessageID) {
			// Retain quarantined evidence without starving later receipts.
			if err := db.Model(&r).Update("projection_state", "quarantined").Error; err != nil {
				s.logger.ErrorContext(ctx, "quarantine invalid email receipt", "error", err)
			}
			continue
		}
		log, err := s.emailLogRepo.GetByPostmarkMessageID(ctx, p.MessageID)
		if err != nil || log == nil {
			continue
		}
		at := r.ReceivedAt
		if at == nil {
			at = &r.CreatedAt
		}
		if _, ok := p.address(log); !ok {
			if err := db.Model(&r).Update("projection_state", "quarantined").Error; err != nil {
				s.logger.ErrorContext(ctx, "quarantine unmatched receipt", "error", err)
			}
			continue
		}
		if err = s.applyDeliveryReceipt(ctx, log, r.EventType, p, at, r.ProjectionState == "" && r.EmailLogID != nil); err != nil {
			s.logger.WarnContext(ctx, "retry email receipt", "error", err)
			continue
		}
		if err = db.Model(&r).Updates(map[string]any{"projection_state": "done", "workspace_id": log.WorkspaceID, "conversation_id": log.ConversationID, "email_log_id": log.ID}).Error; err != nil {
			s.logger.WarnContext(ctx, "link email receipt", "error", err)
		}
	}
}

func deliveryID(parts ...string) string {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte(strings.Join(parts, "\x00"))).String()
}
func logAudience(l *model.SupportEmailLog) []string {
	a := append([]string{l.ToEmail}, l.CCEmails...)
	return normalizeSupportEmailListExcluding(append(a, l.BCCEmails...))
}
func (p deliveryReceipt) address(log *model.SupportEmailLog) (string, bool) {
	a, b := strings.TrimSpace(p.Email), strings.TrimSpace(p.Recipient)
	if a != "" && b != "" && !strings.EqualFold(a, b) {
		return "", false
	}
	if a == "" {
		a = b
	}
	envelope := logAudience(log)
	if a == "" {
		if len(envelope) == 1 {
			return envelope[0], true
		}
		// Very old logs with no envelope may retain a receipt but cannot block anyone.
		return "", len(envelope) == 0
	}
	for _, v := range envelope {
		if strings.EqualFold(a, v) {
			return v, true
		}
	}
	return "", false
}

// Use the same event identity for receipt processing and historical diagnostics.
func (p deliveryReceipt) event(l *model.SupportEmailLog, address, kind string) model.SupportDeliveryEvent {
	event := model.SupportDeliveryEvent{
		WorkspaceID: l.WorkspaceID, ConversationID: l.ConversationID, LogID: l.ID,
		Address: address, Kind: kind, Source: "postmark", ProviderID: p.MessageID,
		Stream: p.MessageStream,
	}
	event.BounceID, _ = p.ID.Int64()
	event.ServerID, _ = p.ServerID.Int64()
	switch kind {
	case "bounce":
		switch {
		case p.Type == "HardBounce":
			event.Reason = "hard_bounce"
		case p.Type == "ManuallyDeactivated":
			event.Reason = "manual"
		case bounceTypeIsPermanent(p.Type) || p.Inactive:
			event.Reason = "inactive"
		default:
			event.Reason = "soft_bounce"
		}
	case "spam_complaint":
		event.Reason = "complaint"
	}
	if kind == "bounce" {
		event.ID = deliveryID(l.WorkspaceID, l.ID, address, kind, event.Reason)
	} else {
		event.ID = deliveryID(l.WorkspaceID, l.ID, address, kind)
	}
	return event
}

func (s *EmailFallbackService) applyDeliveryReceipt(ctx context.Context, l *model.SupportEmailLog, kind string, p deliveryReceipt, at *time.Time, historical bool) error {
	if l.Direction != "outbound" || len(l.MessageIDs) == 0 {
		return nil
	}
	address, ok := p.address(l)
	if !ok {
		return nil
	} // Raw webhook is retained for operator review.
	timestamp := s.now()
	if at != nil {
		timestamp = *at
	}
	event := p.event(l, address, kind)
	event.OccurredAt = timestamp
	changed := false
	err := s.convRepo.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := repository.LockSupportRouting(tx, l.WorkspaceID); err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&model.SupportConversation{}).Where("workspace_id=? AND id=? AND anonymized_at IS NULL", l.WorkspaceID, l.ConversationID).Count(&count).Error; err != nil || count == 0 {
			return err
		}
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&event)
		if result.Error != nil || result.RowsAffected == 0 {
			return result.Error
		}
		changed = true
		if !historical && event.Reason == "hard_bounce" && address != "" {
			if err := evaluateEmailHealth(tx, l.WorkspaceID, time.Now().UTC()); err != nil {
				return err
			}
		}
		// Backfilled evidence must not change outreach eligibility or reopen
		// an old CRM restriction. Only live, previously unseen events update CRM.
		if !historical && address != "" && event.Reason != "" && event.Reason != "soft_bounce" && s.contactRepo != nil {
			reason := "hard bounce: " + p.Type
			if kind == "spam_complaint" {
				reason = "spam complaint"
			}
			// Never replace an unrelated manual or complaint restriction with
			// a recoverable hard bounce.
			contacts := tx
			if kind != "spam_complaint" {
				contacts = tx.Where("email_status <> ? OR email_status IS NULL OR lower(email_status_reason)=?", model.CRMContactEmailStatusInvalid, "hard bounce: hardbounce")
			}
			if err := repository.NewCRMContactRepository(contacts).MarkEmailInvalid(ctx, l.WorkspaceID, address, reason); err != nil {
				return err
			}
		}
		// Old clients consume a single receipt. Do not promote one recipient's
		// open to a read receipt for everyone.
		if historical || len(logAudience(l)) > 1 {
			return nil
		}
		repo := s.emailLogRepo.WithTx(tx)
		switch kind {
		case "open":
			if l.BouncedAt != nil {
				return nil
			}
			if err := repo.MarkOpened(ctx, l.ID, timestamp); err != nil {
				return err
			}
			if s.messageRepo != nil {
				return s.messageRepo.WithTx(tx).UpdateEmailReadAt(ctx, l.MessageIDs, timestamp)
			}
		case "delivery":
			return repo.MarkDelivered(ctx, l.ID, timestamp)
		case "bounce", "spam_complaint":
			status := "bounced"
			if kind == "spam_complaint" {
				status = kind
			} else if l.Status == "spam_complaint" {
				return nil
			}
			reason := strings.TrimSpace(p.Description)
			if reason == "" {
				reason = strings.TrimSpace(p.Details)
			}
			return repo.MarkBounced(ctx, l.ID, status, timestamp, reason)
		}
		return nil
	})
	if err == nil && changed {
		for _, id := range l.MessageIDs {
			s.publishMessageUpdated(l.WorkspaceID, l.ConversationID, id, "postmark:"+kind)
		}
	}
	return err
}

func safeDeliveryError(status, detail string) string {
	if status == "spam_complaint" {
		return "Spam complaint"
	}
	if status == "bounced" {
		if strings.EqualFold(strings.TrimSpace(detail), "Mailbox unavailable") {
			return "Mailbox unavailable"
		}
		return "Email bounced"
	}
	if detail != "" {
		return "Email delivery failed"
	}
	return ""
}
