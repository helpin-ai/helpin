package repository

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// Keep foreign keys in the audit values and human-readable snapshots in metadata.
// Missing legacy snapshots are resolved in batches, scoped to the event workspace.
func (r *PMActivityRepository) enrichValueLabels(ctx context.Context, rows []model.PMActivityLog) {
	groups := map[activityLabelGroup]map[string]bool{}
	metadata := make([]map[string]interface{}, len(rows))
	for i, row := range rows {
		if row.EntityType != "task" && row.EntityType != "epic" {
			continue
		}
		// Old task moves sometimes saved the state UUID inside the sentence.
		if row.EntityType == "task" && row.FieldName == nil {
			id, matched := strings.CutPrefix(row.Action, "moved this task to ")
			if matched && uuid.Validate(id) == nil {
				field := "workflow_state_id"
				row.FieldName, row.NewValue = &field, &id
				rows[i] = row
			}
		}
		if row.FieldName == nil {
			continue
		}
		kind := activityLabelTable(*row.FieldName)
		if kind == "" {
			continue
		}
		meta := map[string]interface{}{}
		if len(row.Metadata) > 0 {
			_ = json.Unmarshal(row.Metadata, &meta)
		}
		if meta == nil {
			meta = map[string]interface{}{}
		}
		// Triage entries originally used label_name for the same snapshot.
		if name, ok := meta["label_name"].(string); row.Action == "label_added" && ok && meta["new_label"] == nil {
			meta["new_label"] = name
		}
		metadata[i] = meta
		key := activityLabelGroup{row.WorkspaceID, kind}
		for name, value := range map[string]*string{"old_label": row.OldValue, "new_label": row.NewValue} {
			if existing, ok := meta[name].(string); ok && strings.TrimSpace(existing) != "" {
				continue
			}
			if value == nil || strings.TrimSpace(*value) == "" || (r.db.Dialector.Name() == "postgres" && uuid.Validate(*value) != nil) {
				continue
			}
			if groups[key] == nil {
				groups[key] = map[string]bool{}
			}
			groups[key][*value] = true
		}
	}
	labels := map[activityLabelGroup]map[string]string{}
	for key, values := range groups {
		resolved, err := r.loadActivityLabels(ctx, key, slices.Collect(maps.Keys(values)))
		if err != nil {
			slog.WarnContext(ctx, "load activity reference names", "kind", key.kind, "workspace_id", key.workspace, "error", err)
		}
		labels[key] = resolved
	}
	for i := range rows {
		meta := metadata[i]
		if meta == nil {
			continue
		}
		key := activityLabelGroup{rows[i].WorkspaceID, activityLabelTable(*rows[i].FieldName)}
		for name, value := range map[string]*string{"old_label": rows[i].OldValue, "new_label": rows[i].NewValue} {
			if existing, ok := meta[name].(string); ok && strings.TrimSpace(existing) != "" {
				continue
			}
			if value != nil {
				if label := labels[key][*value]; label != "" {
					meta[name] = label
				}
			}
		}
		if key.kind == "pm_workflow_states" && rows[i].NewValue != nil && rows[i].Action == "moved this task to "+*rows[i].NewValue && uuid.Validate(*rows[i].NewValue) == nil {
			rows[i].Action = "changed the task state"
			if label, ok := meta["new_label"].(string); ok && label != "" {
				rows[i].Action = "moved this task to " + label
			}
		}
		if raw, err := json.Marshal(meta); err == nil {
			rows[i].Metadata = raw
		}
	}
}

type activityLabelGroup struct{ workspace, kind string }

// Only these known reference fields may select a lookup table.
func activityLabelTable(field string) string {
	switch field {
	case "label", "label_id":
		return "pm_labels"
	case "owner", "follower", "owner_id", "owner_member_id", "requester_id", "requester_member_id":
		return "workspace_members"
	case "workflow_state_id":
		return "pm_workflow_states"
	case "epic_state_id":
		return "pm_epic_workflow_states"
	case "assigned_agent_id":
		return "agents"
	case "planning_repository_id":
		return "git_repositories"
	case "team_id":
		return "workspace_teams"
	case "epic_id":
		return "pm_epics"
	case "sprint_id":
		return "pm_sprints"
	}
	return ""
}

func (r *PMActivityRepository) loadActivityLabels(ctx context.Context, group activityLabelGroup, ids []string) (map[string]string, error) {
	found := make(map[string]string, len(ids))
	query := r.db.WithContext(ctx).Table(group.kind)
	if group.kind == "workspace_members" {
		var members []struct {
			ID                 string
			UserID             *string
			DisplayName, Email string
		}
		if err := query.Select("id, user_id, display_name, email").
			Where("workspace_id = ? AND (id IN ? OR user_id IN ?)", group.workspace, ids, ids).
			Scan(&members).Error; err != nil {
			return nil, err
		}
		for _, member := range members {
			name := strings.TrimSpace(member.DisplayName)
			if name == "" {
				name = member.Email
			}
			found[member.ID] = name
			if member.UserID != nil {
				found[*member.UserID] = name
			}
		}
		return found, nil
	}
	switch group.kind {
	case "pm_workflow_states":
		query = query.Select("pm_workflow_states.id, pm_workflow_states.name").
			Joins("JOIN pm_workflows w ON w.id = pm_workflow_states.workflow_id").
			Where("w.workspace_id = ? AND pm_workflow_states.id IN ?", group.workspace, ids)
	case "git_repositories":
		query = query.Select("id, full_name AS name").Where("workspace_id = ? AND id IN ?", group.workspace, ids)
	default:
		query = query.Select("id, name").Where("workspace_id = ? AND id IN ?", group.workspace, ids)
	}
	var records []struct{ ID, Name string }
	if err := query.Scan(&records).Error; err != nil {
		return nil, err
	}
	for _, record := range records {
		found[record.ID] = record.Name
	}
	return found, nil
}
