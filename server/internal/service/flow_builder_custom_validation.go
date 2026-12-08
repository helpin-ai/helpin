package service

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

var customFlowActions = map[string][]string{
	model.ActionStartAgentRun: {"agent_id", "target_type", "target_id", "additional_context", "base_branch", "working_branch", "output"},
	model.ActionMoveToState:   {"target_state_id"},
	model.ActionMergeBranch:   {"target_branch"},
}

type flowFieldIssue struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}
type flowFieldIssues []flowFieldIssue

func (issues *flowFieldIssues) add(field, message string) {
	*issues = append(*issues, flowFieldIssue{field, message})
}

func (issues flowFieldIssues) err() error {
	if len(issues) == 0 {
		return nil
	}
	parts := make([]string, 0, len(issues))
	for _, issue := range issues {
		parts = append(parts, issue.Field+": "+issue.Message)
	}
	return errors.New(strings.Join(parts, "; "))
}

func (issues *flowFieldIssues) checkConfig(field string, raw json.RawMessage, allowed []string, inherited map[string]any) map[string]any {
	var values map[string]any
	if len(raw) == 0 {
		values = map[string]any{}
	} else if json.Unmarshal(raw, &values) != nil || values == nil {
		issues.add(field, "provide a configuration object")
		return nil
	}
	for _, key := range slices.Sorted(maps.Keys(values)) {
		path := field + "." + key
		if _, ok := inherited[key]; ok {
			continue
		}
		if !slices.Contains(allowed, key) {
			issues.add(path, "unsupported flow field")
			continue
		}
		value := values[key]
		switch key {
		case "semantic_condition", "output":
			obj, ok := value.(map[string]any)
			if !ok {
				issues.add(path, "provide an object")
				continue
			}
			keys := []string{"text"}
			if key == "output" {
				keys = []string{"type", "space_id", "collection_id", "idempotency_key"}
			}
			for _, k := range slices.Sorted(maps.Keys(obj)) {
				if !slices.Contains(keys, k) {
					issues.add(path+"."+k, "unsupported flow field")
				} else if _, ok := obj[k].(string); !ok && obj[k] != nil {
					issues.add(path+"."+k, "expected text")
				}
			}
		case "include_prerelease":
			if _, ok := value.(bool); !ok {
				issues.add(path, "expected a boolean")
			}
		case "release_kinds":
			a, ok := value.([]any)
			if !ok || slices.ContainsFunc(a, func(v any) bool { _, ok := v.(string); return !ok }) {
				issues.add(path, "expected a list of release kinds")
			}
		default:
			if _, ok := value.(string); !ok {
				issues.add(path, "expected text")
			}
		}
	}
	return values
}

func (issues *flowFieldIssues) checkTrigger(d model.FlowBuilderDraft, c flowBuilderCatalog) map[string]any {
	allowed := flowTriggerFields(d.TriggerType)
	if allowed == nil {
		issues.add("trigger_type", "choose a supported trigger")
		return nil
	}
	t := issues.checkConfig("trigger_config", d.TriggerConfig, allowed, nil)
	// A named state depends on the selected workflow. Defer that question
	// when setup must first disambiguate a workflow.
	knownWorkflow := slices.ContainsFunc(c.Workflows, func(w model.WorkflowWithStates) bool { return w.Workflow.ID == derefString(d.WorkflowID) })
	needsWorkflow := d.TriggerType == model.TriggerAgentRunApproved || (d.TriggerType == model.TriggerTaskStateEntered && (d.ActionType == model.ActionMoveToState || d.ActionType == model.ActionMergeBranch))
	deferState := needsWorkflow && !knownWorkflow && t["state_id"] == nil && t["state_type"] == nil
	if t != nil && !deferState {
		raw := d.TriggerConfig
		if len(raw) == 0 {
			raw = json.RawMessage(`{}`)
		}
		if err := validateRuleTrigger(d.TriggerType, raw); err != nil {
			issues.add("trigger_config", err.Error())
		}
	}
	if name, _ := t["repo_full_name"].(string); name != "" && !slices.ContainsFunc(c.Repositories, func(r flowBuilderRepository) bool { return r.FullName == name }) {
		issues.add("trigger_config.repo_full_name", "choose a connected repository")
	}
	if value, ok := t["state_type"].(string); ok && !slices.Contains([]string{model.PMStateTypeBacklog, model.PMStateTypeUnstarted, model.PMStateTypeStarted, model.PMStateTypeDone}, value) {
		issues.add("trigger_config.state_type", "unsupported state type")
	}
	return t
}

func (issues *flowFieldIssues) workflow(d model.FlowBuilderDraft, c flowBuilderCatalog, trigger map[string]any) *model.WorkflowWithStates {
	id := derefString(d.WorkflowID)
	state, _ := trigger["state_id"].(string)
	for _, w := range c.Workflows {
		hasState := state != "" && slices.ContainsFunc(w.States, func(s model.PMWorkflowState) bool { return s.ID == state })
		if id != "" && w.Workflow.ID == id {
			if state != "" && !hasState {
				issues.add("trigger_config.state_id", "choose a state in the selected workflow")
			}
			return &w
		}
		if id == "" && hasState {
			return &w
		}
	}
	if id != "" {
		issues.add("workflow_id", "choose an available workflow")
	} else if state != "" {
		issues.add("trigger_config.state_id", "choose an available workflow state")
	} else if d.ActionType == model.ActionMoveToState || d.ActionType == model.ActionMergeBranch || d.TriggerType == model.TriggerAgentRunApproved {
		issues.add("workflow_id", "choose a workflow before selecting its states")
	}
	return nil
}

func (issues *flowFieldIssues) checkAction(d model.FlowBuilderDraft, c flowBuilderCatalog, w *model.WorkflowWithStates) {
	fields, ok := customFlowActions[d.ActionType]
	if !ok {
		issues.add("action_type", "choose a supported action")
		return
	}
	// Older schedules carry this field through edits. New proposals use agent_id.
	if d.ActionType == model.ActionStartAgentRun {
		fields = append(slices.Clone(fields), "legacy_schedule_agent_id")
	}
	inherited := map[string]any{}
	if c.SourceRule != nil && c.SourceRule.ActionType == d.ActionType {
		var previous map[string]any
		if err := json.Unmarshal(c.SourceRule.ActionConfig, &previous); err != nil {
			issues.add("action_config", "could not read existing settings")
			return
		}
		for k, v := range previous {
			if !slices.Contains(fields, k) {
				inherited[k] = v
			}
		}
	}
	a := issues.checkConfig("action_config", d.ActionConfig, fields, inherited)
	if a == nil {
		return
	}
	for _, k := range slices.Sorted(maps.Keys(inherited)) {
		if !reflect.DeepEqual(inherited[k], a[k]) {
			issues.add("action_config."+k, "preserve the existing template-managed setting")
		}
	}
	switch d.ActionType {
	case model.ActionMoveToState:
		// Destination choices depend on the workflow. Suppress the cascading error.
		if w != nil && !slices.ContainsFunc(w.States, func(s model.PMWorkflowState) bool { return s.ID == a["target_state_id"] }) {
			issues.add("action_config.target_state_id", "choose a destination state in the selected workflow")
		}
	case model.ActionMergeBranch:
		if v, _ := a["target_branch"].(string); strings.TrimSpace(v) == "" {
			issues.add("action_config.target_branch", "choose a target branch")
		}
	case model.ActionStartAgentRun:
		issues.checkAgentTarget(d.TriggerType, a, c)
	}
}

func (issues *flowFieldIssues) checkAgentTarget(trigger string, a map[string]any, c flowBuilderCatalog) {
	agent, _ := a["agent_id"].(string)
	kind, _ := a["target_type"].(string)
	id, _ := a["target_id"].(string)
	target := kind
	git := isGitHubAutomationTrigger(trigger)
	if kind == "" {
		if id != "" || trigger == model.TriggerCron || (git && trigger != model.TriggerGitHubReleasePub) {
			issues.add("action_config.target_type", "choose an explicit target and its ID")
		} else if git {
			target = "repository"
		} else if trigger != "" {
			target = "task"
		}
	} else if !slices.Contains(customRunTargets, kind) {
		issues.add("action_config.target_type", "unsupported target type")
	} else if id == "" {
		issues.add("action_config.target_id", "choose the target for the selected type")
	} else if kind == "repository" && !slices.ContainsFunc(c.Repositories, func(r flowBuilderRepository) bool { return r.ID == id }) {
		issues.add("action_config.target_id", "choose a connected repository")
	} else if kind == "workspace" && id != c.WorkspaceID {
		issues.add("action_config.target_id", "use this workspace's ID")
	}
	i := slices.IndexFunc(c.Agents, func(row flowBuilderAgent) bool { return row.ID == agent })
	if i < 0 {
		issues.add("action_config.agent_id", "choose an available agent")
	} else if target != "" && slices.Contains(customRunTargets, target) && !slices.Contains(c.Agents[i].Targets, target) {
		issues.add("action_config.agent_id", "choose an agent that can run on "+target)
	}
	if output, ok := a["output"].(map[string]any); ok {
		if output["type"] != "docs_document" {
			issues.add("action_config.output.type", "choose docs_document")
		} else if space, _ := output["space_id"].(string); space == "" {
			issues.add("action_config.output.space_id", "choose an output space")
		}
	}
}

var customRunTargets = []string{"task", "epic", "repository", "workspace", "crm_deal", "crm_contact", "crm_company"}

func customFlowIssues(d model.FlowBuilderDraft, c flowBuilderCatalog) flowFieldIssues {
	issues := flowFieldIssues{}
	if strings.TrimSpace(d.Name) == "" || len(d.Name) > 200 {
		issues.add("name", "provide a descriptive name of up to 200 characters")
	}
	if id := derefString(d.TeamID); id != "" && !slices.ContainsFunc(c.Teams, func(t model.WorkspaceTeam) bool { return t.ID == id }) {
		issues.add("team_id", "choose a team in this workspace")
	}
	t := issues.checkTrigger(d, c)
	w := issues.workflow(d, c, t)
	issues.checkAction(d, c, w)
	if tz := d.ScheduleTimezone; tz != "" {
		if _, err := time.LoadLocation(tz); tz == "Local" || err != nil {
			issues.add("schedule_timezone", "choose a valid IANA timezone")
		}
	}
	return issues
}

// Resolve independent output and target references even when another field is
// missing. Database failures propagate separately from user-correctable issues.
func (s *DockChatService) checkCustomFlow(ctx context.Context, d model.FlowBuilderDraft, c flowBuilderCatalog) (flowFieldIssues, error) {
	issues := customFlowIssues(d, c)
	if err := validateFlowAgentOverrides(d, false); err != nil {
		issues.add("agent_overrides", err.Error())
	}
	var previousType string
	var previous json.RawMessage
	if c.SourceRule != nil {
		previousType, previous = c.SourceRule.TriggerType, c.SourceRule.TriggerConfig
	}
	if d.TriggerType != "" && len(d.TriggerConfig) > 0 {
		if err := s.flowBuilder.engine.validateSemanticConditionChange(c.WorkspaceID, d.TriggerType, d.TriggerConfig, previousType, previous); err != nil && !slices.ContainsFunc(issues, func(i flowFieldIssue) bool { return i.Message == err.Error() }) {
			issues.add("trigger_config.semantic_condition", err.Error())
		}
	}
	var action model.ActionConfigRunAgent
	if len(issues) == 0 {
		// Keep the runtime contract authoritative as supported actions evolve.
		if err := validateRuleAction(d.TriggerType, d.ActionType, d.ActionConfig); err != nil {
			issues.add("action_config", err.Error())
		}
	}
	if d.ActionType != model.ActionStartAgentRun || json.Unmarshal(d.ActionConfig, &action) != nil {
		return issues, nil
	}
	if out := action.Output; out != nil && out.Type == "docs_document" && out.SpaceID != "" {
		if err := s.chatRepo.ValidateFlowDocsReference(ctx, c.WorkspaceID, out.SpaceID, derefString(out.CollectionID), "any"); err != nil {
			var bad repository.FlowDocsReferenceError
			if !errors.As(err, &bad) {
				return nil, err
			}
			issues.add("action_config.output", err.Error())
		}
	}
	if action.TargetID != "" && slices.Contains([]string{"task", "epic", "crm_contact", "crm_deal", "crm_company"}, action.TargetType) {
		ok, err := s.chatRepo.FlowBuilderReferenceExists(ctx, c.WorkspaceID, action.TargetType, action.TargetID)
		if err != nil {
			return nil, err
		}
		if !ok {
			issues.add("action_config.target_id", "choose a target in this workspace")
		}
	}
	return issues, nil
}
