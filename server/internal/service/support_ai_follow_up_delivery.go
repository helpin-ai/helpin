package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

// prepareSupportFollowUp runs under WithEpisode before assessment, after each
// external decision and before advancing a waiting sequence. An empty channel
// means the caller must stop, even if the state change succeeded.
func prepareSupportFollowUp(ctx context.Context, tx *gorm.DB, conv *model.SupportConversation, e *model.SupportAIFollowUp, settings model.SupportInboxSettings, now time.Time) (string, error) {
	cancel := func(reason string) (string, error) {
		return "", finishFollowUpRow(tx, e, "cancelled", reason, now)
	}
	source, err := repository.NewSupportMessageRepository(tx).GetByID(ctx, e.SourceMessageID)
	if err != nil {
		return "", err
	}
	if source == nil || source.WorkspaceID != conv.WorkspaceID || source.ConversationID != conv.ID || source.IsInternal || source.SenderType != "ai" || conv.AnonymizedAt != nil {
		return cancel("conversation_changed")
	}
	if stopped, err := repository.NewSupportMessageRepository(tx).ScreeningInterrupted(ctx, source); err != nil {
		return "", err
	} else if stopped {
		return cancel("conversation_changed")
	}
	channel := model.SupportAIReplyChannel(conv, source)
	if source.DeliveryMode() == model.SupportDeliveryEmailOnly {
		channel = "email"
	}
	if !supportFollowUpEligible(conv, e, settings, channel) {
		return cancel("conversation_changed")
	}
	if channel != "email" {
		return channel, nil
	}

	// Rebuild the current audience, including merged recipients, without
	// changing the conversation's stored identity or copying any earlier BCC.
	current, err := mergedDeliveryConversation(ctx, repository.NewSupportConversationRepository(tx), conv)
	if err != nil {
		return "", err
	}
	if !settings.EmailFallbackEnabled {
		return cancel("follow_up_email_held")
	}
	if strings.TrimSpace(derefString(conv.CustomerEmail)) == "" || explicitRecipientChanged(*source, current) != "" {
		return cancel("follow_up_recipient_changed")
	}
	conv.MergeEmailRecipients = current.MergeEmailRecipients
	acceptedAt, failure, err := followUpReceipt(ctx, tx, conv, source, source.CreatedAt, true)
	if err != nil {
		return "", err
	}
	// Older releases scheduled work before the provider had accepted the
	// answer. Defer that work without launching a run or consuming retries.
	if failure == "follow_up_delivery_unconfirmed" && e.Status == "scheduled" && source.CreatedAt.After(now.Add(-30*24*time.Hour)) {
		return "", tx.Model(e).Updates(map[string]any{"lease_until": now.Add(15 * time.Minute), "reason": failure, "updated_at": now}).Error
	}
	if failure != "" {
		return cancel(failure)
	}
	if e.Status == "scheduled" && acceptedAt.After(e.CreatedAt) {
		due := acceptedAt.Add(time.Duration(settings.AIFollowUpDelayHours) * time.Hour)
		if now.Before(due) {
			return "", tx.Model(e).Updates(map[string]any{"due_at": due, "lease_until": nil, "reason": "", "updated_at": now}).Error
		}
	}

	// A receipt for the first reminder can turn into a bounce while the
	// final notice is queued or before an otherwise eligible closure.
	if e.SecondMessageID != nil {
		if e.SentMessageID == nil || e.SentAt == nil {
			return cancel("follow_up_delivery_unconfirmed")
		}
		_, failure, err := supportFollowUpDeliveryTime(ctx, tx, conv, *e.SentMessageID, *e.SentAt)
		if err != nil {
			return "", err
		}
		if failure != "" {
			return cancel(failure)
		}
	}
	req := model.CreateMessageRequest{DeliveryMode: model.SupportDeliveryEmailOnly}
	err = checkQueuedReplyPolicy(ctx, tx, current, req, &e.CreatedAt)
	switch {
	case err == nil:
		return channel, nil
	case errors.Is(err, ErrEmailRecipientBlocked), errors.Is(err, ErrDeliveryUnavailable),
		errors.Is(err, errInvalidRecipient), errors.Is(err, errTooManyRecipients):
		return cancel("follow_up_recipient_blocked")
	case errors.Is(err, ErrEmailSendingPaused), errors.Is(err, errEmailHeld):
		return cancel("follow_up_email_held")
	default:
		// Throttling and failed lookups may clear. Roll back and let the
		// existing lease expire without making an assessment or sending mail.
		return "", err
	}
}

func supportFollowUpDeliveryTime(ctx context.Context, tx *gorm.DB, conv *model.SupportConversation, messageID string, sentAt time.Time) (time.Time, string, error) {
	message, err := repository.NewSupportMessageRepository(tx).GetByID(ctx, messageID)
	if err != nil {
		return sentAt, "", err
	}
	if message == nil || message.WorkspaceID != conv.WorkspaceID || message.ConversationID != conv.ID || message.IsInternal || message.SenderType != "ai" {
		return sentAt, "follow_up_delivery_unconfirmed", nil
	}
	requiresEmail := model.SupportAIReplyChannel(conv, message) != "chat" || message.DeliveryMode() == model.SupportDeliveryEmailOnly
	return followUpReceipt(ctx, tx, conv, message, sentAt, requiresEmail)
}

func followUpReceipt(ctx context.Context, tx *gorm.DB, conv *model.SupportConversation, message *model.SupportMessage, sentAt time.Time, requiresEmail bool) (time.Time, string, error) {
	if requiresEmail {
		if explicitRecipientChanged(*message, conv) != "" {
			return sentAt, "follow_up_delivery_failed", nil
		}
		switch explicitDeliveryMetadata(*message).Status {
		case "blocked", "failed", "bounced", "spam_complaint":
			return sentAt, "follow_up_delivery_failed", nil
		case "checking":
			return sentAt, "follow_up_delivery_unconfirmed", nil
		}
	}
	logs, err := repository.NewSupportEmailLogRepository(tx).FollowUpReceipts(ctx, conv.WorkspaceID, conv.ID, message.ID)
	if err != nil {
		return sentAt, "", err
	}
	accepted, otherRecipient := !requiresEmail, false
	for _, log := range logs {
		if log.BouncedAt != nil || log.Status == "blocked" || log.Status == "failed" || log.Status == "bounced" || log.Status == "spam_complaint" {
			return sentAt, "follow_up_delivery_failed", nil
		}
		if log.Status != "sent" && log.Status != "delivered" && log.Status != "opened" {
			continue
		}
		if requiresEmail && (strings.TrimSpace(log.ToEmail) == "" || !strings.EqualFold(strings.TrimSpace(log.ToEmail), strings.TrimSpace(derefString(conv.CustomerEmail)))) {
			otherRecipient = true
			continue
		}
		accepted = true
		if log.CreatedAt.After(sentAt) {
			sentAt = log.CreatedAt
		}
		if log.DeliveredAt != nil && log.DeliveredAt.After(sentAt) {
			sentAt = *log.DeliveredAt
		}
	}
	if !accepted {
		if otherRecipient {
			return sentAt, "follow_up_delivery_failed", nil
		}
		return sentAt, "follow_up_delivery_unconfirmed", nil
	}
	return sentAt, "", nil
}

// The outbox can run long after the AI committed its reminder. The caller
// holds the routing and conversation locks through the provider call.
func allowFollowUpDispatch(ctx context.Context, tx *gorm.DB, conv *model.SupportConversation, pending []model.SupportMessage, episodeID string, now time.Time) (bool, error) {
	if len(pending) != 1 || pending[0].SenderType != "ai" || pending[0].WorkspaceID != conv.WorkspaceID || pending[0].ConversationID != conv.ID {
		return false, nil
	}
	e, err := repository.NewSupportFollowUpRepository(tx).Latest(ctx, conv.WorkspaceID, conv.ID)
	if err != nil || e == nil || e.ID != episodeID || e.Status != "waiting" {
		return false, err
	}
	expected := e.SentMessageID
	if e.SecondMessageID != nil {
		expected = e.SecondMessageID
	}
	if pending[0].ID != derefString(expected) {
		return false, nil
	}
	inst, err := repository.NewSupportInboxInstallationRepository(tx).GetByWorkspace(ctx, conv.WorkspaceID)
	if err != nil || inst == nil || !inst.Active {
		return false, err
	}
	if err := repository.LoadSupportMailboxAIPolicy(tx, conv); err != nil {
		return false, err
	}
	channel, err := prepareSupportFollowUp(ctx, tx, conv, e, parseSettings(inst.Settings), now)
	return channel != "", err
}
