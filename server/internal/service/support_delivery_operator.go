package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/helpin-ai/helpin/server/internal/email"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

// Only offer an operator action for a linked, current hard bounce. This is a
// local lookup. Opening a webhook must never make a Postmark request.
func (s *EmailFallbackService) AdminBounceAddress(ctx context.Context, r *model.SupportEmailWebhookEvent) string {
	target := s.adminBounceTarget(ctx, r)
	if target == nil || checkAdminBounce(s.convRepo.DB().WithContext(ctx), target, &model.SupportEmailOperation{}) != nil {
		return ""
	}
	return target.Address
}

func (s *EmailFallbackService) adminBounceTarget(ctx context.Context, r *model.SupportEmailWebhookEvent) *model.SupportDeliveryEvent {
	if s == nil || s.emailLogRepo == nil || s.convRepo == nil || s.emailClient == nil {
		return nil
	}
	if r == nil || r.Provider != "postmark" || r.EventType != "bounce" ||
		derefString(r.WorkspaceID) == "" || derefString(r.EmailLogID) == "" ||
		derefString(r.ConversationID) == "" || derefString(r.PostmarkMessageID) == "" {
		return nil
	}
	var p deliveryReceipt
	if json.Unmarshal([]byte(r.RawPayload), &p) != nil || p.Type != "HardBounce" ||
		p.MessageID != *r.PostmarkMessageID || p.MessageStream != email.ReplyStream ||
		p.MessageStream != derefString(r.MessageStream) || (strings.TrimSpace(p.Email) == "" && strings.TrimSpace(p.Recipient) == "") {
		return nil
	}
	server, e1 := p.ServerID.Int64()
	bounce, e2 := p.ID.Int64()
	if e1 != nil || e2 != nil || server <= 0 || bounce <= 0 {
		return nil
	}
	log, err := s.emailLogRepo.GetByPostmarkMessageID(ctx, p.MessageID)
	if err != nil || log == nil || log.ID != *r.EmailLogID ||
		log.WorkspaceID != *r.WorkspaceID || log.ConversationID != *r.ConversationID || log.Direction != "outbound" {
		return nil
	}
	address, ok := p.address(log)
	if !ok || address == "" {
		return nil
	}
	c, err := s.findConversationByID(ctx, log.ConversationID)
	if err != nil || c == nil || c.WorkspaceID != log.WorkspaceID || c.AnonymizedAt != nil ||
		c.EmailUnsubscribed || c.Status == "spam" || c.PrimaryRecipientState == model.SupportPrimaryRecipientStateUnconfirmed {
		return nil
	}

	return &model.SupportDeliveryEvent{
		WorkspaceID: log.WorkspaceID, ConversationID: log.ConversationID, Address: address, LogID: log.ID,
		ProviderID: p.MessageID, Stream: p.MessageStream, ServerID: server, BounceID: bounce,
	}
}

func checkAdminBounce(db *gorm.DB, target *model.SupportDeliveryEvent, op *model.SupportEmailOperation) error {
	states, err := deliveryPolicy(db, target.WorkspaceID, []string{target.Address})
	if err != nil {
		return err
	}
	st := states[target.Address]
	if st == nil || !st.Blocked || st.Reason != "hard_bounce" {
		return ErrDeliveryUnavailable
	}
	b := st.block
	if b.Source != "postmark" || b.LogID != target.LogID || b.ProviderID != target.ProviderID ||
		b.ServerID != target.ServerID || b.BounceID != target.BounceID || b.Stream != target.Stream || b.Address != target.Address {
		return ErrDeliveryUnavailable
	}
	op.ParentID = st.Version
	op.ID = deliveryID("activate", target.WorkspaceID, st.Version)
	var prior model.SupportEmailOperation
	err = db.Where("id=?", op.ID).First(&prior).Error
	if err == nil {
		if prior.State == "done" || (prior.State == "checking" && time.Since(prior.UpdatedAt) < 2*time.Minute) {
			return ErrDeliveryUnavailable
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	return nil
}

// ReactivateAdminBounce is only reachable through the platform email operations
// gate. The supplied address confirms the operator's selection. All provider
// identifiers come from the linked webhook, envelope and current block.
func (s *EmailFallbackService) ReactivateAdminBounce(ctx context.Context, eventID, actorID, expectedAddress string) error {
	if s == nil || s.webhookRepo == nil || actorID == "" || expectedAddress == "" {
		return ErrDeliveryUnavailable
	}
	r, err := s.webhookRepo.GetByID(ctx, eventID)
	if err != nil {
		return err
	}
	target := s.adminBounceTarget(ctx, r)
	if target == nil || !strings.EqualFold(target.Address, expectedAddress) {
		return ErrDeliveryUnavailable
	}

	// Claim the exact block before contacting the shared provider. Concurrent
	// operators and retries cannot reactivate a new bounce using an old event.
	db := s.convRepo.DB().WithContext(ctx)
	op := model.SupportEmailOperation{
		WorkspaceID: target.WorkspaceID, ConversationID: target.ConversationID, ActorID: actorID,
		Address: target.Address, ProviderID: target.ProviderID, RequestID: uuid.NewString(), Kind: "activate", State: "checking",
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := repository.LockSupportRouting(tx, target.WorkspaceID); err != nil {
			return err
		}
		if err := checkAdminBounce(tx, target, &op); err != nil {
			return err
		}
		return tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&op).Error
	})
	if err != nil {
		return err
	}
	err = s.emailClient.ActivateOperatorBounce(ctx, target.Address, target.ProviderID, target.Stream, target.ServerID, target.BounceID)
	state := "done"
	if err != nil {
		state = "review"
	}
	res := db.Model(&op).Where("request_id=? AND state='checking'", op.RequestID).Update("state", state)
	if err != nil || res.Error != nil || res.RowsAffected != 1 {
		return ErrProviderCheck
	}
	// Only an explicit workspace unblock can create an "unblocked" history event.
	return nil
}
