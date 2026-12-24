package service

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

// ErrInvalidScreeningReview indicates an invalid selection or outcome.
var ErrInvalidScreeningReview = errors.New("invalid screening review")

func screeningReviewer(ctx context.Context, workspace string, permission authorization.Permission) *authorization.Actor {
	actor := supportActorFromContext(ctx, workspace)
	if actor == nil || workspace == "" || actor.UserID == "" || actor.WorkspaceMemberID == "" ||
		actor.Status != model.WorkspaceMemberStatusActive || authorization.GetSupportAgentScope(ctx) != nil ||
		!authorization.NewRBACEngine().Can(actor.Role, permission) {
		return nil
	}
	return actor
}

// ReviewSupportMessages records a correction on a bounded selection. It never
// runs a command, changes recipients, publishes a reply or requeues a turn.
func (s *SupportInboxService) ReviewSupportMessages(ctx context.Context, workspace, conversation string, ids []string, resolution string) error {
	actor := screeningReviewer(ctx, workspace, authorization.PermSupportEdit)
	if actor == nil {
		return ErrSupportConversationUnavailable
	}
	if len(ids) < 1 || len(ids) > 100 || (resolution != "legitimate" && resolution != "unwanted") {
		return ErrInvalidScreeningReview
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id == "" || seen[id] {
			return ErrInvalidScreeningReview
		}
		seen[id] = true
	}
	err := s.conversationRepo.RecordScreeningReview(ctx, workspace, conversation, actor.UserID, actor.WorkspaceMemberID, actor.Role, ids, resolution)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrSupportConversationUnavailable
	}
	return err
}

// SupportScreeningCounts returns seven days of inbox outcomes for visible mailboxes.
func (s *SupportInboxService) SupportScreeningCounts(ctx context.Context, workspace string) ([]repository.SupportScreeningCount, error) {
	actor := screeningReviewer(ctx, workspace, authorization.PermSupportRead)
	if actor == nil {
		return nil, ErrSupportConversationUnavailable
	}
	return s.conversationRepo.ScreeningCounts(ctx, workspace, actor.WorkspaceMemberID, actor.Role, time.Now().UTC().Add(-7*24*time.Hour))
}
