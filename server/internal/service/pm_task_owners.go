package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/websocket"
)

func ownerReferences(memberIDs, userIDs []string) []string {
	return dedupeIDs(append(append([]string{}, memberIDs...), userIDs...))
}

// Existing owners may stay on this task after losing access. Every new
// assignment, including one submitted by legacy user ID, requires active membership.
func resolveTaskOwners(members []model.WorkspaceMember, refs, previous []string) ([]string, error) {
	byRef := make(map[string]model.WorkspaceMember, len(members)*2)
	for _, m := range members {
		if m.UserID != nil {
			byRef[*m.UserID] = m
		}
	}
	// Preserve the member-ID precedence of ResolveMemberReference.
	for _, m := range members {
		byRef[m.ID] = m
	}
	retained := stringSet(previous)
	owners := make([]string, 0, len(refs))
	for _, ref := range refs {
		member, ok := byRef[ref]
		if !ok {
			return nil, errCommandInput("workspace member not found")
		}
		if member.UserID == nil || strings.TrimSpace(*member.UserID) == "" {
			return nil, errCommandInput("task owner must be an active workspace member")
		}
		userID := *member.UserID
		if _, existing := retained[userID]; !existing && member.Status != model.WorkspaceMemberStatusActive {
			if member.Status == model.WorkspaceMemberStatusRevoked {
				return nil, errCommandInput("workspace member is revoked")
			}
			return nil, errCommandInput("task owner must be an active workspace member")
		}
		owners = append(owners, userID)
	}
	return dedupeIDs(owners), nil
}

// Copies and templates inherit only people still eligible for new assignments.
func (s *PMTaskService) inheritedOwnerIDs(ctx context.Context, workspaceID string, ids []string) ([]string, error) {
	members, err := s.taskRepo.OwnerMembers(ctx, workspaceID, ids)
	if err != nil {
		return nil, err
	}
	active := make(map[string]bool, len(members))
	for _, m := range members {
		if m.Status == model.WorkspaceMemberStatusActive && m.UserID != nil {
			active[m.ID] = true
		}
	}
	var kept []string
	for _, id := range ids {
		if active[id] {
			kept = append(kept, id)
		}
	}
	return kept, nil
}

// Apply the delta inside the task transaction. Retained links keep their original
// timestamp, and retaining a former owner never follows or notifies them again.
func applyTaskOwnerChanges(ctx context.Context, tasks *repository.PMTaskRepository, task *model.PMTask, actor string, previous, next []string) error {
	activity := NewPMActivityService(tasks.Activity())
	before, after := stringSet(previous), stringSet(next)
	for _, id := range previous {
		if _, kept := after[id]; kept {
			continue
		}
		if err := tasks.RemoveOwner(ctx, task.ID, id); err != nil {
			return err
		}
		if err := activity.Log(ctx, task.WorkspaceID, "task", task.ID, optionalActor(actor), "owner_removed", stringPtr("owner"), &id, nil, nil); err != nil {
			return fmt.Errorf("record task owner removal: %w", err)
		}
	}
	for _, id := range next {
		if _, kept := before[id]; kept {
			continue
		}
		added, err := tasks.AddOwner(ctx, task.ID, id)
		if err != nil {
			return err
		}
		if !added {
			continue
		}
		if err := tasks.AddFollower(ctx, task.ID, id); err != nil {
			return err
		}
		if err := activity.Log(ctx, task.WorkspaceID, "task", task.ID, optionalActor(actor), "owner_added", stringPtr("owner"), nil, &id, nil); err != nil {
			return fmt.Errorf("record task assignment: %w", err)
		}
	}
	return nil
}

// Single-owner endpoints use the same locking, validation and activity as a full edit.
func (s *PMTaskService) changeOwner(ctx context.Context, taskID, userID, actorID string, add bool) error {
	current, err := s.taskRepo.GetRawByID(ctx, taskID)
	if err != nil {
		return err
	}
	if current == nil {
		return errCommandNotFound("task")
	}
	if err := s.requireCanEdit(ctx, current.WorkspaceID, actorID); err != nil {
		return err
	}
	if err := requireTeamAccess(ctx, current.TeamID); err != nil {
		return err
	}
	if userID == "" {
		return errCommandInput("user_id is required")
	}
	changed := false
	err = s.taskRepo.WithMutationTransaction(ctx, func(tasks *repository.PMTaskRepository, _ *repository.PMChecklistItemRepository) error {
		if add {
			refs := []string{userID}
			members, err := tasks.OwnerMembers(ctx, current.WorkspaceID, refs)
			if err != nil {
				return err
			}
			resolved, err := resolveTaskOwners(members, refs, nil)
			if err != nil {
				return err
			}
			if len(resolved) != 1 || resolved[0] != userID {
				return errCommandInput("expected an active workspace user")
			}
		}
		if err := tasks.LockOwnerTask(ctx, taskID); err != nil {
			return err
		}
		previous, err := tasks.ListOwnerUserIDs(ctx, taskID)
		if err != nil {
			return err
		}
		if slices.Contains(previous, userID) == add {
			return nil
		}
		next := slices.Clone(previous)
		if add {
			next = append(next, userID)
		} else {
			next = slices.DeleteFunc(next, func(id string) bool { return id == userID })
		}
		if err := applyTaskOwnerChanges(ctx, tasks, current, actorID, previous, next); err != nil {
			return err
		}
		changed = true
		return tasks.UpdateFields(ctx, taskID, map[string]any{"updated_at": time.Now().UTC()})
	})
	if err != nil || !changed {
		return err
	}
	s.wsPublisher.Publish(websocket.Event{Action: "updated", Entity: "task", EntityID: taskID, WorkspaceID: current.WorkspaceID, ActorID: actorID, TaskKey: model.FormatTaskKey(s.getWorkspaceKey(ctx, current.WorkspaceID), current.DisplayID)})
	if add {
		s.notifyAddedOwner(ctx, current, actorID, userID)
	}
	return nil
}

func (s *PMTaskService) notifyAddedOwner(ctx context.Context, current *model.PMTask, actorID, ownerID string) {
	if s.followerService != nil {
		if err := s.followerService.Follow(ctx, ownerID, "task", current.ID, current.WorkspaceID, "assigned"); err != nil {
			s.logger.ErrorContext(ctx, "failed to auto-follow task for assigned owner", "error", err, "task_id", current.ID, "workspace_id", current.WorkspaceID, "user_id", ownerID)
		}
	}
	if s.notificationService != nil {
		if err := s.notificationService.Emit(ctx, model.NotificationEventInput{
			WorkspaceID: current.WorkspaceID, ActorID: actorID, EventType: "task.assigned",
			EntityType: "task", EntityID: current.ID, Title: "assigned you to " + current.Name,
			Category: "assignment", Priority: "normal", TeamID: derefString(current.TeamID), ExplicitRecipients: []string{ownerID},
			EntitySnapshot: model.JSONB{"title": current.Name, "type": current.TaskType,
				"display_id": model.FormatTaskKey(s.getWorkspaceKey(ctx, current.WorkspaceID), current.DisplayID)},
		}); err != nil {
			s.logger.ErrorContext(ctx, "failed to emit notification for task assignment", "error", err, "task_id", current.ID, "workspace_id", current.WorkspaceID, "user_id", ownerID)
		}
	}
}
