package service

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

// SetTaskService enables explicit open-task handoff on member removal.
func (s *WorkspaceService) SetTaskService(tasks *PMTaskService) { s.taskService = tasks }

// ListDeactivatedMembers supplies historical identities separately from assignment candidates.
func (s *WorkspaceService) ListDeactivatedMembers(ctx context.Context, workspaceID string) ([]model.AssignableMember, error) {
	return s.workspaceRepo.ListDeactivatedMembers(ctx, workspaceID)
}

// MemberTaskImpact previews removal for workspace admins with PM access.
func (s *WorkspaceService) MemberTaskImpact(ctx context.Context, workspaceID, actorID, memberID string) (model.MemberTaskImpact, error) {
	var empty model.MemberTaskImpact
	if s.taskService == nil {
		return empty, errors.New("task service unavailable")
	}
	if err := s.taskService.requireAdmin(ctx, workspaceID, actorID); err != nil {
		return empty, err
	}
	member, err := s.workspaceRepo.GetMembershipByID(ctx, workspaceID, memberID)
	if err != nil {
		return empty, err
	}
	if member == nil || member.UserID == nil || member.Status != model.WorkspaceMemberStatusActive {
		return empty, errCommandNotFound("member")
	}
	return s.taskService.taskRepo.MemberTaskImpact(ctx, workspaceID, *member.UserID)
}

// OffboardMember updates open assignments and revokes access atomically. Ordinary
// member removal does not need PM access and leaves all assignments untouched.
func (s *WorkspaceService) OffboardMember(ctx context.Context, workspaceID, actorID, memberID string, request model.MemberTaskHandoff) error {
	if s.taskService == nil {
		return errors.New("task service unavailable")
	}
	reassign := request.Action == "reassign"
	if (!reassign && request.Action != "remove") || reassign != (request.ReplacementMemberID != "") || request.ReplacementMemberID == memberID {
		return errCommandInput("choose a valid task handoff")
	}
	var assigned []model.PMTask
	var replacementID string
	err := s.removeMember(ctx, workspaceID, actorID, memberID, func(tasks *repository.PMTaskRepository, userID string) error {
		if reassign {
			members, err := tasks.OwnerMembers(ctx, workspaceID, []string{request.ReplacementMemberID})
			if err != nil {
				return err
			}
			for _, m := range members {
				if m.ID == request.ReplacementMemberID && m.Status == model.WorkspaceMemberStatusActive && m.UserID != nil && *m.UserID != userID {
					replacementID = *m.UserID
				}
			}
			if replacementID == "" {
				return errCommandInput("choose an active workspace member")
			}
		}
		open, err := tasks.LockOpenOwnerTasks(ctx, workspaceID, userID)
		if err != nil {
			return err
		}
		for _, task := range open {
			previous, err := tasks.ListOwnerUserIDs(ctx, task.ID)
			if err != nil {
				return err
			}
			if !slices.Contains(previous, userID) {
				continue
			}
			next := slices.DeleteFunc(slices.Clone(previous), func(id string) bool { return id == userID })
			if replacementID != "" && !slices.Contains(next, replacementID) {
				assigned = append(assigned, task)
				next = append(next, replacementID)
			}
			if err := applyTaskOwnerChanges(ctx, tasks, &task, actorID, previous, next); err != nil {
				return err
			}
			if err := tasks.UpdateFields(ctx, task.ID, map[string]any{"updated_at": time.Now().UTC()}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, task := range assigned {
		s.taskService.notifyAddedOwner(ctx, &task, actorID, replacementID)
	}
	return nil
}
