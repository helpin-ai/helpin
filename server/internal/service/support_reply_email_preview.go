package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/redis/go-redis/v9"

	"github.com/helpin-ai/helpin/server/internal/email"
	"github.com/helpin-ai/helpin/server/internal/model"
)

// Test emails let a teammate see a reply in their own inbox before sending it.
var (
	// ErrReplyEmailPreviewUnavailable means support email is not configured.
	ErrReplyEmailPreviewUnavailable = errors.New("support email is not configured")
	// ErrReplyTestEmailUnverified means the account email has not been verified.
	ErrReplyTestEmailUnverified = errors.New("verify your account email to send test emails")
	// ErrReplyTestEmailLimit means the daily test email limit is used up.
	ErrReplyTestEmailLimit = errors.New("daily test email limit reached")
	// ErrReplyTestEmailEmpty means the draft has no text and no files.
	ErrReplyTestEmailEmpty = errors.New("write a reply before sending a test")
	// ErrReplyEmailDraftInvalid means the draft is too large or its subject
	// has line breaks or is longer than a sent reply allows.
	ErrReplyEmailDraftInvalid = errors.New("reply draft is too large or has an invalid subject")
)

const (
	_replyTestEmailDailyLimit = 20
	_replyTestEmailSubject    = "[Test] "
	_replyEmailDraftMaxBytes  = 1_000_000
	_replyEmailDraftMaxFiles  = 100
)

// replyEmailDraft is one rendered reply email, before any recipients are added.
type replyEmailDraft struct {
	From        string
	FromAddress string
	FromName    string
	Subject     string
	HTML        string
	Text        string
	ConvTagged  bool
}

// PreviewReplyEmail renders a draft reply with the same code that sends it.
// It writes nothing.
func (s *SupportInboxService) PreviewReplyEmail(ctx context.Context, workspaceID, conversationID, userID string, req model.SupportReplyEmailPreviewRequest) (*model.SupportReplyEmailPreview, error) {
	conv, msg, err := s.replyEmailDraftMessage(ctx, workspaceID, conversationID, userID, req)
	if err != nil {
		return nil, err
	}
	// Files small enough to attach are sent as attachments, not links.
	msg.Attachments = previewEmailAttachments(msg.Attachments)
	draft, err := s.emailFallbackService.composeReplyEmail(ctx, conv, msg)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(msg.Attachments))
	for _, attachment := range msg.Attachments {
		if strings.TrimSpace(attachment.URL) == "" {
			names = append(names, attachment.FileName)
		}
	}
	return &model.SupportReplyEmailPreview{
		Subject: draft.Subject, From: draft.From,
		HTML: draft.HTML, Text: draft.Text, Attachments: names,
	}, nil
}

// SendReplyTestEmail emails a draft reply to the signed-in teammate's own
// verified address. It records no message and no email log, so the
// conversation's subject and threading are unchanged.
func (s *SupportInboxService) SendReplyTestEmail(ctx context.Context, workspaceID, conversationID, userID string, req model.SupportReplyEmailPreviewRequest) (*model.SupportReplyTestEmailResult, error) {
	requestedAt := time.Now().UTC()
	if strings.TrimSpace(req.Content) == "" && len(req.AttachmentIDs) == 0 {
		return nil, ErrReplyTestEmailEmpty
	}
	if s.userRepo == nil {
		return nil, ErrReplyEmailPreviewUnavailable
	}
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("load user: %w", err)
	}
	if user == nil || user.EmailVerifiedAt == nil || strings.TrimSpace(user.Email) == "" {
		return nil, ErrReplyTestEmailUnverified
	}
	conv, msg, err := s.replyEmailDraftMessage(ctx, workspaceID, conversationID, userID, req)
	if err != nil {
		return nil, err
	}
	fallback := s.emailFallbackService
	if !fallback.ReplyDeliveryAvailable() {
		return nil, ErrReplyEmailPreviewUnavailable
	}
	// Pauses and recipient blocks apply to test emails too. Check before using
	// up a daily slot, and again right before the send.
	if err := s.checkDirectSupportEmail(ctx, workspaceID, conv.ID, user.Email, nil); err != nil {
		return nil, err
	}
	remaining, err := fallback.takeReplyTestEmailSlot(ctx, userID)
	if err != nil {
		return nil, err
	}
	prepared, attachments := fallback.prepareEmailAttachments(ctx, []model.SupportMessage{msg})
	msg = prepared[0]
	draft, err := fallback.composeReplyEmail(ctx, conv, msg)
	if err != nil {
		return nil, err
	}
	if err := s.checkDirectSupportEmail(ctx, workspaceID, conv.ID, user.Email, &requestedAt); err != nil {
		return nil, err
	}
	if err := fallback.sendReplyTestEmail(ctx, conv, draft, attachments, user.Email); err != nil {
		return nil, err
	}
	fallback.logger.InfoContext(ctx, "support reply test email sent",
		"workspace_id", workspaceID, "conversation_id", conv.ID, "user_id", userID)
	return &model.SupportReplyTestEmailResult{SentTo: user.Email, RemainingToday: remaining}, nil
}

func (s *SupportInboxService) replyEmailDraftMessage(ctx context.Context, workspaceID, conversationID, userID string, req model.SupportReplyEmailPreviewRequest) (*model.SupportConversation, model.SupportMessage, error) {
	if !validReplyEmailDraftSize(req) {
		return nil, model.SupportMessage{}, ErrReplyEmailDraftInvalid
	}
	if s.emailFallbackService == nil {
		return nil, model.SupportMessage{}, ErrReplyEmailPreviewUnavailable
	}
	// Same inbox access rules as sending a reply: a member who cannot open the
	// conversation cannot preview or test-send into it either.
	conv, err := s.loadConversationAccessible(ctx, workspaceID, conversationID)
	if err != nil {
		return nil, model.SupportMessage{}, err
	}
	if conv == nil || conv.WorkspaceID != workspaceID {
		return nil, model.SupportMessage{}, ErrSupportInboxClearNotFound
	}
	msg := model.SupportMessage{
		WorkspaceID: workspaceID, ConversationID: conv.ID, SenderType: "user",
		Content: strings.TrimSpace(req.Content), MessageType: "reply", Metadata: "{}",
	}
	if s.userRepo != nil {
		if user, err := s.userRepo.GetByID(ctx, userID); err == nil && user != nil {
			name := strings.TrimSpace(user.FullName)
			msg.SenderDisplayName = &name
		}
	}
	msg.Metadata = replyEmailDraftMetadata(conv, req)
	if len(req.AttachmentIDs) > 0 && s.attachmentService != nil {
		attachments, err := s.attachmentService.PendingReplyAttachments(ctx, workspaceID, conv.ID, userID, req.AttachmentIDs)
		if err != nil {
			return nil, model.SupportMessage{}, err
		}
		msg.Attachments = attachments
	}
	return conv, msg, nil
}

// composeReplyEmail builds the From line, subject and bodies exactly as a
// sent reply would have them.
func (s *EmailFallbackService) composeReplyEmail(ctx context.Context, conv *model.SupportConversation, msg model.SupportMessage) (*replyEmailDraft, error) {
	settings, err := s.loadSettings(ctx, conv.WorkspaceID)
	if err != nil {
		return nil, err
	}
	workspace, err := s.workspaceRepo.GetByID(ctx, conv.WorkspaceID)
	if err != nil {
		return nil, err
	}
	workspaceName := replyEmailWorkspaceName(settings, workspace)
	agentName := "Support"
	if name := strings.TrimSpace(derefString(msg.SenderDisplayName)); name != "" {
		agentName = name
	}
	draft := &replyEmailDraft{FromName: fmt.Sprintf("%s - %s", agentName, workspaceName)}
	if s.emailClient != nil {
		outbound := s.resolveOutboundFromAddress(ctx, conv)
		draft.FromAddress = outbound.Email
		draft.ConvTagged = outbound.Source == "verified_fallback_sender"
	}
	draft.From = fmt.Sprintf("%s <%s>", draft.FromName, draft.FromAddress)
	if draft.Subject, err = s.buildSubject(ctx, conv, []model.SupportMessage{msg}); err != nil {
		return nil, err
	}
	chatLink := ""
	if msg.CustomerChatVisible() {
		if chatLink, err = s.buildChatLink(ctx, conv); err != nil {
			s.logger.WarnContext(ctx, "reply email preview chat link unavailable",
				"error", err, "workspace_id", conv.WorkspaceID, "conversation_id", conv.ID)
		}
	}
	draft.HTML, draft.Text = s.renderBodies([]model.SupportMessage{msg}, agentName, workspaceName, chatLink, "")
	return draft, nil
}

func (s *EmailFallbackService) takeReplyTestEmailSlot(ctx context.Context, userID string) (int, error) {
	if s.redis == nil {
		return _replyTestEmailDailyLimit, nil
	}
	key := "helpin:support:reply-test-email:" + userID + ":" + s.now().UTC().Format("20060102")
	// Count and set the expiry in one transaction, so the key can never be
	// left without an expiry.
	var incr *redis.IntCmd
	if _, err := s.redis.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
		incr = pipe.Incr(ctx, key)
		pipe.Expire(ctx, key, 25*time.Hour)
		return nil
	}); err != nil {
		return 0, fmt.Errorf("count test emails: %w", err)
	}
	count := incr.Val()
	if count > _replyTestEmailDailyLimit {
		return 0, ErrReplyTestEmailLimit
	}
	return _replyTestEmailDailyLimit - int(count), nil
}

// sendReplyTestEmail sends to the teammate only. Reply-To is the teammate, and
// a conversation-tagged sender is swapped for the plain one, so a reply to the
// test never lands in the customer's conversation.
func (s *EmailFallbackService) sendReplyTestEmail(ctx context.Context, conv *model.SupportConversation, draft *replyEmailDraft, attachments []email.Attachment, to string) error {
	from, fromAddress := draft.From, draft.FromAddress
	if draft.ConvTagged {
		fromAddress = strings.TrimSpace(s.emailClient.FromEmail())
		from = fmt.Sprintf("%s <%s>", draft.FromName, fromAddress)
	}
	headers := []email.EmailHeader{
		{Name: "Auto-Submitted", Value: "auto-generated"},
		{Name: "X-Helpin-Test", Value: "reply-preview"},
	}
	_, _, _, err := s.sendFallbackEmailWithSenderFallback(ctx, conv.WorkspaceID, "", from, fromAddress, draft.FromName,
		to, _replyTestEmailSubject+draft.Subject, draft.HTML, draft.Text, to, headers, attachments, supportMessageEmailRecipients{})
	if err != nil {
		return fmt.Errorf("send test email: %w", err)
	}
	return nil
}

// replyEmailDraftMetadata stores the delivery choice the way a sent reply
// does, so subject and chat-link rules match.
func replyEmailDraftMetadata(conv *model.SupportConversation, req model.SupportReplyEmailPreviewRequest) string {
	values := map[string]any{}
	mode := strings.TrimSpace(req.DeliveryMode)
	if mode != "" {
		values["delivery_mode"] = mode
	}
	if mode == model.SupportDeliveryEmailOnly || mode == model.SupportDeliveryChatAndEmail {
		subject := strings.TrimSpace(conv.Subject)
		if req.EmailSubject != nil {
			subject = strings.TrimSpace(*req.EmailSubject)
		}
		if subject == "" {
			subject = "Support conversation"
		}
		values["email_subject"] = subject
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return "{}"
	}
	return string(encoded)
}

// previewEmailAttachments marks the files a send would attach, without
// downloading them.
func previewEmailAttachments(attachments []model.SupportAttachmentPayload) []model.SupportAttachmentPayload {
	result := make([]model.SupportAttachmentPayload, len(attachments))
	copy(result, attachments)
	var total int64
	for i := range result {
		if isSupportEmailAttachmentCandidate(result[i], total) {
			total += result[i].FileSize
			result[i].URL = ""
		}
	}
	return result
}

// validReplyEmailDraftSize applies the sent-reply subject rules, except that
// an empty subject is allowed while the teammate is still typing it.
func validReplyEmailDraftSize(req model.SupportReplyEmailPreviewRequest) bool {
	if len(req.Content) > _replyEmailDraftMaxBytes || len(req.AttachmentIDs) > _replyEmailDraftMaxFiles {
		return false
	}
	if req.EmailSubject == nil {
		return true
	}
	subject := *req.EmailSubject
	return !strings.ContainsFunc(subject, unicode.IsControl) &&
		utf8.RuneCountInString(strings.TrimSpace(subject)) <= 500
}

func replyEmailWorkspaceName(settings model.SupportInboxSettings, workspace *model.Workspace) string {
	name := strings.TrimSpace(settings.EmailFallbackFromName)
	if name == "" && workspace != nil {
		name = strings.TrimSpace(workspace.Name)
	}
	if name == "" {
		name = "Helpin Support"
	}
	return name
}
