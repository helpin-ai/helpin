package service

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/email"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

type EmailDeliveryView struct {
	SampleConversation bool                            `json:"sample_conversation,omitempty"`
	Audience           string                          `json:"audience,omitempty"`
	Addresses          map[string]*EmailEligibility    `json:"addresses"`
	Unsent             map[string]UnsentDelivery       `json:"unsent,omitempty"`
	Messages           map[string]*MessageDeliveryView `json:"messages,omitempty"`
}
type UnsentDelivery struct {
	CanSend    bool     `json:"can_send"`
	Checking   bool     `json:"checking"`
	Blocked    []string `json:"blocked,omitempty"`
	Recipients []string `json:"recipients,omitempty"`
}
type MessageDeliveryView struct {
	Recipients []RecipientDelivery `json:"recipients"`
	History    []EmailHistoryItem  `json:"history"`
}
type RecipientDelivery struct {
	Address   string `json:"address"`
	Role      string `json:"role"`
	Status    string `json:"status"`
	Attempt   string `json:"attempt"`
	CanResend bool   `json:"can_resend"`
}

func (s *SupportInboxService) deliveryAccess(ctx context.Context, ws string, crm bool) (*authorization.Actor, bool, bool, error) {
	a := supportActorFromContext(ctx, ws)
	if a == nil || a.WorkspaceMemberID == "" || s.authzService == nil {
		return nil, false, false, ErrDeliveryUnavailable
	}
	read, edit, admin := authorization.PermSupportRead, authorization.PermSupportEdit, authorization.PermSupportAdmin
	if crm {
		read, edit, admin = authorization.PermCRMRead, authorization.PermCRMEdit, authorization.PermCRMAdmin
	}
	if !s.authzService.Can(a, read) {
		return nil, false, false, ErrDeliveryUnavailable
	}
	return a, s.authzService.Can(a, edit), s.authzService.Can(a, admin), nil
}
func (s *SupportInboxService) deliveryScope(ctx context.Context, ws, id string, crm bool) ([]string, *model.SupportConversation, error) {
	if crm {
		var c model.CRMContact
		if err := s.conversationRepo.DB().WithContext(ctx).Where("workspace_id=? AND id=?", ws, id).First(&c).Error; err != nil {
			return nil, nil, err
		}
		return normalizeSupportEmailList([]string{derefString(c.Email)}), nil, nil
	}
	c, err := s.loadConversationAccessible(ctx, ws, id)
	if err != nil || c == nil || c.AnonymizedAt != nil || c.MergedIntoID != nil {
		return nil, nil, ErrDeliveryUnavailable
	}
	c, err = mergedDeliveryConversation(ctx, s.conversationRepo, c)
	if err != nil {
		return nil, nil, err
	}
	return emailAddresses(c), c, nil
}

// CRM has no conversation. Only Support replies inherit these restrictions.
func conversationEmailRestriction(c *model.SupportConversation) string {
	switch {
	case c == nil:
		return ""
	case c.EmailUnsubscribed:
		return "unsubscribed"
	case c.Status == "spam":
		return "spam"
	case c.PrimaryRecipientState == model.SupportPrimaryRecipientStateUnconfirmed:
		return "unconfirmed_recipient"
	default:
		return ""
	}
}

// Use the same local checks for the action hint and the write. A live provider
// check only happens after the user confirms an eligible unblock.
func (s *SupportInboxService) unblockRestriction(st *EmailEligibility, admin bool) string {
	switch {
	case st == nil || !st.Blocked:
		return "not_blocked"
	case st.Reason == "manual" || st.Reason == "complaint" || st.Reason == sampleAddressReason:
		return st.Reason
	case st.Reason != "hard_bounce" && st.Reason != "inactive":
		return "unverified"
	case st.Reason == "inactive" && !postmarkInactive(st.block):
		return "unverified"
	case st.block.Address != st.Address ||
		(st.block.Stream != "" && st.block.Stream != email.ReplyStream):
		return "unverified"
	case s.emailFallbackService == nil || s.emailFallbackService.emailClient == nil:
		return "not_configured"
	case st.recentBounces >= emailAddressLimit:
		return "repeat_limit"
	case st.AdminOnly && !admin:
		return "admin_required"
	default:
		return ""
	}
}

func (s *SupportInboxService) DeliveryHistory(ctx context.Context, ws, id string, crm bool) (*EmailDeliveryView, error) {
	actor, edit, admin, err := s.deliveryAccess(ctx, ws, crm)
	if err != nil {
		return nil, err
	}
	addresses, c, err := s.deliveryScope(ctx, ws, id, crm)
	if err != nil {
		return nil, err
	}
	db := s.conversationRepo.DB().WithContext(ctx)
	states, err := deliveryPolicy(db, ws, addresses)
	if err != nil {
		return nil, err
	}
	view := &EmailDeliveryView{Addresses: states}
	visible := map[string]bool{}
	conversationRestriction := conversationEmailRestriction(c)
	if c != nil {
		view.SampleConversation, err = repository.NewSampleDataRepository(db).IsSampleSupportConversation(ctx, ws, id)
		if err != nil {
			return nil, err
		}
		required := normalizeSupportEmailList(append([]string{derefString(c.CustomerEmail)}, c.MergeEmailRecipients...))
		for _, st := range states {
			st.Skipped = st.Reason == sampleAddressReason && !slices.Contains(required, st.Address)
		}
		view.Audience = audienceVersion(c)
		visible[id] = true
	} else if s.authzService.Can(actor, authorization.PermSupportRead) {
		if allowed, e := s.authzService.CanAccessModule(ctx, actor, model.ModuleSupport); e == nil && allowed {
			var ids []string
			for _, st := range states {
				for _, item := range st.History {
					if _, e := uuid.Parse(item.ConversationID); e == nil {
						ids = append(ids, item.ConversationID)
					}
				}
			}
			if len(ids) > 0 {
				conversations, e := s.conversationRepo.ListByIDs(ctx, ws, ids, actor.WorkspaceMemberID, actor.Role)
				if e != nil {
					return nil, e
				}
				for _, conv := range conversations {
					if conv.AnonymizedAt == nil {
						visible[conv.ID] = true
					}
				}
			}
		}
	}
	for _, st := range states {
		if st.Blocked {
			reason := conversationRestriction
			if reason == "" {
				reason = s.unblockRestriction(st, admin)
			}
			if reason == "" && !edit {
				reason = "edit_required"
			}
			st.UnblockDisabledReason = reason
			st.CanUnblock = reason == ""
		}
		for i, event := range st.History {
			if !visible[event.ConversationID] {
				st.History[i].ConversationID = ""
			}
		}
	}
	if c == nil || s.emailLogRepo == nil {
		return view, nil
	}
	logs, err := s.emailLogRepo.ListByConversation(ctx, ws, id)
	if err != nil {
		return nil, err
	}
	var events []model.SupportDeliveryEvent
	if err = db.Where("workspace_id=? AND conversation_id=?", ws, id).Order("occurred_at ASC,created_at ASC").Find(&events).Error; err != nil {
		return nil, err
	}
	var attempts []model.SupportEmailOperation
	if err = db.Where("workspace_id=? AND conversation_id=? AND kind IN ('resend','send')", ws, id).Find(&attempts).Error; err != nil {
		return nil, err
	}
	var authors []model.SupportMessage
	if err = db.Select("id,sender_user_id,metadata,merge_revision,email_notified_at,is_internal,message_type,sender_type").Where("workspace_id=? AND conversation_id=? AND is_internal=false", ws, id).Find(&authors).Error; err != nil {
		return nil, err
	}
	owners := map[string]string{}
	for _, a := range authors {
		owners[a.ID] = derefString(a.SenderUserID)
	}
	// Never infer recovery from a human-readable error on the client.
	scope, err := repository.SupportEmailScope(db, ws, false)
	if err != nil {
		return nil, err
	}
	health, err := scope.Latest(db)
	if err != nil {
		return nil, err
	}
	enabled := !view.SampleConversation && !hasRequiredSample(c) && health.Status != "paused" &&
		edit && conversationRestriction == "" && os.Getenv("SUPPORT_EMAIL_RECOVERY_SENDS") != "off"
	active := map[string]string{}
	for _, op := range attempts {
		if op.Kind == "send" {
			active[op.MessageID] = op.State
		}
	}
	view.Unsent = map[string]UnsentDelivery{}
	recoverable := map[string]string{}
	for _, msg := range authors {
		meta := explicitDeliveryMetadata(msg)
		if !enabled || meta.Audience == "" || explicitRecipientChanged(msg, c) != "" || msg.MergeRevision != c.MergeRevision || msg.SenderType == "customer" || msg.MessageType != "reply" {
			continue
		}
		recoverable[msg.ID] = owners[msg.ID]
		if !recoverableUnsent(meta, msg, c) {
			continue
		}
		recipients := supportMessageEmailRecipientsFromMetadata(msg.Metadata).withoutSamples()
		targets := append([]string{derefString(c.CustomerEmail)}, c.MergeEmailRecipients...)
		targets = normalizeSupportEmailList(append(append(targets, recipients.CC...), recipients.BCC...))
		state := active[msg.ID]
		attempt := UnsentDelivery{CanSend: state == "" && len(recipients.BCC) == 0, Checking: state == "queued" || state == "sending" || state == "uncertain"}
		for _, addr := range targets {
			if slices.Contains(recipients.BCC, addr) {
				continue
			}
			attempt.Recipients = append(attempt.Recipients, addr)
			st := states[addr]
			if st == nil || st.Blocked {
				attempt.CanSend = false
			}
			if st != nil && st.Blocked {
				attempt.Blocked = append(attempt.Blocked, addr)
			}
		}
		view.Unsent[msg.ID] = attempt
	}
	view.Messages = projectDelivery(logs, events, states, owners, actor.UserID, enabled, attempts)
	// Only enrich the already filtered message history. Address history may
	// include other conversations, and Bcc events are private to the sender.
	s.emailFallbackService.addBounceDetails(ctx, c, logs, events, view.Messages)
	for mid, m := range view.Messages {
		if _, ok := recoverable[mid]; !ok {
			for i := range m.Recipients {
				m.Recipients[i].CanResend = false
			}
		}
	}
	return view, nil
}

func projectDelivery(logs []model.SupportEmailLog, events []model.SupportDeliveryEvent, states map[string]*EmailEligibility, owners map[string]string, user string, edit bool, attempts []model.SupportEmailOperation) map[string]*MessageDeliveryView {
	byLog := map[string][]model.SupportDeliveryEvent{}
	for _, e := range events {
		byLog[e.LogID] = append(byLog[e.LogID], e)
	}
	active := map[string]string{}
	for _, op := range attempts {
		active[deliveryID(op.ParentID, op.Address)] = op.State
	}
	messages := map[string]*MessageDeliveryView{}
	for _, l := range logs {
		if l.Direction != "outbound" {
			continue
		}
		audience := logAudience(&l)
		for _, mid := range l.MessageIDs {
			owner, exists := owners[mid]
			if !exists {
				continue
			}
			m := messages[mid]
			if m == nil {
				m = &MessageDeliveryView{}
				messages[mid] = m
			}
			for _, address := range audience {
				role := "To"
				if !strings.EqualFold(l.ToEmail, address) {
					role = "Cc"
					if !slices.Contains(normalizeSupportEmailList(l.CCEmails), address) {
						if owner == "" || owner != user {
							continue
						}
						role = "Bcc"
					}
				}
				prev := slices.IndexFunc(m.Recipients, func(r RecipientDelivery) bool { return r.Address == address })
				r := RecipientDelivery{Address: address, Role: role, Attempt: l.ID, Status: "sent"}
				kind := "sent"
				if prev >= 0 {
					kind = "resent"
					r.Role = m.Recipients[prev].Role
				}
				if len(audience) == 1 && len(byLog[l.ID]) == 0 && l.Status != "" {
					r.Status = l.Status
				}
				if len(audience) > 1 && len(byLog[l.ID]) == 0 && l.Status != "sent" {
					r.Status = "unknown"
				}
				m.History = append(m.History, EmailHistoryItem{ID: deliveryID(l.ID, address), Kind: kind, Address: address, At: l.CreatedAt})
				attributed := false
				for _, e := range byLog[l.ID] {
					if e.Kind == "unblocked" {
						continue
					}
					if e.Address != address {
						continue
					}
					m.History = append(m.History, EmailHistoryItem{ID: e.ID, At: e.OccurredAt, Kind: e.Kind, Reason: e.Reason, Address: address})
					switch e.Kind {
					case "spam_complaint":
						r.Status = "spam_complaint"
					case "bounce":
						attributed = true
						if r.Status != "spam_complaint" {
							r.Status = "bounced"
						}
					case "delivery":
						if r.Status == "sent" {
							r.Status = "delivered"
						}
					case "open":
						if r.Status == "sent" || r.Status == "delivered" {
							r.Status = "opened"
						}
					}
				}
				if st := states[address]; st != nil {
					r.CanResend = edit && attributed && r.Status == "bounced" && !st.Blocked && len(l.MessageIDs) == 1 && r.Role != "Bcc"
					for _, e := range st.History {
						if e.Kind == "unblocked" && e.At.After(l.CreatedAt) && !slices.ContainsFunc(m.History, func(item EmailHistoryItem) bool { return item.ID == e.ID }) && (r.Status == "bounced" || r.Status == "spam_complaint") {
							m.History = append(m.History, e)
						}
					}
				}
				switch active[deliveryID(l.ID, address)] {
				case "sending", "uncertain", "queued":
					r.CanResend = false
					r.Status = "checking"
				case "sent", "review":
					r.CanResend = false
				}
				if prev < 0 {
					m.Recipients = append(m.Recipients, r)
				} else {
					m.Recipients[prev] = r
				}
			}
		}
	}
	for _, m := range messages {
		slices.SortStableFunc(m.History, func(a, b EmailHistoryItem) int { return b.At.Compare(a.At) })
	}
	return messages
}

type UnblockEmailRequest struct {
	Address  string `json:"address"`
	Verified bool   `json:"verified"`
	Key      string `json:"idempotency_key"`
}

// Refresh the lease even on a retry. GORM's UpdateAll omits columns with
// database defaults, including updated_at on a previously failed operation.
func claimDeliveryRecovery(tx *gorm.DB, op *model.SupportEmailOperation) error {
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"actor_id", "request_id", "conversation_id", "state", "updated_at"}),
	}).Create(op).Error
}

// Workspace and platform actions may target the same hard bounce. Both claim
// under the routing lock, then release it before any provider I/O.
func rejectPendingRecovery(db *gorm.DB, kind, ws, version string) error {
	var count int64
	if err := db.Model(&model.SupportEmailOperation{}).Where("id=? AND state='checking' AND updated_at>?", deliveryID(kind, ws, version), time.Now().UTC().Add(-2*time.Minute)).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return ErrDeliveryUnavailable
	}
	return nil
}

func verifyRecoveryClaim(db *gorm.DB, op model.SupportEmailOperation) error {
	var count int64
	if err := db.Model(&model.SupportEmailOperation{}).Where("id=? AND request_id=? AND state='checking' AND updated_at>?", op.ID, op.RequestID, time.Now().UTC().Add(-2*time.Minute)).Count(&count).Error; err != nil {
		return err
	}
	if count != 1 {
		return ErrDeliveryUnavailable
	}
	return nil
}

func (s *SupportInboxService) unblockScope(ctx context.Context, ws, id, address string, crm bool) ([]string, error) {
	if !crm {
		if err := s.RequireWritableSupportConversation(ctx, ws, id); err != nil {
			return nil, err
		}
	}
	scope, c, err := s.deliveryScope(ctx, ws, id, crm)
	if err != nil || !slices.Contains(scope, address) || conversationEmailRestriction(c) != "" {
		return nil, ErrDeliveryUnavailable
	}
	return scope, nil
}

func (s *SupportInboxService) UnblockDelivery(ctx context.Context, ws, id, version string, crm bool, req UnblockEmailRequest) error {
	actor, edit, admin, err := s.deliveryAccess(ctx, ws, crm)
	if err != nil || !edit || !req.Verified {
		return ErrDeliveryUnavailable
	}
	if _, err = uuid.Parse(req.Key); err != nil {
		return ErrDeliveryUnavailable
	}
	addresses, err := s.unblockScope(ctx, ws, id, req.Address, crm)
	if err != nil {
		return err
	}
	db := s.conversationRepo.DB().WithContext(ctx)
	op := model.SupportEmailOperation{ID: deliveryID("unblock", ws, version), WorkspaceID: ws, ActorID: actor.UserID, Address: req.Address, ParentID: version, RequestID: req.Key, Kind: "unblock", State: "checking"}
	if !crm {
		op.ConversationID = id
	}
	var b, evidence model.SupportDeliveryEvent
	complete := false
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := repository.LockSupportRouting(tx, ws); err != nil {
			return err
		}
		var prior model.SupportEmailOperation
		err := tx.Where("id=?", op.ID).First(&prior).Error
		if err == nil {
			if prior.State == "done" && prior.RequestID == req.Key && prior.ActorID == actor.UserID && prior.Address == req.Address {
				complete = true
				return nil
			}
			if prior.State == "checking" && time.Since(prior.UpdatedAt) < 2*time.Minute {
				return ErrDeliveryUnavailable
			}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		states, e := deliveryPolicy(tx, ws, addresses)
		if e != nil {
			return e
		}
		st := states[req.Address]
		if s.unblockRestriction(st, admin) != "" || st.Version != version {
			return ErrDeliveryUnavailable
		}
		if e = rejectPendingRecovery(tx, "activate", ws, version); e != nil {
			return e
		}
		b = st.block
		evidence = b
		if postmarkInactive(b) && st.hardBounce != nil {
			evidence = *st.hardBounce
		}
		op.ProviderID = evidence.ProviderID
		return claimDeliveryRecovery(tx, &op)
	})
	if err != nil || complete {
		return err
	}
	// Release failed claims promptly, including when a later local check fails
	// after provider success. A retry will see an already-active recipient.
	finalized := false
	defer func() {
		if !finalized {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			db.WithContext(cleanup).Model(&op).Where("request_id=? AND state='checking'", req.Key).Update("state", "review")
		}
	}()
	// Refresh permissions and recipient scope before a shared provider write
	// and again before committing the workspace override. Never hold the
	// workspace routing lock across provider calls.
	refresh := func() ([]string, bool, error) {
		fresh, e := s.authzService.ResolveActor(ctx, ws, actor.UserID)
		if e != nil || fresh == nil {
			return nil, false, ErrDeliveryUnavailable
		}
		freshCtx := authorization.WithActor(ctx, fresh)
		_, canEdit, isAdmin, e := s.deliveryAccess(freshCtx, ws, crm)
		if e != nil || !canEdit {
			return nil, false, ErrDeliveryUnavailable
		}
		scope, e := s.unblockScope(freshCtx, ws, id, b.Address, crm)
		if e != nil {
			return nil, false, ErrDeliveryUnavailable
		}
		return scope, isAdmin, nil
	}
	currentBlock := func(tx *gorm.DB, scope []string, isAdmin bool) error {
		states, e := deliveryPolicy(tx, ws, scope)
		if e != nil {
			return e
		}
		st := states[b.Address]
		if s.unblockRestriction(st, isAdmin) != "" || st.Version != version {
			return ErrDeliveryUnavailable
		}
		return nil
	}
	target, err := s.emailFallbackService.workspaceBounce(ctx, evidence)
	guard := func(live *email.ReplyBounce) error {
		scope, isAdmin, e := refresh()
		if e != nil {
			return e
		}
		if e = currentBlock(db, scope, isAdmin); e != nil {
			return e
		}
		// The receipt can originate in a different conversation. Verify its
		// envelope, workspace and current restrictions just before activation.
		if live != nil {
			if !s.emailFallbackService.matchesInactiveBounce(ctx, b, *live) {
				return ErrProviderSuppression
			}
		} else {
			latest, e := s.emailFallbackService.workspaceBounce(ctx, evidence)
			if e != nil || latest == nil || target == nil || *latest != *target {
				return ErrDeliveryUnavailable
			}
		}
		return verifyRecoveryClaim(db, op)
	}
	if err == nil {
		client := s.emailFallbackService.emailClient
		if postmarkInactive(b) && target == nil {
			err = client.RecoverInactiveReplyAddress(ctx, b.Address, func(bounce email.ReplyBounce) error { return guard(&bounce) })
		} else {
			err = client.RecoverReplyAddress(ctx, b.Address, target, func() error { return guard(nil) })
		}
	}
	if err != nil {
		if errors.Is(err, ErrDeliveryUnavailable) {
			return err
		}
		if errors.Is(err, email.ErrReplyManual) {
			return ErrPostmarkManual
		}
		if errors.Is(err, email.ErrReplyComplaint) {
			return ErrPostmarkComplaint
		}
		if errors.Is(err, email.ErrReplySuppressed) || errors.Is(err, ErrProviderSuppression) {
			return ErrProviderSuppression
		}
		return ErrProviderCheck
	}
	scope, isAdmin, err := refresh()
	if err != nil {
		return err
	}
	var user model.User
	if err = db.Select("full_name").Where("id=?", actor.UserID).First(&user).Error; err != nil {
		return err
	}
	source := "support"
	if crm {
		source = "crm"
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := repository.LockSupportRouting(tx, ws); err != nil {
			return err
		}
		if e := currentBlock(tx, scope, isAdmin); e != nil {
			return e
		}
		res := tx.Model(&op).Where("request_id=? AND state='checking'", req.Key).Update("state", "done")
		if res.Error != nil || res.RowsAffected != 1 {
			return ErrDeliveryUnavailable
		}
		// Compare the override with CRM timestamps using the same clock and precision.
		unblockedAt := time.Now().UTC()
		if err := tx.Create(&model.SupportDeliveryEvent{
			ID: op.ID, WorkspaceID: ws, Address: b.Address, ConversationID: b.ConversationID, LogID: b.LogID,
			Kind: "unblocked", Reason: b.Reason, ActorID: actor.UserID, ActorName: user.FullName, Source: source,
			OccurredAt: unblockedAt, CreatedAt: unblockedAt,
		}).Error; err != nil {
			return err
		}
		// Do not report success or publish an unblock if another restriction
		// still wins after replaying the complete address history.
		states, err := deliveryPolicy(tx, ws, []string{b.Address})
		if err != nil {
			return err
		}
		if state := states[b.Address]; state == nil || state.Blocked || state.Version != op.ID {
			return ErrDeliveryUnavailable
		}
		return nil
	})
	finalized = err == nil
	if finalized && b.LogID != "" {
		var log model.SupportEmailLog
		if db.Where("id=? AND workspace_id=?", b.LogID, ws).First(&log).Error == nil {
			for _, mid := range log.MessageIDs {
				s.emailFallbackService.publishMessageUpdated(ws, b.ConversationID, mid, "email:unblocked")
			}
		}
	}
	return err
}
