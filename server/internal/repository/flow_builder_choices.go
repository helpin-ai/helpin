package repository

import (
	"context"
	"fmt"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm/clause"
)

// FlowBuilderChoice is a reference suitable for a setup question. The agent
// preset fields are used internally to resolve inherited system-agent targets.
type FlowBuilderChoice struct {
	ID               string         `json:"id"`
	Name             string         `json:"name"`
	Type             string         `json:"type,omitempty"`
	TeamID           string         `json:"team_id,omitempty"`
	WorkflowID       string         `json:"workflow_id,omitempty"`
	Targets          []string       `gorm:"-" json:"targets,omitempty"`
	IsSystem         bool           `json:"-"`
	PresetKey        string         `json:"-"`
	PresetVersionKey string         `json:"-"`
	AllowedTargets   model.JSONBlob `json:"-"`
}

type FlowBuilderLookup struct {
	ID         string `json:"-"` // Internal exact reference during validation.
	ExactName  string `json:"-"`
	Kind       string `json:"kind"`
	Query      string `json:"query,omitempty"`
	WorkflowID string `json:"workflow_id,omitempty"`
	TargetType string `json:"target_type,omitempty"`
	Offset     int    `json:"offset,omitempty"`
}

// FetchFlowBuilderChoices restricts and pages the database query before any
// records reach the model. id and exactName are internal draft references.
func (r *DockChatRepository) FetchFlowBuilderChoices(ctx context.Context, workspaceID string, lookup FlowBuilderLookup, allTeams bool, teamIDs []string, limit int) ([]FlowBuilderChoice, error) {
	if r.invalidFlowReferenceID(lookup.ID) || r.invalidFlowReferenceID(lookup.WorkflowID) {
		return nil, nil
	}
	db := r.db.WithContext(ctx)
	q := db.Where("w.workspace_id = ?", workspaceID)
	name, key := "w.name", "w.id"
	selectFields := "w.id, w.name"
	switch lookup.Kind {
	case "repositories":
		name = "w.full_name"
		selectFields = "w.id, w.full_name AS name, w.provider AS type"
		q = q.Table("git_repositories AS w").Where("w.deleted_at IS NULL AND w.active AND w.selected AND NOT w.archived")
	case "teams":
		q = q.Table("workspace_teams AS w")
	case "workflows":
		q = q.Table("pm_workflows AS w")
		selectFields += ", w.team_id"
	case "states":
		if lookup.WorkflowID == "" && lookup.ID == "" {
			return nil, fmt.Errorf("choose a workflow before looking up its states")
		}
		q = q.Table("pm_workflows AS w").Joins("JOIN pm_workflow_states AS s ON s.workflow_id = w.id")
		name, key = "s.name", "s.id"
		selectFields = "s.id, s.name, s.state_type AS type, s.workflow_id, w.team_id"
		if lookup.WorkflowID != "" {
			q = q.Where("w.id = ?", lookup.WorkflowID)
		}
	case "agents":
		q = q.Table("agents AS w")
		// Prefer the active custom version, then the default version for older agents.
		q = q.Joins("LEFT JOIN agent_versions av ON NOT w.is_system AND av.workspace_id = w.workspace_id AND av.agent_id = w.id AND av.id = w.active_version_id AND av.deleted_at IS NULL").
			Joins("LEFT JOIN agent_versions dv ON NOT w.is_system AND av.id IS NULL AND dv.workspace_id = w.workspace_id AND dv.agent_id = w.id AND dv.version_key = 'default' AND dv.deleted_at IS NULL")
		targets := "COALESCE(av.allowed_targets, dv.allowed_targets, w.allowed_targets)"
		selectFields += ", w.is_system, w.preset_key, w.preset_version_key, " + targets + " AS allowed_targets"
		if !allTeams {
			// Explicit team grants take precedence over the legacy single-team column.
			visible := "(NOT EXISTS (SELECT 1 FROM agent_team_access a WHERE a.agent_id = w.id) AND (w.team_id IS NULL OR w.team_id IN ?)) OR EXISTS (SELECT 1 FROM agent_team_access a WHERE a.agent_id = w.id AND a.team_id IN ?)"
			q = q.Where(visible, teamIDs, teamIDs)
		}
		if lookup.TargetType != "" {
			if db.Dialector.Name() == "sqlite" {
				q = q.Where("EXISTS (SELECT 1 FROM json_each("+targets+") WHERE value = ?) OR (w.is_system AND COALESCE(json_array_length("+targets+"), 0) = 0)", lookup.TargetType)
			} else {
				q = q.Where(targets+" @> jsonb_build_array(CAST(? AS text)) OR (w.is_system AND COALESCE("+targets+", '[]'::jsonb) IN ('[]'::jsonb, 'null'::jsonb))", lookup.TargetType)
			}
		}
	default:
		return nil, fmt.Errorf("unknown custom flow lookup %q", lookup.Kind)
	}
	if lookup.ID != "" {
		q = q.Where(key+" = ?", lookup.ID)
	}
	if lookup.ExactName != "" {
		q = q.Where(name+" = ?", lookup.ExactName)
	}
	if term := strings.ToLower(strings.TrimSpace(lookup.Query)); term != "" {
		q = q.Where("LOWER("+name+") LIKE ? ESCAPE '\\'", "%"+escapeLike(term)+"%").
			Clauses(clause.OrderBy{Expression: clause.Expr{SQL: "CASE WHEN LOWER(" + name + ") = ? THEN 0 ELSE 1 END, LOWER(" + name + "), " + key, Vars: []any{term}}})
	} else {
		q = q.Order("LOWER(" + name + "), " + key)
	}
	var rows []FlowBuilderChoice
	err := q.Select(selectFields).Limit(limit).Offset(lookup.Offset).Scan(&rows).Error
	return rows, err
}
