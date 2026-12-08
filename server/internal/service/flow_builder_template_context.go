package service

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	flowtemplates "github.com/helpin-ai/helpin/server/internal/templates"
)

type flowBuilderContextOptions struct {
	Lookups             []repository.FlowBuilderLookup `json:"lookups"`
	Draft               json.RawMessage                `json:"draft"`
	IncludeAgentOptions bool                           `json:"include_agent_options"`
	RepositoryID        string                         `json:"repository_id"`
	Query               string                         `json:"query"`
	Offset              int                            `json:"offset"`
}

type flowBuilderChoice = repository.FlowBuilderChoice

func effectiveFlowTemplateInputs(t flowtemplates.Template, supplied map[string]any) map[string]any {
	values := make(map[string]any, len(t.Inputs))
	for _, field := range t.Inputs {
		if field.Default != nil {
			values[field.Key] = field.Default
		}
	}
	maps.Copy(values, supplied)
	return values
}

// Keep each lookup small even when a workspace contains thousands of choices.
// Names and IDs stay paired. A stable sort keeps offset pagination repeatable.
func flowChoicePage[T any](rows []T, opts flowBuilderContextOptions, name func(T) string) ([]T, int) {
	const pageSize = 16
	query := strings.ToLower(strings.TrimSpace(opts.Query))
	filtered := make([]T, 0, len(rows))
	for _, row := range rows {
		if strings.Contains(strings.ToLower(name(row)), query) {
			filtered = append(filtered, row)
		}
	}
	slices.SortStableFunc(filtered, func(a, b T) int { return strings.Compare(name(a), name(b)) })
	start := min(opts.Offset, len(filtered))
	end := start + min(pageSize, len(filtered)-start)
	if end < len(filtered) {
		return filtered[start:end], end
	}
	return filtered[start:end], 0
}

func (s *InternalCommandService) templateSetupContext(ctx context.Context, chat *model.DockChat, actor *authorization.Actor, catalog flowBuilderCatalog, opts flowBuilderContextOptions, lookups map[string]any, after map[string]int) (json.RawMessage, error) {
	tmpl := catalog.Template
	var saved map[string]any
	if draft := chat.FlowBuilder.Draft; draft != nil {
		saved = draft.TemplateInputs
	}
	values := effectiveFlowTemplateInputs(*tmpl, saved)
	choices := map[string][]flowBuilderChoice{}
	for _, repo := range catalog.Repositories {
		choices["repositories"] = append(choices["repositories"], flowBuilderChoice{ID: repo.ID, Name: repo.FullName})
	}
	for _, team := range catalog.Teams {
		choices["teams"] = append(choices["teams"], flowBuilderChoice{ID: team.ID, Name: team.Name})
	}
	for _, w := range catalog.Workflows {
		team := derefString(w.Workflow.TeamID)
		choices["workflows"] = append(choices["workflows"], flowBuilderChoice{ID: w.Workflow.ID, Name: w.Workflow.Name, TeamID: team})
		for _, state := range w.States {
			choices["states"] = append(choices["states"], flowBuilderChoice{ID: state.ID, Name: state.Name, WorkflowID: w.Workflow.ID, TeamID: team})
		}
	}
	for _, agent := range catalog.Agents {
		choices["agents"] = append(choices["agents"], flowBuilderChoice{ID: agent.ID, Name: agent.Name})
	}
	spaces, err := s.flowTemplateSpaceChoices(ctx, chat.WorkspaceID, actor, tmpl.Inputs)
	if err != nil {
		return nil, err
	}
	if len(spaces) > 0 {
		choices["spaces"] = spaces
	}
	for kind, rows := range choices {
		page, next := flowChoicePage(rows, opts, func(c flowBuilderChoice) string { return c.Name + " " + c.ID })
		choices[kind] = page
		if next > 0 {
			after[kind] = next
		}
	}
	// The input contract comes before paged reference data in the serialized result.
	return json.Marshal(struct {
		Template    map[string]any                 `json:"template"`
		Values      map[string]any                 `json:"values"`
		Missing     []string                       `json:"missing_inputs"`
		Current     *model.FlowBuilderDraft        `json:"draft,omitempty"`
		Workspace   map[string]any                 `json:"workspace"`
		NextOffsets map[string]int                 `json:"next_offsets,omitempty"`
		Choices     map[string][]flowBuilderChoice `json:"choices"`
		Catalog     map[string]any                 `json:"catalog,omitempty"`
	}{
		Template: map[string]any{
			"key": tmpl.Key, "name": tmpl.Name, "description": tmpl.ShortDescription,
			"inputs": tmpl.Inputs, "trigger": tmpl.Trigger, "action": tmpl.Flow.Action,
			"pick_existing": tmpl.Agent.PickExisting, "creates_agent": tmpl.Agent.Create != nil,
		},
		Values: values, Missing: flowtemplates.MissingRequiredInputs(*tmpl, values), Current: chat.FlowBuilder.Draft,
		Workspace: map[string]any{
			"workspace_name": catalog.WorkspaceName, "website_url": catalog.WebsiteURL,
			"timezone": catalog.Timezone, "utc_offset_minutes": catalog.UTCOffsetMinutes,
			"semantic_conditions_available": catalog.SemanticConditions,
		},
		Choices: choices, NextOffsets: after, Catalog: lookups,
	})
}

func (s *InternalCommandService) flowTemplateSpaceChoices(ctx context.Context, workspaceID string, actor *authorization.Actor, fields []flowtemplates.Input) ([]flowBuilderChoice, error) {
	types := map[string]bool{}
	for _, field := range fields {
		if field.Type == "space" {
			types[flowTemplateSpaceType(field)] = true
		}
	}
	authz := s.flowBuilderChat.authz
	if len(types) == 0 || !authz.Can(actor, authorization.PermDocsRead) {
		return nil, nil
	}
	allowed, err := authz.CanAccessModule(ctx, actor, model.ModuleDocs)
	if err != nil || !allowed {
		return nil, err
	}
	if s.docsSpaceService == nil {
		return nil, fmt.Errorf("docs space service is unavailable")
	}
	spaces, err := s.docsSpaceService.List(ctx, workspaceID, actor)
	if err != nil {
		return nil, err
	}
	var choices []flowBuilderChoice
	for _, space := range spaces {
		if types["any"] || types[space.Type] {
			choices = append(choices, flowBuilderChoice{ID: space.ID, Name: space.Name, Type: space.Type})
		}
	}
	return choices, nil
}

func flowTemplateSpaceType(field flowtemplates.Input) string {
	if field.SpaceType == "" {
		return model.SpaceTypeInternal
	}
	return field.SpaceType
}
