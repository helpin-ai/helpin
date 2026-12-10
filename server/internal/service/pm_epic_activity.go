package service

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
)

const epicActivityDateLayout = "2006-01-02"

type epicActivityChange struct {
	action    string
	fieldName string
	oldValue  *string
	newValue  *string
	metadata  map[string]interface{}
}

func epicActivityString(value *string) *string {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	return &trimmed
}

func epicActivityDate(value *time.Time) *string {
	if value == nil {
		return nil
	}
	formatted := value.UTC().Format(epicActivityDateLayout)
	return &formatted
}

func epicActivityBool(value bool) *string {
	formatted := strconv.FormatBool(value)
	return &formatted
}

func epicActivityValuesEqual(left, right *string) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func buildEpicActivityChanges(before, after model.PMEpic) []epicActivityChange {
	changes := make([]epicActivityChange, 0, 12)
	appendChange := func(action, fieldName string, oldValue, newValue *string) {
		if epicActivityValuesEqual(oldValue, newValue) {
			return
		}
		changes = append(changes, epicActivityChange{
			action:    action,
			fieldName: fieldName,
			oldValue:  oldValue,
			newValue:  newValue,
		})
	}

	appendChange("updated", "name", epicActivityString(&before.Name), epicActivityString(&after.Name))
	if normalizedTaskText(before.Description) != normalizedTaskText(after.Description) {
		changes = append(changes, epicActivityChange{action: "updated", fieldName: "description"})
	}
	appendChange("updated", "epic_state_id", epicActivityString(before.EpicStateID), epicActivityString(after.EpicStateID))
	appendChange("updated", "owner_member_id", epicActivityString(before.OwnerMemberID), epicActivityString(after.OwnerMemberID))
	appendChange("updated", "team_id", epicActivityString(before.TeamID), epicActivityString(after.TeamID))
	appendChange("updated", "planned_start_date", epicActivityDate(before.PlannedStartDate), epicActivityDate(after.PlannedStartDate))
	appendChange("updated", "deadline", epicActivityDate(before.Deadline), epicActivityDate(after.Deadline))
	appendChange("health_updated", "health", epicActivityString(&before.Health), epicActivityString(&after.Health))
	if normalizedTaskText(before.HealthComment) != normalizedTaskText(after.HealthComment) {
		changes = append(changes, epicActivityChange{action: "updated", fieldName: "health_comment"})
	}
	appendChange("updated", "planning_repository_id", epicActivityString(before.PlanningRepositoryID), epicActivityString(after.PlanningRepositoryID))
	appendChange("updated", "assigned_agent_id", epicActivityString(before.AssignedAgentID), epicActivityString(after.AssignedAgentID))
	if before.Archived != after.Archived {
		action := "restored"
		if after.Archived {
			action = "archived"
		}
		appendChange(action, "archived", epicActivityBool(before.Archived), epicActivityBool(after.Archived))
	}
	if !nullableStringsEqual(before.Color, after.Color) {
		changes = append(changes, epicActivityChange{action: "updated", fieldName: "color"})
	}

	return changes
}

func epicLabelActivityChanges(before, after []model.PMLabel) []epicActivityChange {
	beforeIDs := make(map[string]struct{}, len(before))
	afterIDs := make(map[string]struct{}, len(after))
	for _, label := range before {
		beforeIDs[label.ID] = struct{}{}
	}
	for _, label := range after {
		afterIDs[label.ID] = struct{}{}
	}

	changes := make([]epicActivityChange, 0)
	for _, label := range after {
		if _, exists := beforeIDs[label.ID]; exists {
			continue
		}
		value := label.ID
		changes = append(changes, epicActivityChange{
			action: "label_added", fieldName: "label", newValue: &value,
			metadata: map[string]interface{}{"new_label": label.Name},
		})
	}
	for _, label := range before {
		if _, exists := afterIDs[label.ID]; exists {
			continue
		}
		value := label.ID
		changes = append(changes, epicActivityChange{
			action: "label_removed", fieldName: "label", oldValue: &value,
			metadata: map[string]interface{}{"old_label": label.Name},
		})
	}
	return changes
}

func (s *PMEpicService) logEpicUpdateActivity(ctx context.Context, before, after *model.EpicWithStats, actorID string) {
	if s == nil || s.activityService == nil || before == nil || after == nil {
		return
	}
	changes := buildEpicActivityChanges(before.Epic, after.Epic)
	changes = append(changes, epicLabelActivityChanges(before.Labels, after.Labels)...)
	for _, change := range changes {
		fieldName := change.fieldName
		if err := s.activityService.Log(
			ctx,
			after.Epic.WorkspaceID,
			"epic",
			after.Epic.ID,
			optionalActor(actorID),
			change.action,
			&fieldName,
			change.oldValue,
			change.newValue,
			change.metadata,
		); err != nil {
			s.logger.ErrorContext(ctx, "failed to log epic field activity", "error", err, "epic_id", after.Epic.ID, "field_name", fieldName)
		}
	}
}
