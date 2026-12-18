package service

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/email"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

type linkedBounce struct {
	model.SupportDeliveryEvent
	archivedAt time.Time
}

func (b *linkedBounce) providerTarget() *email.ReplyBounce {
	return &email.ReplyBounce{MessageID: b.ProviderID, Stream: b.Stream, ServerID: b.ServerID, ID: b.BounceID, ArchivedAt: b.archivedAt}
}

func (b *linkedBounce) matches(e model.SupportDeliveryEvent) bool {
	return e.Kind == "bounce" && e.Source == "postmark" && e.Reason == "hard_bounce" &&
		e.WorkspaceID == b.WorkspaceID && e.ConversationID == b.ConversationID && e.LogID == b.LogID &&
		e.ProviderID == b.ProviderID && e.ServerID == b.ServerID && e.BounceID == b.BounceID &&
		e.Stream == b.Stream && e.Address == b.Address
}

// A legacy CRM flag can reconcile an already-clear address, but cannot by
// itself authorize a provider write. Require the exact linked Support receipt.
func (s *EmailFallbackService) workspaceBounce(ctx context.Context, b model.SupportDeliveryEvent) (*email.ReplyBounce, error) {
	if b.Source != "postmark" || b.LogID == "" || b.ProviderID == "" || s.webhookRepo == nil {
		return nil, nil
	}
	rows, err := s.webhookRepo.LinkedBounces(ctx, b.WorkspaceID, b.LogID, b.ProviderID)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		target := s.linkedHardBounce(ctx, &rows[i], b.Address)
		if target != nil && target.matches(b) {
			return target.providerTarget(), nil
		}
	}
	return nil, nil
}

// A live Postmark record can fill a missing webhook only for a message
// actually sent to this address by the same workspace.
func (s *EmailFallbackService) matchesInactiveBounce(ctx context.Context, block model.SupportDeliveryEvent, bounce email.ReplyBounce) bool {
	if s.emailLogRepo == nil || s.convRepo == nil || !postmarkInactive(block) {
		return false
	}
	log, err := s.emailLogRepo.GetByPostmarkMessageID(ctx, bounce.MessageID)
	if err != nil || log == nil || log.WorkspaceID != block.WorkspaceID || log.Direction != "outbound" ||
		len(log.MessageIDs) == 0 || !slices.Contains(logAudience(log), block.Address) {
		return false
	}
	conv, err := s.findConversationByID(ctx, log.ConversationID)
	return err == nil && conv != nil && conv.WorkspaceID == block.WorkspaceID && conv.AnonymizedAt == nil && conversationEmailRestriction(conv) == ""
}

// Only offer an operator action for a linked, current hard bounce. This is a
// local lookup. Opening a webhook must never make a Postmark request.
func (s *EmailFallbackService) AdminBounceAddress(ctx context.Context, r *model.SupportEmailWebhookEvent) string {
	target := s.linkedHardBounce(ctx, r, "")
	if target == nil || checkAdminBounce(s.convRepo.DB().WithContext(ctx), target, &model.SupportEmailOperation{}) != nil {
		return ""
	}
	return target.Address
}

func (s *EmailFallbackService) linkedHardBounce(ctx context.Context, r *model.SupportEmailWebhookEvent, expected string) *linkedBounce {
	if s == nil || s.emailLogRepo == nil || s.convRepo == nil || s.emailClient == nil {
		return nil
	}
	if r == nil || r.Provider != "postmark" || r.EventType != "bounce" || r.ProjectionState == "quarantined" ||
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
	if expected != "" && !strings.EqualFold(strings.TrimSpace(p.Email), expected) && !strings.EqualFold(strings.TrimSpace(p.Recipient), expected) {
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

	target := &linkedBounce{SupportDeliveryEvent: model.SupportDeliveryEvent{
		WorkspaceID: log.WorkspaceID, ConversationID: log.ConversationID, Address: address, LogID: log.ID,
		ProviderID: p.MessageID, Stream: p.MessageStream, ServerID: server, BounceID: bounce,
	}}
	if at := parsePostmarkTimestamp(p.BouncedAt); at != nil && p.Inactive && p.CanActivate {
		target.archivedAt = *at
	}
	return target
}

func checkAdminBounce(db *gorm.DB, target *linkedBounce, op *model.SupportEmailOperation) error {
	states, err := deliveryPolicy(db, target.WorkspaceID, []string{target.Address})
	if err != nil {
		return err
	}
	st := states[target.Address]
	if st == nil || !st.Blocked || st.Reason != "hard_bounce" {
		return ErrDeliveryUnavailable
	}
	if !target.matches(st.block) {
		return ErrDeliveryUnavailable
	}
	op.ParentID = st.Version
	op.ID = deliveryID("activate", target.WorkspaceID, st.Version)
	if err := rejectPendingRecovery(db, "unblock", target.WorkspaceID, st.Version); err != nil {
		return err
	}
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
	target := s.linkedHardBounce(ctx, r, "")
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
		return claimDeliveryRecovery(tx, &op)
	})
	if err != nil {
		return err
	}
	err = s.emailClient.RecoverReplyAddress(ctx, target.Address, target.providerTarget(), func() error {
		latest := s.linkedHardBounce(ctx, r, expectedAddress)
		if latest == nil || *latest.providerTarget() != *target.providerTarget() {
			return ErrDeliveryUnavailable
		}
		states, e := deliveryPolicy(db, target.WorkspaceID, []string{target.Address})
		if e != nil {
			return e
		}
		st := states[target.Address]
		if st == nil || !st.Blocked || st.Version != op.ParentID || !target.matches(st.block) {
			return ErrDeliveryUnavailable
		}
		return verifyRecoveryClaim(db, op)
	})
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
