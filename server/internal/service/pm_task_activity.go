package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func teamActivityAction(oldName, newName string) string {
	switch {
	case oldName == "" && newName == "":
		return ""
	case oldName == "" && newName != "":
		return "assigned this task to team " + newName
	case oldName != "" && newName == "":
		return "removed this task from team " + oldName
	case oldName != newName:
		return "moved this task from team " + oldName + " to " + newName
	default:
		return ""
	}
}

func memberActivityAction(fieldLabel, oldName, newName string) string {
	switch {
	case oldName == "" && newName == "":
		return ""
	case fieldLabel == "owner" && oldName == "" && newName != "":
		return "assigned owner " + newName
	case fieldLabel == "requester" && oldName == "" && newName != "":
		return "set requester to " + newName
	case oldName != "" && newName == "":
		return "removed " + fieldLabel + " " + oldName
	case oldName != newName:
		return "changed " + fieldLabel + " from " + oldName + " to " + newName
	default:
		return ""
	}
}

func planningLinkActivityAction(kind, oldName, newName string) string {
	switch {
	case oldName == "" && newName == "":
		return ""
	case oldName == "" && newName != "":
		return "added this task to " + kind + " " + newName
	case oldName != "" && newName == "":
		return "removed this task from " + kind + " " + oldName
	case oldName != newName:
		return "moved this task from " + kind + " " + oldName + " to " + newName
	default:
		return ""
	}
}

func estimateActivityAction(oldValue, newValue *int) string {
	switch {
	case oldValue == nil && newValue == nil:
		return ""
	case oldValue == nil && newValue != nil:
		return fmt.Sprintf("set estimate to %d", *newValue)
	case oldValue != nil && newValue == nil:
		return "cleared estimate"
	case *oldValue != *newValue:
		return fmt.Sprintf("changed estimate from %d to %d", *oldValue, *newValue)
	default:
		return ""
	}
}

func deadlineActivityAction(oldValue, newValue *time.Time) string {
	oldDate := formatTaskActivityDate(oldValue)
	newDate := formatTaskActivityDate(newValue)

	switch {
	case oldDate == "" && newDate == "":
		return ""
	case oldDate == "" && newDate != "":
		return "set due date to " + newDate
	case oldDate != "" && newDate == "":
		return "cleared due date"
	case oldDate != newDate:
		return "changed due date from " + oldDate + " to " + newDate
	default:
		return ""
	}
}

func blockerReasonActivityAction(oldValue, newValue *string, oldBlocked, newBlocked bool) string {
	if !oldBlocked || !newBlocked {
		return ""
	}
	if normalizedTaskText(oldValue) == normalizedTaskText(newValue) {
		return ""
	}
	return "updated blocker reason"
}

func resolveTaskTeamName(ctx context.Context, workspaceRepo *repository.WorkspaceRepository, workspaceID string, teamID *string) (string, error) {
	if workspaceRepo == nil || teamID == nil || strings.TrimSpace(*teamID) == "" {
		return "", nil
	}
	team, err := workspaceRepo.GetTeamByID(ctx, workspaceID, *teamID)
	if err != nil {
		return "", err
	}
	if team == nil {
		return "", nil
	}
	return team.Name, nil
}

func taskMemberName(member *model.AssignableMember) string {
	if member == nil {
		return ""
	}
	if strings.TrimSpace(member.DisplayName) != "" {
		return member.DisplayName
	}
	return member.Email
}

func formatTaskActivityDate(value *time.Time) string {
	if value == nil || value.IsZero() {
		return ""
	}
	return value.UTC().Format("2006-01-02")
}

func normalizedTaskText(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

func taskStateActivityAction(state *model.PMWorkflowState) string {
	if state == nil || state.Name == "" {
		return "changed the task state"
	}
	return "moved this task to " + state.Name
}

func taskStateLabels(before, after *model.PMWorkflowState) map[string]any {
	labels := map[string]any{}
	if before != nil && before.Name != "" {
		labels["old_label"] = before.Name
	}
	if after != nil && after.Name != "" {
		labels["new_label"] = after.Name
	}
	return labels
}

// Store the edit and its activity together. Description bodies never enter the feed.
func logTaskEditActivity(ctx context.Context, tasks *repository.PMTaskRepository, before *model.TaskDetail, after *model.PMTask, actorID string, req model.UpdateTaskRequest, followers, labels []string) error {
	activity := NewPMActivityService(tasks.Activity())
	log := func(action, field string, oldValue, newValue *string) error {
		return activity.Log(ctx, after.WorkspaceID, "task", after.ID, optionalActor(actorID), action, &field, oldValue, newValue, nil)
	}
	if req.Name != nil && before.Task.Name != after.Name {
		if err := log("renamed this task", "name", &before.Task.Name, &after.Name); err != nil {
			return err
		}
	}
	if req.Description != nil && normalizedTaskText(before.Task.Description) != normalizedTaskText(after.Description) {
		if err := log("updated the description", "description", nil, nil); err != nil {
			return err
		}
	}
	if !nullableStringsEqual(before.Task.AssignedAgentID, after.AssignedAgentID) {
		if err := log("updated", "assigned_agent_id", before.Task.AssignedAgentID, after.AssignedAgentID); err != nil {
			return err
		}
	}
	logMembership := func(field string, previous, next []string) error {
		oldSet, newSet := stringSet(previous), stringSet(next)
		for _, id := range previous {
			if _, keep := newSet[id]; !keep {
				if err := log(field+"_removed", field, &id, nil); err != nil {
					return err
				}
			}
		}
		for _, id := range next {
			if _, exists := oldSet[id]; !exists {
				if err := log(field+"_added", field, nil, &id); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if req.LabelIDs != nil {
		var previous []string
		for _, label := range before.Labels {
			previous = append(previous, label.ID)
		}
		if err := logMembership("label", previous, labels); err != nil {
			return err
		}
	}
	if req.FollowerIDs != nil {
		var previous []string
		for _, user := range before.Followers {
			previous = append(previous, user.ID)
		}
		return logMembership("follower", previous, followers)
	}
	return nil
}
