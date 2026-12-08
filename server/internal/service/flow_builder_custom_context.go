package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

var customFlowTriggers = []string{
	model.TriggerTaskStateEntered, model.TriggerAgentRunApproved, model.TriggerCron,
	model.TriggerGitHubPush, model.TriggerGitHubPROpened, model.TriggerGitHubPRMerged,
	model.TriggerGitHubPRClosed, model.TriggerGitHubPRReviewReq, model.TriggerGitHubReleasePub, model.TriggerGitHubCheckSuite,
	model.TriggerGitLabPush, model.TriggerGitLabMROpened, model.TriggerGitLabMRMerged,
	model.TriggerGitLabMRClosed, model.TriggerGitLabReleasePub, model.TriggerGitLabPipeline,
}

type customFlowPage struct {
	Search  repository.FlowBuilderLookup `json:"lookup"`
	Choices []flowBuilderChoice          `json:"choices"`
	Next    int                          `json:"next_offset,omitempty"`
}

func (s *DockChatService) customFlowChoices(ctx context.Context, ws string, actor *authorization.Actor, search repository.FlowBuilderLookup) (customFlowPage, error) {
	const size = 16
	page := customFlowPage{Search: search, Choices: []flowBuilderChoice{}}
	if search.Offset < 0 || search.Offset > math.MaxInt32 {
		return page, fmt.Errorf("invalid lookup offset")
	}
	if search.TargetType != "" && !slices.Contains(customRunTargets, search.TargetType) {
		return page, fmt.Errorf("unsupported custom flow target type %q", search.TargetType)
	}
	if search.Kind != "agents" && search.TargetType != "" {
		return page, fmt.Errorf("target_type filters agents only")
	}
	if search.Kind != "states" && search.WorkflowID != "" {
		return page, fmt.Errorf("workflow_id filters states only")
	}
	allTeams := actor != nil && (actor.Role == "admin" || actor.Role == "owner")
	var teams []string
	if actor != nil {
		teams = actor.TeamIDs()
	}
	for {
		rows, err := s.chatRepo.FetchFlowBuilderChoices(ctx, ws, search, allTeams, teams, size+1)
		if err != nil {
			return page, err
		}
		for i, row := range rows {
			if search.Kind == "agents" {
				agent := model.Agent{IsSystem: row.IsSystem, PresetKey: row.PresetKey, PresetVersionKey: row.PresetVersionKey, AllowedTargets: json.RawMessage(row.AllowedTargets)}
				normalizeAgentRecord(&agent)
				row.Targets = parseJSONStringSlice(agent.AllowedTargets)
				// SQL includes system agents inheriting their targets from the preset.
				if search.TargetType != "" && !slices.Contains(row.Targets, search.TargetType) {
					continue
				}
			}
			if len(page.Choices) == size {
				page.Next = search.Offset + i
				return page, nil
			}
			page.Choices = append(page.Choices, row)
		}
		if len(rows) <= size {
			return page, nil
		}
		search.Offset += len(rows)
	}
}

// Validation and edit descriptions only need the records mentioned in this
// draft. Resolving by exact ID/name also works for choices beyond page one.
func (s *DockChatService) addCustomDraftReferences(ctx context.Context, actor *authorization.Actor, d model.FlowBuilderDraft, c *flowBuilderCatalog) error {
	var trigger struct {
		Repository string `json:"repo_full_name"`
		State      string `json:"state_id"`
	}
	var action model.ActionConfigRunAgent
	var move model.ActionConfigMoveToState
	// Read any well-typed references. The field validators report malformed values.
	_ = json.Unmarshal(d.TriggerConfig, &trigger)
	_ = json.Unmarshal(d.ActionConfig, &action)
	_ = json.Unmarshal(d.ActionConfig, &move)
	type reference struct{ kind, id, name string }
	refs := []reference{{"teams", derefString(d.TeamID), ""}, {"workflows", derefString(d.WorkflowID), ""}, {"states", trigger.State, ""}, {"repositories", "", trigger.Repository}}
	switch d.ActionType {
	case model.ActionStartAgentRun:
		refs = append(refs, reference{"agents", action.AgentID, ""})
		if action.TargetType == "repository" {
			refs = append(refs, reference{"repositories", action.TargetID, ""})
		}
	case model.ActionMoveToState:
		refs = append(refs, reference{"states", move.TargetStateID, ""})
	}
	workflow := func(id string) *model.WorkflowWithStates {
		for i := range c.Workflows {
			if c.Workflows[i].Workflow.ID == id {
				return &c.Workflows[i]
			}
		}
		c.Workflows = append(c.Workflows, model.WorkflowWithStates{Workflow: model.PMWorkflow{ID: id}})
		return &c.Workflows[len(c.Workflows)-1]
	}
	for _, ref := range refs {
		if ref.id == "" && ref.name == "" {
			continue
		}
		page, err := s.customFlowChoices(ctx, c.WorkspaceID, actor, repository.FlowBuilderLookup{Kind: ref.kind, ID: ref.id, ExactName: ref.name})
		if err != nil {
			return err
		}
		for _, row := range page.Choices {
			switch ref.kind {
			case "teams":
				c.Teams = append(c.Teams, model.WorkspaceTeam{ID: row.ID, Name: row.Name})
			case "agents":
				c.Agents = append(c.Agents, flowBuilderAgent{ID: row.ID, Name: row.Name, Targets: row.Targets})
			case "repositories":
				c.Repositories = append(c.Repositories, flowBuilderRepository{ID: row.ID, FullName: row.Name})
			case "workflows":
				workflow(row.ID).Workflow.Name = row.Name
			case "states":
				w := workflow(row.WorkflowID)
				w.States = append(w.States, model.PMWorkflowState{ID: row.ID, Name: row.Name, WorkflowID: row.WorkflowID})
			}
		}
	}
	return nil
}

func (s *InternalCommandService) customFlowContext(ctx context.Context, chat *model.DockChat, actor *authorization.Actor, catalog flowBuilderCatalog, opts flowBuilderContextOptions, options map[string]any, nextOffsets map[string]int) (json.RawMessage, error) {
	if len(opts.Lookups) > 8 {
		return nil, fmt.Errorf("provide at most eight lookups")
	}
	if len(options) == 0 && (opts.Query != "" || opts.Offset != 0) {
		return nil, fmt.Errorf("for custom choices, put query and offset inside a lookup with a kind")
	}
	result := map[string]any{"workspace": map[string]any{
		"id": catalog.WorkspaceID, "name": catalog.WorkspaceName, "website_url": catalog.WebsiteURL,
		"timezone": catalog.Timezone, "utc_offset_minutes": catalog.UTCOffsetMinutes,
		"semantic_conditions_available": catalog.SemanticConditions,
	}}
	if len(options) > 0 {
		result["catalog"] = options
		if len(nextOffsets) > 0 {
			result["next_offsets"] = nextOffsets
		}
	}
	if len(opts.Lookups) > 0 {
		pages := make([]customFlowPage, 0, len(opts.Lookups))
		for _, search := range opts.Lookups {
			page, err := s.flowBuilderChat.customFlowChoices(ctx, catalog.WorkspaceID, actor, search)
			if err != nil {
				return nil, err
			}
			pages = append(pages, page)
		}
		result["lookups"] = pages
	}
	if len(opts.Draft) > 0 {
		draft, err := decodeFlowDraft(opts.Draft, chat.FlowBuilder.Draft)
		if err != nil {
			return nil, err
		}
		if err = s.flowBuilderChat.addCustomDraftReferences(ctx, actor, draft, &catalog); err != nil {
			return nil, err
		}
		issues, err := s.flowBuilderChat.checkCustomFlow(ctx, draft, catalog)
		if err != nil {
			return nil, err
		}
		result["issues"] = issues
	}
	if len(opts.Lookups) == 0 && len(opts.Draft) == 0 && len(options) == 0 {
		triggers := make(map[string][]string, len(customFlowTriggers))
		for _, trigger := range customFlowTriggers {
			triggers[trigger] = flowTriggerFields(trigger)
		}
		result["custom_contract"] = map[string]any{"trigger_fields": triggers, "actions": customFlowActions}
		if d := chat.FlowBuilder.Draft; d != nil {
			current := map[string]any{"draft": d}
			if src := chat.FlowBuilder.SourceRule; src != nil {
				current["source_rule"] = map[string]any{"id": src.ID, "name": src.Name, "enabled": src.Enabled}
			}
			// Old drafts can carry an entire workspace's agent/team label map.
			var action model.ActionConfigRunAgent
			_ = json.Unmarshal(d.ActionConfig, &action)
			labels := map[string]string{}
			ids := []string{action.AgentID, action.TargetID, derefString(d.TeamID), derefString(d.WorkflowID)}
			if action.Output != nil {
				ids = append(ids, action.Output.SpaceID, derefString(action.Output.CollectionID))
			}
			for _, id := range ids {
				if name := chat.FlowBuilder.Labels[id]; name != "" {
					labels[id] = name
				}
			}
			current["labels"] = labels
			result["current"] = current
		}
	}
	return json.Marshal(result)
}
