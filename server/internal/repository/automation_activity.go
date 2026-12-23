package repository

import (
	"context"
	"slices"

	"github.com/helpin-ai/helpin/server/internal/model"
)

type ActivityChatTitle struct {
	FlowBuilder  bool
	ID           string
	Title        string
	ActiveRunID  *string
	SourceRuleID string
	TemplateKey  string
}

// ActivityChatTitles projects only display fields from chats the actor may read.
// Coverage-gap chats always require support access, including for their creator.
func (r *DockChatRepository) ActivityChatTitles(ctx context.Context, workspaceID, userID string, modules []model.ModuleID, ids []string) ([]ActivityChatTitle, error) {
	visibility := r.db.Where("user_id = ? OR visibility = ?", userID, model.DockChatVisibilityWorkspace)
	if len(modules) > 0 {
		visibility = visibility.Or("visibility = ? AND module_id IN ?", model.DockChatVisibilityModule, modules)
	}
	scope := r.db.Where("coverage_gap_id IS NULL").Where(visibility)
	if slices.Contains(modules, model.ModuleSupport) {
		scope = scope.Or("coverage_gap_id IS NOT NULL")
	}
	var chats []ActivityChatTitle
	err := r.db.WithContext(ctx).Model(&model.DockChat{}).
		Select("id, title, active_run_id, (flow_builder IS NOT NULL AND CAST(flow_builder AS TEXT) <> 'null') AS flow_builder, flow_builder -> 'source_rule' ->> 'id' AS source_rule_id, flow_builder ->> 'template_key' AS template_key").
		Where("workspace_id = ? AND id IN ?", workspaceID, ids).Where(scope).Scan(&chats).Error
	return chats, err
}

// ActivityTools reads the last tool-bearing message and earlier result-bearing messages.
// The list service projects a tool name and confirmed outcome, never the tool payload.
func (r *AgentRunMessageRepository) ActivityTools(ctx context.Context, workspaceID string, ids, names []string) ([]model.AgentRunMessage, error) {
	ranked := r.db.WithContext(ctx).Model(&model.AgentRunMessage{}).
		Select("run_id, tool_invocations, ROW_NUMBER() OVER (PARTITION BY run_id ORDER BY sequence_no DESC, created_at DESC, id DESC) AS position").
		Where("workspace_id = ? AND run_id IN ? AND role = 'assistant'", workspaceID, ids).
		Where("tool_invocations IS NOT NULL AND CAST(tool_invocations AS TEXT) NOT IN ('[]', 'null', '')")
	// Inspect the tool name, never tool inputs or text that mentions a tool.
	match := "EXISTS (SELECT 1 FROM jsonb_array_elements(CASE WHEN jsonb_typeof(tool_invocations) = 'array' THEN tool_invocations ELSE '[]'::jsonb END) AS call WHERE call->>'tool_name' IN ?)"
	if r.db.Dialector.Name() == "sqlite" {
		match = "EXISTS (SELECT 1 FROM json_each(tool_invocations) AS call WHERE CASE WHEN call.type = 'object' THEN json_extract(call.value, '$.tool_name') END IN ?)"
	}
	var messages []model.AgentRunMessage
	err := r.db.WithContext(ctx).Table("(?) AS ranked", ranked).Select("run_id, tool_invocations").
		Where("position = 1 OR "+match, names).
		Order("run_id, position DESC").Find(&messages).Error
	return messages, err
}

// FirstActivityRequests projects the first human-authored request for each accessible chat run.
func (r *AgentRunMessageRepository) FirstActivityRequests(ctx context.Context, workspaceID string, ids []string) ([]model.AgentRunMessage, error) {
	// Rank IDs only. A successor's context can precede the authored request
	// by thousands of characters, so truncate only after removing that context.
	ranked := r.db.WithContext(ctx).Model(&model.AgentRunMessage{}).
		Select("id, ROW_NUMBER() OVER (PARTITION BY run_id ORDER BY sequence_no, created_at, id) AS position").
		Where("workspace_id = ? AND run_id IN ? AND role = 'user' AND actor_user_id IS NOT NULL AND TRIM(content) <> ''", workspaceID, ids)
	var requests []model.AgentRunMessage
	first := r.db.WithContext(ctx).Table("(?) AS ranked", ranked).Select("id").Where("position = 1")
	err := r.db.WithContext(ctx).Select("run_id, role, content").
		Where("workspace_id = ? AND id IN (?)", workspaceID, first).Find(&requests).Error
	return requests, err
}
