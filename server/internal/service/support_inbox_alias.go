package service

import (
	"context"
	"errors"
	"net/mail"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/websocket"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrInboxAliasExists = repository.ErrInboxAliasExists
var ErrInboxAliasMailbox = errors.New("choose an active inbox in this workspace")
var ErrInboxAliasInvalid = errors.New("enter a valid email address")

// ListInboxAliases returns the addresses managed under inbox settings.
func (s *SupportInboxService) ListInboxAliases(ctx context.Context, workspaceID string) ([]model.SupportInboxAlias, error) {
	return s.emailRouteRepo.ListAliases(ctx, workspaceID)
}

// SaveInboxAlias creates or updates one exact recipient exclusion.
func (s *SupportInboxService) SaveInboxAlias(ctx context.Context, workspaceID, id string, req model.InboxAliasRequest) (*model.SupportInboxAlias, error) {
	value := strings.TrimSpace(req.Email)
	addr, err := mail.ParseAddress(value)
	if err != nil || addr.Address != value || len(value) > 254 {
		return nil, ErrInboxAliasInvalid
	}
	mailboxID, _, err := s.sanitizeMailboxSelection(ctx, workspaceID, req.MailboxID)
	if errors.Is(err, errMailboxUnavailable) {
		return nil, ErrInboxAliasMailbox
	}
	if err != nil {
		return nil, err
	}
	alias := &model.SupportInboxAlias{ID: id, WorkspaceID: workspaceID, MailboxID: mailboxID, Email: strings.ToLower(addr.Address)}
	if err := s.emailRouteRepo.SaveAlias(ctx, alias); err != nil {
		return nil, err
	}
	return alias, nil
}

// DeleteInboxAlias removes a configured alias.
func (s *SupportInboxService) DeleteInboxAlias(ctx context.Context, workspaceID, id string) error {
	return s.emailRouteRepo.DeleteAlias(ctx, workspaceID, id)
}

// Remove one recipient from the latest stored list, preserving concurrent additions.
func (s *SupportInboxService) removeConversationCC(ctx context.Context, conv *model.SupportConversation, email, actorID string) (*model.SupportConversation, error) {
	var previous []string
	err := s.conversationRepo.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("workspace_id = ? AND id = ?", conv.WorkspaceID, conv.ID).First(conv).Error; err != nil {
			return err
		}
		previous = conv.EmailCC
		conv.EmailCC = normalizeSupportEmailListExcluding(previous, email)
		if len(previous) == len(conv.EmailCC) {
			return nil
		}
		conv.EmailThreadParticipants = normalizedEmailAddressList(append([]string(conv.EmailThreadParticipants), email))
		return tx.Model(conv).Updates(map[string]any{"email_cc": conv.EmailCC, "email_thread_participants": conv.EmailThreadParticipants}).Error
	})
	if err != nil {
		return nil, err
	}
	if len(previous) != len(conv.EmailCC) {
		primary := derefString(conv.CustomerEmail)
		s.emitEmailRecipientsUpdatedSystemMessage(ctx, conv.WorkspaceID, conv.ID, actorID, primary, primary, previous, conv.EmailCC)
		if s.wsPublisher != nil {
			s.wsPublisher.Publish(websocket.Event{Action: "updated", Entity: "support_conversation", EntityID: conv.ID, WorkspaceID: conv.WorkspaceID, ActorID: actorID})
		}
	}
	return conv, nil
}

func (s *SupportInboxService) recipientExclusions(ctx context.Context, workspaceID string) ([]string, error) {
	if s.emailRouteRepo == nil {
		return nil, nil
	}
	return s.emailRouteRepo.RecipientExclusions(ctx, workspaceID)
}
