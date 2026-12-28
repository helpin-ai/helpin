package service

import (
	"context"
	"errors"
	"os"
	"slices"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
)

type EmailAttemptRequest struct {
	Address string `json:"address"`
	Attempt string `json:"attempt"`
	Key     string `json:"idempotency_key"`
}

// A 406 rejects the submission before Postmark accepts it. Only a single
// recipient can be identified reliably. Never replay a mixed audience.
func recoverableUnsent(meta supportExplicitDeliveryMetadata, msg model.SupportMessage, c *model.SupportConversation) bool {
	if msg.EmailNotifiedAt != nil || meta.Status != "blocked" {
		return false
	}
	switch meta.Error {
	case ErrEmailRecipientBlocked.Error(), ErrEmailSendingPaused.Error(), ErrEmailThrottled.Error(), errEmailHeld.Error():
		return true
	case postmarkBlockedMessage:
		r := supportMessageEmailRecipientsFromMetadata(msg.Metadata)
		return len(r.CC)+len(r.BCC)+len(c.MergeEmailRecipients) == 0 && derefString(c.CustomerEmail) != ""
	default:
		return false
	}
}

// Only the failed copy can be selected. A never-sent message has no provider
// log and uses its original frozen envelope, including one-off exclusions.
func (s *SupportInboxService) validateRecovery(ctx context.Context, op model.SupportEmailOperation) error {
	if os.Getenv("SUPPORT_EMAIL_RECOVERY_SENDS") == "off" {
		return ErrDeliveryUnavailable
	}
	ws, id := op.WorkspaceID, op.ConversationID
	actor, edit, _, err := s.deliveryAccess(ctx, ws, false)
	if err != nil || !edit || actor.UserID != op.ActorID {
		return ErrDeliveryUnavailable
	}
	_, c, err := s.deliveryScope(ctx, ws, id, false)
	if err != nil || c == nil || s.emailFallbackService == nil || c.EmailUnsubscribed || c.Status == "spam" || c.PrimaryRecipientState == model.SupportPrimaryRecipientStateUnconfirmed {
		return ErrDeliveryUnavailable
	}
	if hasRequiredSample(c) {
		return ErrEmailRecipientBlocked
	}
	msg, err := s.messageRepo.GetByID(ctx, op.MessageID)
	if err != nil || msg == nil || msg.WorkspaceID != ws || msg.ConversationID != id || msg.IsInternal || msg.MessageType != "reply" || msg.SenderType == "customer" || msg.DeliveryMode() == model.SupportDeliveryChatOnly || msg.MergeRevision != c.MergeRevision {
		return ErrDeliveryUnavailable
	}
	meta := explicitDeliveryMetadata(*msg)
	if meta.Audience == "" || explicitRecipientChanged(*msg, c) != "" {
		return ErrEmailAudienceChanged
	}
	db := s.messageRepo.DB().WithContext(ctx)
	if op.Kind == "send" {
		if !recoverableUnsent(meta, *msg, c) || op.ParentID != msg.ID || op.Address != "" {
			return ErrDeliveryUnavailable
		}
		r := supportMessageEmailRecipientsFromMetadata(msg.Metadata).withoutSamples()
		if len(r.BCC) > 0 {
			return ErrDeliveryUnavailable
		}
		a := append([]string{derefString(c.CustomerEmail)}, c.MergeEmailRecipients...)
		return checkConversationEnvelope(ctx, db, ws, id, append(a, r.CC...), nil)
	}
	logs, err := s.emailLogRepo.ListByMessageIDs(ctx, ws, []string{msg.ID})
	if err != nil {
		return err
	}
	for _, l := range slices.Backward(logs) {
		if l.Direction != "outbound" || !slices.Contains(logAudience(&l), op.Address) {
			continue
		}
		if l.ID != op.ParentID || l.ConversationID != id || len(l.MessageIDs) != 1 || slices.Contains(normalizeSupportEmailList(l.BCCEmails), op.Address) {
			return ErrDeliveryUnavailable
		}
		var n int64
		if e := db.Model(&model.SupportDeliveryEvent{}).Where("workspace_id=? AND log_id=? AND address=? AND kind='bounce'", ws, l.ID, op.Address).Count(&n).Error; e != nil || n == 0 {
			return ErrDeliveryUnavailable
		}
		if !slices.Contains(emailAddresses(c), op.Address) {
			return ErrEmailAudienceChanged
		}
		return checkConversationEnvelope(ctx, db, ws, id, []string{op.Address}, nil)
	}
	return ErrDeliveryUnavailable
}

func (s *SupportInboxService) QueueEmailAttempt(ctx context.Context, ws, id, mid string, req EmailAttemptRequest) error {
	a, edit, _, err := s.deliveryAccess(ctx, ws, false)
	if err != nil || !edit {
		return ErrDeliveryUnavailable
	}
	if _, err = uuid.Parse(req.Key); err != nil {
		return ErrDeliveryUnavailable
	}
	kind := "resend"
	if req.Address == "" {
		kind = "send"
	}
	op := model.SupportEmailOperation{ID: deliveryID(kind, ws, mid, req.Attempt, req.Address), WorkspaceID: ws, ConversationID: id, ActorID: a.UserID, Address: req.Address, ParentID: req.Attempt, RequestID: req.Key, MessageID: mid, Kind: kind, State: "queued"}
	db := s.messageRepo.DB().WithContext(ctx)
	if err = s.RequireWritableSupportConversation(ctx, ws, id); err != nil {
		return err
	}
	var prior model.SupportEmailOperation
	err = db.Where("id=? AND conversation_id=?", op.ID, id).First(&prior).Error
	if err == nil {
		if prior.RequestID == req.Key && prior.ActorID == a.UserID {
			return nil
		}
		return ErrDeliveryUnavailable
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if err = s.validateRecovery(ctx, op); err != nil {
		return err
	}
	return db.Create(&op).Error
}

// The elected email worker claims each operation once. Do not recover a lease
// by replaying a provider request whose acceptance is unknown.
func (s *EmailFallbackService) processRecoveryQueue(ctx context.Context) {
	inbox := s.supportInboxService
	if os.Getenv("SUPPORT_EMAIL_RECOVERY_SENDS") == "off" || inbox == nil || inbox.authzService == nil || s.emailClient == nil {
		return
	}
	db := s.messageRepo.DB().WithContext(ctx)
	var ops []model.SupportEmailOperation
	if err := db.Where("kind IN ? AND state='queued'", []string{"send", "resend"}).Order("created_at ASC").Limit(20).Find(&ops).Error; err != nil {
		s.logger.ErrorContext(ctx, "load email recoveries", "error", err)
		return
	}
	for _, op := range ops {
		claim := db.Model(&op).Where("state='queued'").Update("state", "sending")
		if claim.Error != nil || claim.RowsAffected != 1 {
			continue
		}
		actor, err := inbox.authzService.ResolveActor(ctx, op.WorkspaceID, op.ActorID)
		if err == nil && actor != nil {
			work := authorization.WithActor(ctx, actor)
			allowed, e := inbox.authzService.CanAccessModule(work, actor, model.ModuleSupport)
			if e == nil && allowed {
				err = inbox.validateRecovery(work, op)
				if err == nil {
					err = s.fireEmailBatch(work, op.ConversationID, []string{op.MessageID}, emailFallbackFireOptions{explicitEmail: true, recovery: &op})
				}
				if err != nil {
					s.logger.WarnContext(ctx, "email recovery stopped", "operation_id", op.ID, "error", err)
				}
			}
		}
		if emailBudgetHold(err) {
			// An explicit retry is safe once the pause or throttle clears.
			if releaseErr := db.Where("state='sending' AND request_id=?", op.RequestID).Delete(&op).Error; releaseErr != nil {
				s.logger.ErrorContext(ctx, "release held email recovery", "operation_id", op.ID, "error", releaseErr)
			}
		} else if updateErr := db.Model(&op).Where("state='sending'").Update("state", "review").Error; updateErr != nil {
			s.logger.ErrorContext(ctx, "record email recovery state", "operation_id", op.ID, "error", updateErr)
		}
		s.publishMessageUpdated(op.WorkspaceID, op.ConversationID, op.MessageID, op.ActorID)
	}
}

// Reserve before provider I/O so that a DB rollback after acceptance cannot
// cause the reconciler to replay this message in another batch.
func reserveDelivery(db *gorm.DB, ws, id string, ids []string) ([]string, error) {
	keys := make([]string, 0, len(ids))
	err := db.Transaction(func(tx *gorm.DB) error {
		for _, mid := range ids {
			key := deliveryID("dispatch", ws, mid)
			claim := model.SupportEmailOperation{ID: key, WorkspaceID: ws, ConversationID: id, MessageID: mid, Kind: "dispatch", State: "sending", CreatedAt: time.Now().UTC()}
			r := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&claim)
			if r.Error != nil {
				return r.Error
			}
			if r.RowsAffected != 1 {
				return ErrDeliveryUnavailable
			}
			keys = append(keys, key)
		}
		return nil
	})
	return keys, err
}
