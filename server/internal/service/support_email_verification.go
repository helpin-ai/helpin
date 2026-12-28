package service

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/websocket"
)

// ErrVerificationUnavailable deliberately gives no hints about another session or address.
var ErrVerificationUnavailable = errors.New("email verification unavailable")

const (
	verificationSendLimit    = 3
	verificationReofferDelay = 10 * time.Minute

	verificationOffered     = "offered"
	verificationSent        = "sent"
	verificationDone        = "verified"
	verificationLocked      = "locked"
	verificationSkipped     = "skipped"
	verificationExpired     = "expired"
	verificationNone        = "none"
	verificationUnavailable = "unavailable"
)

// EmailVerificationStatus contains only teammate-facing state, never code material.
type EmailVerificationStatus struct {
	blocked                   bool
	State                     string     `json:"state"`
	Guidance                  string     `json:"guidance,omitempty"`
	CanRequest                bool       `json:"can_request"`
	RequestAgainAt            *time.Time `json:"request_again_at,omitempty"`
	VisitorResendLimitReached bool       `json:"visitor_resend_limit_reached,omitempty"`
	ExpiresAt                 *time.Time `json:"expires_at,omitempty"`
}

func currentVerification(v *repository.VerificationContext, now time.Time) string {
	c, session, p := &v.Conversation, v.Session, v.Proof
	if !matchingWidgetSession(c, session, now) {
		return verificationUnavailable
	}
	if signedWidgetSession(c, session, now) {
		return "signed"
	}
	if p.RequestID == "" || p.SessionID != session.ID || p.RecipientKey != verificationRecipientKey(c) {
		return verificationNone
	}
	if !p.ExpiresAt.After(now) {
		return verificationExpired
	}
	return p.State
}

func verificationRecipientKey(c *model.SupportConversation) string {
	return submissionBucket(c.WorkspaceID, "verification-recipient", normalizedWidgetEmail(c.CustomerEmail))
}

func (s *SupportInboxService) verifySenderAvailable(c *model.SupportConversation) bool {
	address := normalizedWidgetEmail(c.CustomerEmail)
	parsed, err := mail.ParseAddress(address)
	return err == nil && parsed.Address == address && !sampleEmailAddress(address) &&
		s.emailFallbackService != nil && s.emailFallbackService.emailClient != nil &&
		!c.EmailUnsubscribed && c.Status != "spam" && c.Status != "closed" && c.Status != "resolved" &&
		c.PrimaryRecipientState != model.SupportPrimaryRecipientStateUnconfirmed
}

func (s *SupportInboxService) verificationStatus(ctx context.Context, db *gorm.DB, v *repository.VerificationContext, now time.Time) (EmailVerificationStatus, error) {
	c := &v.Conversation
	state := currentVerification(v, now)
	view := EmailVerificationStatus{State: state}
	view.VisitorResendLimitReached = state == verificationSent && v.Proof.Sends >= verificationSendLimit
	if state == "signed" {
		view.ExpiresAt = &v.Session.ExpiresAt
	}
	if state != verificationNone && state != verificationUnavailable && state != "signed" && state != verificationExpired {
		view.ExpiresAt = &v.Proof.ExpiresAt
		if v.Session.ExpiresAt.Before(*view.ExpiresAt) {
			view.ExpiresAt = &v.Session.ExpiresAt
		}
	}
	last, err := repository.NewSupportMessageRepository(db).LatestVerificationTurn(ctx, c.WorkspaceID, c.ID)
	if err != nil {
		return view, err
	}
	if last != nil {
		if last.StopsAutomation() {
			view.blocked = true
			return view, nil
		}
		view.Guidance = last.ScreeningDecision().Verification
	}
	if state == "signed" || state == verificationDone {
		if view.Guidance == verifyAddress {
			view.Guidance = ""
		}
		return view, nil
	}
	if view.Guidance == requireSignIn || (state != verificationNone && state != verificationExpired && state != verificationSkipped) {
		return view, nil
	}
	view.CanRequest = s.verifySenderAvailable(c)
	if state == verificationSkipped && view.CanRequest {
		// The agent can repeat the invitation. Sending a code remains a visitor action.
		again := v.Proof.RequestedAt.Add(verificationReofferDelay)
		if now.Before(again) {
			view.CanRequest = false
			if again.Before(v.Session.ExpiresAt) {
				view.RequestAgainAt = &again
			}
		}
	}
	if !view.CanRequest && state == verificationNone {
		view.State = verificationUnavailable
	}
	return view, nil
}

// GetEmailVerification returns an advisory status limited to the caller's mailbox.
func (s *SupportInboxService) GetEmailVerification(ctx context.Context, workspace, id string) (EmailVerificationStatus, error) {
	actor := screeningReviewer(ctx, workspace, authorization.PermSupportRead)
	if actor == nil {
		return EmailVerificationStatus{}, ErrVerificationUnavailable
	}
	c, err := s.loadConversationAccessible(ctx, workspace, id)
	if err != nil || c == nil {
		return EmailVerificationStatus{}, ErrVerificationUnavailable
	}
	v, err := s.conversationRepo.VerificationForConversation(ctx, workspace, id, false)
	if err != nil {
		return EmailVerificationStatus{}, ErrVerificationUnavailable
	}
	view, err := s.verificationStatus(ctx, s.conversationRepo.DB(), v, time.Now().UTC())
	if err != nil {
		return EmailVerificationStatus{}, err
	}
	if view.Guidance != "" && view.State != verificationOffered && view.State != verificationSent {
		answered, err := s.messageRepo.VerificationTurnAnswered(ctx, workspace, id)
		if err != nil {
			return EmailVerificationStatus{}, err
		}
		if answered {
			view.Guidance = ""
		}
	}
	if screeningReviewer(ctx, workspace, authorization.PermSupportEdit) == nil {
		view.CanRequest = false
		view.RequestAgainAt = nil
	}
	return view, nil
}

// RequestEmailVerification offers verification to one current visitor. No email
// leaves the server until the visitor explicitly asks to receive a code.
func (s *SupportInboxService) RequestEmailVerification(ctx context.Context, workspace, id, expectedEmail string) (EmailVerificationStatus, error) {
	actor := screeningReviewer(ctx, workspace, authorization.PermSupportEdit)
	if actor == nil {
		return EmailVerificationStatus{}, ErrVerificationUnavailable
	}
	var view EmailVerificationStatus
	var event *model.SupportMessage
	name := "A teammate"
	if s.userRepo != nil {
		user, err := s.userRepo.GetByID(ctx, actor.UserID)
		if err == nil && user != nil && strings.TrimSpace(user.FullName) != "" {
			name = user.FullName
		}
	}
	err := s.conversationRepo.ChangeVerification(ctx, workspace, id, func(tx *gorm.DB, v *repository.VerificationContext) error {
		c := &v.Conversation
		visible, err := s.conversationRepo.WithTx(tx).GetByIDForUser(ctx, workspace, id, actor.UserID, actor.WorkspaceMemberID, actor.Role)
		if err != nil || visible == nil || normalizedWidgetEmail(c.CustomerEmail) != normalizedWidgetEmail(&expectedEmail) {
			return ErrVerificationUnavailable
		}
		now := time.Now().UTC()
		view, err = s.verificationStatus(ctx, tx, v, now)
		if err != nil {
			return err
		}
		if view.State == verificationOffered || view.State == verificationSent {
			return nil
		}
		if !view.CanRequest {
			return ErrVerificationUnavailable
		}
		if err := offerWidgetVerification(ctx, tx, v, now); err != nil {
			return ErrVerificationUnavailable
		}
		view.State, view.CanRequest, view.ExpiresAt = verificationOffered, false, &v.Proof.ExpiresAt
		event = verificationActivity(c, model.SystemEventVerificationRequested, "A teammate requested email verification.")
		event.SenderUserID = &actor.UserID
		event.SenderDisplayName = &name
		return s.messageRepo.WithTx(tx).Create(ctx, event)
	})
	if err != nil {
		return EmailVerificationStatus{}, ErrVerificationUnavailable
	}
	if event != nil {
		s.publishVerificationChange(workspace, id, event)
	}
	return view, nil
}

func offerWidgetVerification(ctx context.Context, tx *gorm.DB, v *repository.VerificationContext, now time.Time) error {
	c := &v.Conversation
	if !matchingWidgetSession(c, v.Session, now) {
		return ErrVerificationUnavailable
	}
	if err := checkConversationEnvelope(ctx, tx, c.WorkspaceID, c.ID, []string{normalizedWidgetEmail(c.CustomerEmail)}, nil); err != nil {
		return ErrVerificationUnavailable
	}
	v.Proof = model.SupportEmailVerification{ConversationID: c.ID, WorkspaceID: c.WorkspaceID, SessionID: v.Session.ID,
		RequestID: uuid.NewString(), RecipientKey: verificationRecipientKey(c), State: verificationOffered, RequestedAt: now, ExpiresAt: now.Add(30 * time.Minute)}
	return nil
}

func verificationActivity(c *model.SupportConversation, kind, content string) *model.SupportMessage {
	return &model.SupportMessage{WorkspaceID: c.WorkspaceID, ConversationID: c.ID, SenderType: "system", MessageType: "system", IsInternal: true, Content: content, SystemEventType: &kind}
}

func (s *SupportInboxService) publishVerificationChange(ws, id string, activity *model.SupportMessage) {
	if s.wsPublisher == nil {
		return
	}
	if activity != nil {
		s.wsPublisher.Publish(websocket.SupportMessageEvent(ws, activity, ""))
	}
	// The socket only signals that a refetch is needed. The endpoint rechecks
	// ownership, even if several clients have the same conversation open.
	s.wsPublisher.Publish(websocket.Event{Entity: "support_conversation", EntityID: id, WorkspaceID: ws, Action: "email_verification"})
}
