package service

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/helpin-ai/helpin/server/internal/email"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

const SupportEmailLinkCooldown = 5 * time.Minute

var ErrSupportEmailLinkLimited = errors.New("attachment link recently requested")

func (g *supportEmailAttachmentGrant) delivery(ctx context.Context, repo *repository.SupportAttachmentRepository, token string) (*model.SupportEmailLog, error) {
	log, err := repo.EmailLinkDelivery(ctx, g.WorkspaceID, g.ConversationID, g.MessageID, g.DeliveryID, supportEmailDownloadPath+token)
	if err != nil {
		return nil, err
	}
	if log == nil {
		return nil, ErrSupportAttachmentNotFound
	}
	return log, nil
}

// RequestEmailAttachmentLink can only mail the original recipient. A forwarded
// or expired link never authorizes a download or a change of destination.
func (s *SupportInboxService) RequestEmailAttachmentLink(ctx context.Context, token string) error {
	if s == nil || !s.emailFallbackService.ReplyDeliveryAvailable() {
		return ErrDeliveryUnavailable
	}
	return s.emailFallbackService.renewAttachmentLink(ctx, token)
}

func (s *EmailFallbackService) renewAttachmentLink(ctx context.Context, token string) error {
	files := s.attachmentService
	grant, err := files.emailGrant(token)
	if err != nil {
		return err
	}
	if files.emailLinks.now().Unix() < grant.ExpiresAt {
		return ErrSupportAttachmentNotFound
	}
	if _, err := files.verifyEmailFile(ctx, grant); err != nil {
		return err
	}
	settings, err := s.loadSettings(ctx, grant.WorkspaceID)
	if err != nil {
		return err
	}
	if !settings.EmailFallbackEnabled {
		return ErrSupportAttachmentNotFound
	}
	conv, err := s.findConversationByID(ctx, grant.ConversationID)
	if err != nil {
		return err
	}
	if conv == nil || conv.WorkspaceID != grant.WorkspaceID {
		return ErrSupportAttachmentNotFound
	}
	// Resolve mailbox configuration before taking the dispatch locks.
	from := s.resolveOutboundFromAddress(ctx, conv)
	replyTo := s.resolveConversationReplyTo(ctx, conv, "Support")
	requestedAt := time.Now().UTC()
	return s.convRepo.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := repository.LockSupportRouting(tx, grant.WorkspaceID); err != nil {
			return err
		}
		var current model.SupportConversation
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("workspace_id = ? AND id = ?", grant.WorkspaceID, grant.ConversationID).First(&current).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrSupportAttachmentNotFound
		}
		if err != nil {
			return err
		}
		if derefString(current.MailboxID) != derefString(conv.MailboxID) {
			return ErrSupportAttachmentNotFound
		}
		// Deletion, merging and edits to the primary address may race the POST.
		repo := repository.NewSupportAttachmentRepository(tx)
		if _, err := grant.file(ctx, repo); err != nil {
			return err
		}
		original, err := grant.delivery(ctx, repo, token)
		if err != nil {
			return err
		}
		grant.DeliveryID = original.ID
		to := strings.TrimSpace(original.ToEmail)
		if err := s.allowAttachmentRenewal(ctx, tx, grant, to, from.Email, replyTo, requestedAt); err != nil {
			return err
		}
		return s.sendAttachmentRenewal(ctx, tx, grant, from, to, replyTo)
	})
}

func (s *EmailFallbackService) allowAttachmentRenewal(ctx context.Context, tx *gorm.DB, grant *supportEmailAttachmentGrant, to, from, replyTo string, requestedAt time.Time) error {
	excluded, err := repository.NewSupportEmailRouteRepository(tx).RecipientExclusions(ctx, grant.WorkspaceID)
	if err != nil {
		return err
	}
	excluded = append(excluded, from, s.emailClient.FromEmail(), replyTo)
	if len(normalizeSupportEmailListExcluding([]string{to}, excluded...)) == 0 {
		return ErrSupportAttachmentNotFound
	}
	if err := checkConversationEnvelope(ctx, tx, grant.WorkspaceID, grant.ConversationID, []string{to}, &requestedAt); err != nil {
		if errors.Is(err, ErrEmailRecipientBlocked) {
			return ErrSupportAttachmentNotFound
		}
		return err
	}
	// All generations of this link share a cooldown across workers. Keep the
	// reservation even on an ambiguous provider response to avoid duplicate mail.
	key := "support:attachment:renew:" + deliveryID(grant.WorkspaceID, grant.AttachmentID, strings.ToLower(to))
	allowed, err := s.redis.SetNX(ctx, key, "1", SupportEmailLinkCooldown).Result()
	if err != nil {
		return err
	}
	if !allowed {
		return ErrSupportEmailLinkLimited
	}
	return nil
}

func (s *EmailFallbackService) sendAttachmentRenewal(ctx context.Context, tx *gorm.DB, grant *supportEmailAttachmentGrant, from SupportOutboundFromAddressResult, to, replyTo string) error {
	link, expiry, err := s.attachmentService.emailLinks.seal(*grant)
	if err != nil {
		return err
	}
	const subject = "Your new attachment link"
	const intro = "Here’s the new download link requested for an attachment in your support conversation."
	const note = "If you didn’t request this link, you can ignore this email."
	deadline := "This link expires on " + formatSupportTranscriptTimestamp(expiry) + "."
	htmlBody := `<p>` + intro + `</p><p><a href="` + html.EscapeString(link) + `">Open attachment</a></p><p>` + deadline + `</p><p>` + note + `</p>`
	textBody := intro + "\n\n" + link + "\n\n" + deadline + "\n\n" + note
	id := uuid.NewString()
	messageID := fmt.Sprintf("<helpin-%s@%s>", id, s.replyDomain)
	headers := []email.EmailHeader{
		{Name: "Message-ID", Value: messageID},
		{Name: "Auto-Submitted", Value: "auto-generated"},
	}
	providerID, sender, fallback, err := s.sendFallbackEmailWithSenderFallback(ctx, grant.WorkspaceID,
		grant.ConversationID, "Support <"+from.Email+">", from.Email, "Support", to, subject,
		htmlBody, textBody, replyTo, headers, nil, supportMessageEmailRecipients{})
	if err != nil {
		return err
	}
	if strings.TrimSpace(providerID) == "" {
		return email.ErrAcceptanceUnknown
	}
	if fallback != "" {
		from.Source = "verified_fallback_sender"
	}
	// Count the accepted envelope for delivery policy and webhook processing.
	// This is not a second delivery of the reply. Do not copy its message IDs,
	// body, CC, BCC or the new download credential into delivery history.
	return s.emailLogRepo.WithTx(tx).Create(ctx, &model.SupportEmailLog{
		ID: id, WorkspaceID: grant.WorkspaceID, ConversationID: grant.ConversationID,
		Direction: "outbound", FromEmail: sender, FromDisplayName: "Support", FromSource: from.Source,
		FromFallbackReason: fallback, ToEmail: to, ReplyTo: replyTo, Subject: subject,
		RFCMessageID: messageID, PostmarkMessageID: &providerID, Status: "sent",
	})
}
