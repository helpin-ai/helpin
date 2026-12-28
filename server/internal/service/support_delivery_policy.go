package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

var ErrEmailRecipientBlocked = errors.New("a recipient email address is marked invalid or blocked")
var errInvalidRecipient = errors.New("a recipient email address is invalid")
var errTooManyRecipients = errors.New("email recipient count exceeds the Postmark limit")
var ErrEmailAudienceChanged = errors.New("the email recipients changed")
var ErrProviderSuppression = errors.New("Postmark still blocks this address")
var ErrProviderCheck = errors.New("could not check Postmark status")
var ErrPostmarkManual = errors.New("Postmark requires review of a manual block")
var ErrPostmarkComplaint = errors.New("Postmark reports a spam complaint")

var ErrDeliveryUnavailable = errors.New("email recovery unavailable")

const postmarkBlockedMessage = "Postmark blocked email delivery. Review the recipients."
const legacyPostmarkBlockedMessage = "The provider blocked email delivery. Review the recipients."

const sampleAddressReason = "reserved_domain"

// Match only reserved example domains at a label boundary. Leave malformed
// addresses to normal validation and never guess from the mailbox name.
func sampleEmailAddress(address string) bool {
	address = strings.TrimSpace(address)
	at := strings.LastIndexByte(address, '@')
	if at < 1 {
		return false
	}
	domain := strings.ToLower(address[at+1:])
	for _, root := range []string{"example.com", "example.net", "example.org", "example"} {
		if domain == root || strings.HasSuffix(domain, "."+root) {
			parsed, err := mail.ParseAddress(address)
			return err == nil && strings.EqualFold(parsed.Address, address)
		}
	}
	return false
}

// Never mutate the conversation's saved defaults or an earlier frozen audience.
func withoutSampleCopies(addresses []string) []string {
	return slices.DeleteFunc(slices.Clone(addresses), sampleEmailAddress)
}

// Older drafts and pending messages may predate automatic copy filtering.
func (r supportMessageEmailRecipients) withoutSamples() supportMessageEmailRecipients {
	return supportMessageEmailRecipients{CC: withoutSampleCopies(r.CC), BCC: withoutSampleCopies(r.BCC)}
}

// A retry addressed only to a failed copy cannot bypass a required sample.
func hasRequiredSample(c *model.SupportConversation) bool {
	return sampleEmailAddress(derefString(c.CustomerEmail)) ||
		slices.ContainsFunc(c.MergeEmailRecipients, sampleEmailAddress)
}

type BlockedRecipientsError struct{ Addresses []string }

func (e *BlockedRecipientsError) Error() string { return ErrEmailRecipientBlocked.Error() }
func (e *BlockedRecipientsError) Unwrap() error { return ErrEmailRecipientBlocked }

type EmailHistoryItem struct {
	ID             string              `json:"id"`
	Kind           string              `json:"kind"`
	Reason         string              `json:"reason,omitempty"`
	At             time.Time           `json:"at"`
	Address        string              `json:"address,omitempty"`
	Actor          string              `json:"actor,omitempty"`
	Source         string              `json:"source,omitempty"`
	ConversationID string              `json:"conversation_id,omitempty"`
	BounceDetails  *EmailBounceDetails `json:"bounce_details,omitempty"`
}
type EmailEligibility struct {
	Address               string     `json:"address"`
	Version               string     `json:"version"`
	Blocked               bool       `json:"blocked"`
	Skipped               bool       `json:"skipped,omitempty"`
	Reason                string     `json:"reason,omitempty"`
	At                    *time.Time `json:"at,omitempty"`
	recentBounces         int
	BounceCount           int                `json:"bounce_count"`
	CanUnblock            bool               `json:"can_unblock"`
	UnblockDisabledReason string             `json:"unblock_disabled_reason,omitempty"`
	AdminOnly             bool               `json:"admin_only"`
	History               []EmailHistoryItem `json:"history,omitempty"`
	block                 model.SupportDeliveryEvent
	// A contact flag can supersede an earlier event without replacing its details.
	legacyBlock bool
	// A send rejected with 406 has no message ID. Keep the last unresolved
	// bounce to verify a matching receipt, including an archived bounce.
	hardBounce *model.SupportDeliveryEvent
}

func emailAddresses(conv *model.SupportConversation) []string {
	a := append([]string{derefString(conv.CustomerEmail)}, conv.MergeEmailRecipients...)
	return normalizeSupportEmailListExcluding(append(a, conv.EmailCC...))
}

func postmarkInactive(e model.SupportDeliveryEvent) bool {
	return e.Source == "postmark" && e.Reason == "inactive" && (e.Kind == "inactive" || e.Kind == "bounce")
}

// An older CRM invalid flag can mirror a Postmark bounce. Recognize only
// delivery failures for which Support also has a matching block history.
// Manual flags, complaints and unknown restrictions stay independent.
func mirrorsInactiveBounce(reason string, st *EmailEligibility) bool {
	switch reason {
	case "hard bounce: blocked", "hard bounce: unconfirmed", "hard bounce: bademailaddress",
		"hard bounce: softbounce", "hard bounce: transient":
		return slices.ContainsFunc(st.History, func(e EmailHistoryItem) bool {
			return e.Source == "postmark" && e.Kind == "bounce" && e.Reason == "inactive"
		})
	}
	return false
}

// Read once for the full envelope. Support overrides are scoped to the exact
// block. CRM outreach, unsubscribes and complaints remain independent.
func deliveryPolicy(db *gorm.DB, ws string, addresses []string) (map[string]*EmailEligibility, error) {
	states := map[string]*EmailEligibility{}
	addresses = normalizeSupportEmailListExcluding(addresses)
	for _, a := range addresses {
		states[a] = &EmailEligibility{Address: a}
	}
	if len(states) == 0 {
		return states, nil
	}
	var events []model.SupportDeliveryEvent
	if err := db.Where("workspace_id=? AND address IN ? AND (kind IN ? OR (kind='bounce' AND reason <> 'soft_bounce'))", ws, addresses, []string{"spam_complaint", "unblocked", "inactive"}).Order("occurred_at ASC,created_at ASC,id ASC").Find(&events).Error; err != nil {
		return nil, err
	}
	recentCutoff := time.Now().Add(-30 * 24 * time.Hour)
	for _, e := range events {
		st := states[e.Address]
		if st == nil {
			continue
		}
		if e.Kind == "bounce" && e.Reason == "hard_bounce" {
			st.BounceCount++
			if e.OccurredAt.After(recentCutoff) {
				st.recentBounces++
			}
		}
		st.History = append(st.History, EmailHistoryItem{ID: e.ID, Kind: e.Kind, Reason: e.Reason, At: e.OccurredAt, Address: e.Address, Actor: e.ActorName, Source: e.Source, ConversationID: e.ConversationID})
		if st.Blocked && st.Reason != "hard_bounce" && !postmarkInactive(st.block) && e.Reason != "complaint" {
			continue
		}
		// Inactive-address overrides must refer to the exact rejection. A late
		// receipt, new block or old hard-bounce override cannot clear it.
		if e.Kind == "unblocked" {
			if e.Reason == "inactive" {
				if !postmarkInactive(st.block) || e.ID != deliveryID("unblock", ws, st.Version) {
					continue
				}
			} else if postmarkInactive(st.block) {
				continue
			}
			st.hardBounce = nil
		} else if e.Kind == "bounce" && e.Reason == "hard_bounce" {
			st.hardBounce = &e
		}
		st.Version = e.ID
		st.At = &e.OccurredAt
		st.Reason = e.Reason
		st.Blocked = e.Kind != "unblocked"
		st.block = e
	}
	// Older releases recorded several permanent errors as "hard bounce".
	// Only the exact HardBounce subtype can be reconciled by a live, read-only
	// check. An old flag alone is not evidence for a provider write or a count.
	var legacy []model.CRMContact
	if err := db.Select("email,email_status_reason,email_status_updated_at").Where("workspace_id=? AND lower(trim(email)) IN ? AND email_status=?", ws, addresses, model.CRMContactEmailStatusInvalid).Order("email_status_updated_at DESC NULLS LAST, id").Find(&legacy).Error; err != nil {
		return nil, err
	}
	for _, c := range legacy {
		address := strings.ToLower(strings.TrimSpace(derefString(c.Email)))
		st := states[address]
		if st == nil {
			continue
		}
		reason := strings.ToLower(strings.TrimSpace(derefString(c.EmailStatusReason)))
		if reason == "hard bounce: hardbounce" && st.Version != "" && (st.Blocked || c.EmailStatusUpdatedAt == nil || !c.EmailStatusUpdatedAt.After(st.block.CreatedAt)) {
			continue
		}
		if mirrorsInactiveBounce(reason, st) && c.EmailStatusUpdatedAt != nil &&
			(st.Blocked || !c.EmailStatusUpdatedAt.After(st.block.CreatedAt)) {
			continue
		}
		if st.Blocked && st.Reason != "hard_bounce" && st.Reason != "inactive" {
			continue
		}
		st.Blocked = true
		st.legacyBlock = true
		if reason == "hard bounce: hardbounce" && c.EmailStatusUpdatedAt != nil {
			at := c.EmailStatusUpdatedAt.UTC()
			st.At = &at
			st.Reason = "hard_bounce"
			st.Version = deliveryID(ws, address, "legacy", reason, at.Format(time.RFC3339Nano))
			st.block = model.SupportDeliveryEvent{ID: st.Version, WorkspaceID: ws, Address: address, Reason: st.Reason, Source: "legacy", OccurredAt: at}
			continue
		}
		st.Reason = "legacy"
		if reason == "spam complaint" {
			st.Reason = "complaint"
		}
		st.At = c.EmailStatusUpdatedAt
		st.Version = deliveryID(ws, address, "legacy", reason)
	}
	for _, st := range states {
		// A local restriction is not a provider event and cannot be unblocked.
		if sampleEmailAddress(st.Address) {
			st.Blocked, st.Reason, st.At = true, sampleAddressReason, nil
			continue
		}
		st.AdminOnly = st.Blocked && (st.Reason == "hard_bounce" || st.Reason == "inactive") && (st.BounceCount > 1 || slices.ContainsFunc(st.History, func(item EmailHistoryItem) bool { return item.Kind == "unblocked" }))
	}
	return states, nil
}

func checkDeliveryAddresses(db *gorm.DB, ws string, addresses []string) error {
	// A new outbound conversation has no ID until after this check.
	return checkSendEnvelope(db, ws, addresses, nil)
}

// checkDirectSupportEmail applies the reply policy to support mail sent outside
// the reply queue. Pass nil for an early check before preparing files or links.
// The final decision uses the same lock order and pause cutoff as queued replies.
// Release the locks before calling the external sender, which can itself need
// a database connection to resolve the current application mail settings.
func (s *SupportInboxService) checkDirectSupportEmail(ctx context.Context, workspaceID, conversationID, address string, requestedAt *time.Time) error {
	if s == nil || s.conversationRepo == nil {
		return ErrDeliveryUnavailable
	}
	db := s.conversationRepo.DB().WithContext(ctx)
	recipients := []string{address}
	var err error
	if requestedAt == nil {
		err = checkConversationEnvelope(ctx, db, workspaceID, conversationID, recipients, nil)
	} else {
		err = db.Transaction(func(tx *gorm.DB) error {
			if err := repository.LockSupportRouting(tx, workspaceID); err != nil {
				return err
			}
			return checkConversationEnvelope(ctx, tx, workspaceID, conversationID, recipients, requestedAt)
		})
	}
	switch {
	case err == nil, errors.Is(err, ErrEmailRecipientBlocked),
		errors.Is(err, ErrEmailSendingPaused), errors.Is(err, ErrEmailThrottled):
		return err
	case errors.Is(err, errEmailHeld):
		return ErrDeliveryUnavailable
	default:
		slog.ErrorContext(ctx, "support email policy check failed", "workspace_id", workspaceID, "error", err)
		return ErrDeliveryUnavailable
	}
}

// Even a real destination must not receive mail from a sample thread.
// Use the caller's transaction for the final check immediately before dispatch.
func checkConversationEnvelope(ctx context.Context, db *gorm.DB, ws, id string, addresses []string, queuedAt *time.Time) error {
	if id == "" {
		return ErrDeliveryUnavailable
	}
	sample, err := repository.NewSampleDataRepository(db).IsSampleSupportConversation(ctx, ws, id)
	if err != nil {
		return errors.New("unable to verify conversation, try again")
	}
	if sample {
		return ErrEmailRecipientBlocked
	}
	return checkSendEnvelope(db.WithContext(ctx), ws, addresses, queuedAt)
}

func checkSendEnvelope(db *gorm.DB, ws string, addresses []string, queuedAt *time.Time) error {
	for _, a := range addresses {
		if parsed, err := mail.ParseAddress(strings.TrimSpace(a)); err != nil || !strings.EqualFold(parsed.Address, strings.TrimSpace(a)) {
			return errInvalidRecipient
		}
	}
	addresses = normalizeSupportEmailListExcluding(addresses)
	if len(addresses) > 50 {
		return errTooManyRecipients
	}
	states, err := deliveryPolicy(db, ws, addresses)
	if err != nil {
		return errors.New("unable to verify recipients, try again")
	}
	var blocked []string
	for _, a := range addresses {
		if st := states[a]; st != nil && st.Blocked {
			blocked = append(blocked, a)
		}
	}
	if len(blocked) > 0 {
		return &BlockedRecipientsError{Addresses: blocked}
	}
	return enforceEmailBudget(db, ws, addresses, queuedAt, time.Now().UTC())
}

func audienceVersion(c *model.SupportConversation) string {
	return deliveryID(c.ID, strings.ToLower(derefString(c.CustomerEmail)), strings.Join(normalizeSupportEmailList(c.EmailCC), ","), strings.Join(normalizeSupportEmailList(c.MergeEmailRecipients), ","), fmt.Sprint(c.MergeRevision))
}

// Exclusions only narrow the optional audience. Required merged recipients
// cannot be removed, and the conversation's defaults are never changed.
func replyEnvelope(c *model.SupportConversation, req model.CreateMessageRequest) ([]string, []string, error) {
	required := normalizeSupportEmailList(append([]string{derefString(c.CustomerEmail)}, c.MergeEmailRecipients...))
	cc := req.CCEmails
	if len(cc) == 0 {
		cc = c.EmailCC
	}
	for _, a := range append(slices.Clone(cc), req.BCCEmails...) {
		if _, err := mail.ParseAddress(strings.TrimSpace(a)); err != nil {
			return nil, nil, errInvalidRecipient
		}
	}
	omit := normalizeSupportEmailListExcluding(req.ExcludedEmails)
	for _, a := range omit {
		if slices.Contains(required, a) {
			return nil, nil, ErrEmailAudienceChanged
		}
	}
	omit = append(omit, required...)
	cc = normalizeSupportEmailListExcluding(withoutSampleCopies(cc), omit...)
	bcc := normalizeSupportEmailListExcluding(withoutSampleCopies(req.BCCEmails), append(omit, cc...)...)
	return cc, bcc, nil
}
func checkReplyPolicy(ctx context.Context, db *gorm.DB, c *model.SupportConversation, req model.CreateMessageRequest) error {
	return checkQueuedReplyPolicy(ctx, db, c, req, nil)
}

func checkQueuedReplyPolicy(ctx context.Context, db *gorm.DB, c *model.SupportConversation, req model.CreateMessageRequest, queuedAt *time.Time) error {
	if err := checkWidgetReply(ctx, db, c, req); err != nil {
		return err
	}
	if req.DeliveryMode != model.SupportDeliveryEmailOnly && req.DeliveryMode != model.SupportDeliveryChatAndEmail && !slices.Contains(req.Channels, "email") {
		return nil
	}
	if req.ExpectedAudience != "" && req.ExpectedAudience != audienceVersion(c) {
		return ErrEmailAudienceChanged
	}
	if c.EmailUnsubscribed {
		return fmt.Errorf("%w: this customer has opted out of email replies", ErrDeliveryUnavailable)
	}
	if c.AnonymizedAt != nil || c.Status == "spam" || c.PrimaryRecipientState == model.SupportPrimaryRecipientStateUnconfirmed {
		return ErrDeliveryUnavailable
	}
	cc, bcc, err := replyEnvelope(c, req)
	if err != nil {
		return err
	}
	addresses := append([]string{derefString(c.CustomerEmail)}, c.MergeEmailRecipients...)
	excluded, err := repository.NewSupportEmailRouteRepository(db).RecipientExclusions(ctx, c.WorkspaceID)
	if err != nil {
		return err
	}
	addresses = append(addresses, normalizeSupportEmailListExcluding(append(cc, bcc...), excluded...)...)
	return checkConversationEnvelope(ctx, db, c.WorkspaceID, c.ID, addresses, queuedAt)
}
