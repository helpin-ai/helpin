package service

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// supportCustomerNoticeTranslator puts a message into the customer's language.
// It returns the text unchanged whenever it cannot translate it.
type supportCustomerNoticeTranslator interface {
	TranslateCustomerNotice(ctx context.Context, workspaceID, conversationID, text, teamLanguage string) string
}

// SetCustomerNoticeTranslator lets handoff messages reach customers in their language.
func (s *SupportAIService) SetCustomerNoticeTranslator(translator supportCustomerNoticeTranslator) {
	s.noticeTranslator = translator
}

// handoffReplyContent writes the message the customer gets when the AI hands
// the conversation to the team. Chat uses the message for the handoff state.
// Email goes by business hours only, because an email reply comes later
// whoever is online now, and reads as an email.
func (s *SupportAIService) handoffReplyContent(
	ctx context.Context,
	conv *model.SupportConversation,
	settings model.SupportInboxSettings,
	availability supportAvailabilitySnapshot,
	handoffState, channel, update string,
	now time.Time,
) string {
	template := selectEscalationTemplate(settings, handoffState)
	if channel == "email" {
		template = selectEmailHandoffTemplate(settings, availability.IsWithinOfficeHours)
	}
	// Short phrase for the {reply_time} token. Do NOT use
	// availability.WidgetAvailability.ReplyTimeText — that is full-sentence copy
	// (and the offline branch sets it to the outside-hours message).
	replyTime := shortReplyTimePhrase(
		availability.WidgetAvailability.ReplyTimePreset,
		availability.WidgetAvailability.ReplyTimeMinutes,
	)
	var nextOpenText string
	if strings.Contains(template, "{next_open}") {
		nextOpenText = s.nextOpenForCustomer(ctx, conv, settings, now)
	}
	body := renderEscalationMessage(template, replyTime, nextOpenText)
	if update = strings.TrimSpace(update); update != "" {
		update = stripConversationPII(update, conv.CustomerEmail, conv.CustomerPhone)
	}
	if channel == "email" {
		return composeHandoffEmail(update, body)
	}
	if update != "" {
		return update + "\n\n" + body
	}
	return body
}

// A contact name may be an organization, handle or mailbox alias. Keep the
// acknowledgment neutral. The outbound renderer adds the support team name.
func composeHandoffEmail(update, body string) string {
	parts := []string{"Hi,"}
	if update != "" {
		parts = append(parts, update)
	}
	parts = append(parts, strings.TrimSpace(body), "Best regards,")
	return strings.Join(parts, "\n\n")
}

// translateHandoffReply puts the handoff message into the customer's language.
// The team writes these messages in its own language; the message goes out as
// written when the customer's language is unknown or the same, or when
// translation fails, so a handoff is never held back by it.
func (s *SupportAIService) translateHandoffReply(ctx context.Context, conv *model.SupportConversation, settings model.SupportInboxSettings, content string) string {
	if s.noticeTranslator == nil || conv == nil {
		return content
	}
	translateCtx, cancel := context.WithTimeout(ctx, supportHandoffTranslateTimeout)
	defer cancel()
	translated := s.noticeTranslator.TranslateCustomerNotice(translateCtx, conv.WorkspaceID, conv.ID, content, settings.DefaultAgentLanguage)
	if strings.TrimSpace(translated) == "" {
		slog.WarnContext(ctx, "handoff message translation came back empty; sending the original", "workspace_id", conv.WorkspaceID, "conversation_id", conv.ID)
		return content
	}
	return translated
}

// supportHandoffTranslateTimeout bounds how long a handoff waits for translation.
const supportHandoffTranslateTimeout = 20 * time.Second
