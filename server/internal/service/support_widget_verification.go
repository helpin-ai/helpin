package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

// WidgetVerificationView is a visitor-only projection. A shared conversation
// never conveys the right to verify a second session.
type WidgetVerificationView struct {
	State       string     `json:"state"`
	RequestID   string     `json:"request_id,omitempty"`
	MaskedEmail string     `json:"masked_email,omitempty"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	ResendAt    *time.Time `json:"resend_at,omitempty"`
	Issue       string     `json:"issue,omitempty"`
}

// WidgetVerificationAction deliberately accepts no destination or message body.
type WidgetVerificationAction struct {
	SessionToken string `json:"session_token"`
	RequestID    string `json:"request_id"`
	Action       string `json:"action"`
	Code         string `json:"code"`
}

func widgetVerificationView(v *repository.VerificationContext, now time.Time) WidgetVerificationView {
	p := v.Proof
	state := currentVerification(v, now)
	if state == verificationExpired && (p.State != verificationSent && p.State != verificationOffered || now.Sub(p.ExpiresAt) >= 10*time.Minute) {
		return WidgetVerificationView{State: verificationNone}
	}
	switch state {
	case verificationOffered, verificationSent, verificationLocked, verificationDone, verificationExpired, verificationSkipped:
	default:
		return WidgetVerificationView{State: verificationNone}
	}
	name, domain, _ := strings.Cut(normalizedWidgetEmail(v.Conversation.CustomerEmail), "@")
	if name == "" || domain == "" {
		return WidgetVerificationView{State: verificationNone}
	}
	view := WidgetVerificationView{State: state, RequestID: p.RequestID, MaskedEmail: string([]rune(name)[0]) + "•••@" + domain, ExpiresAt: &p.ExpiresAt}
	if p.Sends < verificationSendLimit {
		next := now
		if p.LastSentAt != nil {
			next = p.LastSentAt.Add(time.Minute)
		}
		view.ResendAt = &next
	}
	return view
}

func verificationMAC(secret, code string, p *model.SupportEmailVerification) string {
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "support-widget-otp-v1\x00%s\x00%s\x00%s\x00%s\x00%s\x00%d\x00%s", p.WorkspaceID, p.ConversationID, p.SessionID, p.RequestID, p.RecipientKey, p.Sends, code)
	return hex.EncodeToString(mac.Sum(nil))
}

func prepareWidgetCode(ctx context.Context, tx *gorm.DB, v *repository.VerificationContext, now time.Time, secret string) (string, error) {
	p := &v.Proof
	if p.Sends >= verificationSendLimit || p.LastSentAt != nil && now.Sub(*p.LastSentAt) < time.Minute {
		return "", ErrVerificationUnavailable
	}
	c := &v.Conversation
	if err := checkConversationEnvelope(ctx, tx, c.WorkspaceID, c.ID, []string{normalizedWidgetEmail(c.CustomerEmail)}, &now); err != nil {
		return "", ErrVerificationUnavailable
	}
	allowed, err := repository.ReserveVerificationSend(tx, c.WorkspaceID, p.RecipientKey, now)
	if err != nil || !allowed {
		return "", ErrVerificationUnavailable
	}
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}
	code := fmt.Sprintf("%06d", n.Int64())
	p.Sends++
	p.LastSentAt = &now
	p.CodeMAC = verificationMAC(secret, code, p)
	p.State = verificationSent
	p.ExpiresAt = now.Add(10 * time.Minute)
	return code, nil
}

func applyWidgetCode(p *model.SupportEmailVerification, secret, code string, now time.Time) string {
	if p.State != verificationSent || len(code) != 6 || p.CodeMAC == "" || !p.ExpiresAt.After(now) {
		return "invalid"
	}
	if !hmac.Equal([]byte(verificationMAC(secret, code, p)), []byte(p.CodeMAC)) {
		p.Attempts++
		if p.Attempts >= 5 {
			p.CodeMAC = ""
			p.State = verificationLocked
			p.ExpiresAt = now.Add(30 * time.Minute)
			return "locked"
		}
		return "invalid"
	}
	p.CodeMAC = ""
	p.State = verificationDone
	p.VerifiedAt = &now
	p.ExpiresAt = now.Add(24 * time.Hour)
	return ""
}

// WidgetEmailVerification runs the session-bound visitor flow. Status reads
// neither refresh session expiry nor consume a send or an attempt.
func (s *SupportInboxService) WidgetEmailVerification(ctx context.Context, id string, in WidgetVerificationAction) (WidgetVerificationView, error) {
	empty := WidgetVerificationView{State: verificationNone}
	if in.SessionToken == "" || id == "" {
		return empty, ErrVerificationUnavailable
	}
	session, err := s.sessionRepo.GetByToken(ctx, in.SessionToken)
	if err != nil || session == nil || session.RevokedAt != nil || !session.ExpiresAt.After(time.Now()) || derefString(session.ConversationID) != id {
		return empty, ErrVerificationUnavailable
	}
	ws := session.WorkspaceID
	if in.Action == "status" {
		v, err := s.conversationRepo.VerificationForConversation(ctx, ws, id, false)
		if err != nil || v.Session == nil || session.ID != v.Session.ID || v.Proof.SessionID != session.ID {
			return empty, nil
		}
		return widgetVerificationView(v, time.Now().UTC()), nil
	}
	if in.RequestID == "" {
		return empty, ErrVerificationUnavailable
	}
	inst, err := s.installationRepo.GetByWorkspace(ctx, ws)
	otpKey := s.installationRepo.OTPKey()
	if err != nil || inst == nil || !inst.Active || otpKey == "" {
		return empty, ErrVerificationUnavailable
	}
	var view WidgetVerificationView
	var event *model.SupportMessage
	var code, address string
	var resumeSource string
	err = s.conversationRepo.ChangeVerification(ctx, ws, id, func(tx *gorm.DB, v *repository.VerificationContext) error {
		now := time.Now().UTC()
		p, c := &v.Proof, &v.Conversation
		state := currentVerification(v, now)
		if session.ID != p.SessionID || in.RequestID != p.RequestID || v.Session == nil || v.Session.SessionToken != in.SessionToken ||
			(state != verificationSent && state != verificationOffered) {
			return ErrVerificationUnavailable
		}
		issue := ""
		switch in.Action {
		case "send":
			state, err := s.verificationStatus(ctx, tx, v, now)
			if err != nil || state.blocked || state.Guidance == requireSignIn || !s.verifySenderAvailable(c) {
				return ErrVerificationUnavailable
			}
			address = normalizedWidgetEmail(c.CustomerEmail)
			code, err = prepareWidgetCode(ctx, tx, v, now, otpKey)
			if err != nil {
				return err
			}
		case "verify":
			if state != verificationSent {
				return ErrVerificationUnavailable
			}
			issue = applyWidgetCode(p, otpKey, in.Code, now)
			if issue == "" {
				event = verificationActivity(c, model.SystemEventEmailVerified, "The visitor verified their email.")
			}
		case "skip":
			p.State, p.CodeMAC = verificationSkipped, ""
			event = verificationActivity(c, model.SystemEventVerificationSkipped, "The visitor chose to continue in chat.")
		default:
			return ErrVerificationUnavailable
		}
		if event != nil {
			if err := s.messageRepo.WithTx(tx).Create(ctx, event); err != nil {
				return err
			}
		}
		view = widgetVerificationView(v, now)
		view.Issue = issue
		resumeSource, err = queueWidgetVerificationResult(ctx, tx, v)
		return err
	})
	if err != nil {
		return empty, ErrVerificationUnavailable
	}
	if code != "" {
		if err := s.emailFallbackService.emailClient.SendWidgetEmailCode(ctx, address, code); err != nil {
			s.invalidateFailedCode(ctx, ws, id, in.RequestID, otpKey, code)
			return empty, ErrVerificationUnavailable
		}
	}
	if view.Issue != "invalid" {
		s.publishVerificationChange(ws, id, event)
	}
	s.notifyVerificationReady(ctx, ws, id, resumeSource)
	return view, nil
}

// Queue only the final transition made by the widget. Staff invitations and
// intermediate attempts have no outstanding AI question to answer.
func queueWidgetVerificationResult(ctx context.Context, tx *gorm.DB, v *repository.VerificationContext) (string, error) {
	p := v.Proof
	if p.AISourceMessageID == nil || (p.State != verificationDone && p.State != verificationSkipped && p.State != verificationLocked) {
		return "", nil
	}
	ready, err := repository.NewAIMessageProcessingRepository(tx).QueueVerificationResult(ctx, &v.Conversation, p)
	if !ready || err != nil {
		return "", err
	}
	return *p.AISourceMessageID, nil
}

func (s *SupportInboxService) notifyVerificationReady(ctx context.Context, ws, id, source string) {
	if source != "" && s.supportAIService != nil && s.supportAIService.verificationReady != nil {
		s.supportAIService.verificationReady(ctx, ws, id, source)
	}
}

// Roll back only the failed generation, retaining attempt and send budgets.
func (s *SupportInboxService) invalidateFailedCode(parent context.Context, ws, id, request, secret, code string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 3*time.Second)
	defer cancel()
	var resumeSource string
	err := s.conversationRepo.ChangeVerification(ctx, ws, id, func(tx *gorm.DB, v *repository.VerificationContext) error {
		p := &v.Proof
		if p.RequestID != request || p.State != verificationSent || p.CodeMAC != verificationMAC(secret, code, p) {
			return ErrVerificationUnavailable
		}
		p.State, p.CodeMAC = verificationOffered, ""
		if p.Sends >= verificationSendLimit {
			p.State = verificationLocked
		}
		var err error
		resumeSource, err = queueWidgetVerificationResult(ctx, tx, v)
		return err
	})
	s.publishVerificationChange(ws, id, nil)
	if err == nil {
		s.notifyVerificationReady(ctx, ws, id, resumeSource)
	}
}
