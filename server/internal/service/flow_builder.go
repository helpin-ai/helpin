package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	flowtemplates "github.com/helpin-ai/helpin/server/internal/templates"
)

type flowBuilderDependencies struct {
	engine    *AutomationRuleEngine
	registry  *flowtemplates.Registry
	installer *flowtemplates.Installer
}

func (s *DockChatService) SetFlowBuilder(engine *AutomationRuleEngine, registry *flowtemplates.Registry, installer *flowtemplates.Installer) *DockChatService {
	s.flowBuilder = &flowBuilderDependencies{engine, registry, installer}
	return s
}

func flowBuilderTools() []string {
	return []string{"get_flow_builder_context", "preview_flow", "save_flow", "request_user_input", "request_approval", "list_spaces", "list_collections", "search_workspace", "list_tasks", "list_deals", "list_contacts"}
}

func isFlowBuilderRun(run *model.AgentRun) bool {
	if run == nil || run.DockChatID == nil || strings.TrimSpace(*run.DockChatID) == "" || run.TargetType != "workspace" || run.TargetID != run.WorkspaceID {
		return false
	}
	var input model.AgentRunInputPayload
	return json.Unmarshal(run.Input, &input) == nil && !input.ExecutionEnabled && sameNormalizedToolSet(input.AllowedTools, flowBuilderTools())
}

const flowBuilderInstructions = `<flow_builder_instructions>
This conversation exclusively builds or edits one automation flow. If current.source_rule exists, first describe its current behavior in one concise prose paragraph, bolding key names, triggers and conditions with Markdown, then ask "What would you like to change?" Do not propose or save changes until the user requests them. Preserve its identity and all unchanged settings. After revisions, ask whether to save the changes; save_flow updates this existing flow. Do not delegate, execute the proposed work, or create unrelated resources. Call get_flow_builder_context with no arguments first. For a selected template it returns the setup fields, defaults, missing_inputs, and relevant workspace choices. Ask for the missing inputs together before calling preview_flow. Use supplied defaults unless the user asks to change them. Never use preview_flow to discover fields or try guessed IDs. If the response includes next_offsets, use the offset or search by name with query. For custom flows batch relevant name searches in lookups. Use an unambiguous exact match directly; ask which repository if several share a short name. Filter agents by target_type and states by workflow_id. Use the matched repository as the agent target when that is the user's intent. Supply a descriptive name. Check partial drafts with get_flow_builder_context; group independent questions and resolve the workflow before its states. Preview complete requests directly. Use real IDs from tools. Never invent agents, repositories, teams, states, or supported triggers. Do not select a team unless the user specifies one. Preserve the chosen template and its defaults; ask only for missing required inputs or genuine ambiguity. Use request_user_input for concise questions with named options; never ask for IDs. For a selected template, provide template_inputs and optional agent_name/agent_overrides to preview_flow; the installer derives its trigger/action and new agent. For custom flows provide the supported trigger/action configuration. Omitted draft settings and config fields are preserved on revisions. To remove a trigger/action filter set its config value to null; use an empty string to clear description, team_id, workflow_id or semantic_condition. Always supply a new summary when revising template-specific behavior. Existing installer-owned action fields must remain unchanged when editing; the tool identifies these fields. Schedules use five-field cron in UTC. Use the returned workspace timezone as the user's default. Clarify only an ambiguous or explicitly different timezone. Convert local times using utc_offset_minutes, including day/week rollover, and set schedule_timezone to the user's IANA timezone for review. UTC schedules are fixed; do not promise daylight-saving adjustment. The preview includes actual upcoming local times; check these against the request. Only when choosing a different branch is needed, call get_flow_builder_context with repository_id; working_branch may intentionally be a new branch. Only when the user asks to customize a template-created agent, call get_flow_builder_context with include_agent_options=true; use catalog tool names and skill keys/IDs, including required tools. All former template settings are supported: agent_name, system_prompt, approval_mode, allowed_targets, allowed_tools, skills and max_concurrent_runs. Only create-mode templates accept agent overrides. Match pick_existing preset/target constraints to the available agents. Respect template depends_on, show_if and space_type constraints; skip hidden fields. Use workspace_name/website_url for company defaults when applicable, and confirm ambiguity rather than guessing. A scheduled agent needs an explicit target. Preserve any supplied condition. Exact conditions use supported trigger filters; meaning-based conditions use semantic_condition.text only when available. Conditions are ANDed with trigger filters; express any/all semantic logic clearly in that text. Never silently drop an unsupported condition or promise unsupported event data.
Once the choices are settled, call preview_flow. Write summary for the final review using the selected settings and human-readable names. For a simple flow use one sentence. For several decisions use two or three short Markdown bullets, one idea per bullet. Lead with the outcome. Include the destination and scope, what changes automatically or waits for review, and any limits or exceptions that affect the outcome. For an edit, lead with what the user is changing. Bold only the names or choices people need to spot. Aim for fewer than 60 words, keeping consequential settings even if they need more space.
The confirmation card already shows the flow name, trigger, filters, schedule, agent, run approval policy and active or paused state. Use the summary for details the card does not already explain. For example, a merged-PR docs flow might say:
- Check articles in **Help Center / Getting started** for outdated instructions.
- Send edits to existing articles for **review**.
Use only choices that apply to this draft. Keep the saved description in plain prose. Fix validation errors or ask the missing question. Finish all required questions before requesting approval. Keep validation notes, placeholders, tool names and raw IDs out of the review.
After a successful final preview, call request_approval with phase="flow_confirm", a short create or save question in summary, and action={"revision":"<returned revision>"}. The card displays the reviewed draft. Show the summary there once. If the user requests changes, revise the preview and request approval for the new revision. Call save_flow with only approval_interaction_id after explicit approval of that revision. Report success only when save_flow returns a flow ID. In one sentence, confirm whether the named flow was created or updated and whether it is active or paused, using the returned flow. If a request is unsupported, explain the specific limitation and offer a supported alternative without changing the user's intent on your own.
</flow_builder_instructions>`

func (s *DockChatService) authorizeFlowBuilder(ctx context.Context, chat *model.DockChat, userID string) (*authorization.Actor, error) {
	if s.flowBuilder == nil || s.authz == nil || chat == nil || chat.UserID != userID || chat.FlowBuilder == nil || chat.ArchivedAt != nil {
		return nil, fmt.Errorf("flow builder is unavailable")
	}
	actor, err := s.authz.ResolveActor(ctx, chat.WorkspaceID, userID)
	if err != nil {
		return nil, err
	}
	allowed, err := s.authz.CanAccessModule(ctx, actor, model.ModuleAutomation)
	if err != nil {
		return nil, err
	}
	if !allowed || !s.authz.Can(actor, authorization.PermPMAdminAutomations) {
		return nil, fmt.Errorf("automation management permission is required")
	}
	return actor, nil
}

func (s *DockChatService) createFlowBuilderChat(ctx context.Context, workspaceID, userID string, req model.CreateDockChatRequest) (*model.DockChat, error) {
	if req.CoverageGapID != nil || req.SupportConversationID != nil || req.ModuleID != nil || req.ExecutionEnabled || (req.Visibility != nil && *req.Visibility != model.DockChatVisibilityPrivate) {
		return nil, fmt.Errorf("flow builder conversations must be private")
	}
	chat := &model.DockChat{ID: uuid.NewString(), WorkspaceID: workspaceID, UserID: userID, Title: "New flow", Visibility: model.DockChatVisibilityPrivate, FlowBuilder: &model.FlowBuilderState{TemplateKey: strings.TrimSpace(req.FlowTemplateKey)}}
	if _, err := s.authorizeFlowBuilder(ctx, chat, userID); err != nil {
		return nil, err
	}
	if req.FlowID != "" {
		if req.FlowTemplateKey != "" {
			return nil, fmt.Errorf("choose a flow or a template")
		}
		rule, err := s.flowBuilder.engine.GetRule(ctx, workspaceID, req.FlowID)
		if err != nil {
			return nil, err
		}
		if rule == nil {
			return nil, fmt.Errorf("flow not found")
		}
		if rule.TriggerType == model.CRMPlaybookWorkDue {
			return nil, fmt.Errorf("manage this flow from its CRM Playbook")
		}
		chat.Title = rule.Name
		chat.FlowBuilder.SourceRule = rule
		chat.FlowBuilder.Draft = &model.FlowBuilderDraft{Name: rule.Name, Description: rule.Description, TeamID: rule.TeamID, WorkflowID: rule.WorkflowID, TriggerType: rule.TriggerType, TriggerConfig: rule.TriggerConfig, ActionType: rule.ActionType, ActionConfig: rule.ActionConfig, Paused: !rule.Enabled}
	}
	if chat.FlowBuilder.TemplateKey != "" {
		tmpl, ok := s.flowBuilder.registry.Get(chat.FlowBuilder.TemplateKey)
		if !ok {
			return nil, fmt.Errorf("template not found")
		}
		chat.Title = tmpl.Name
	}
	if chat.FlowBuilder.Draft != nil {
		actor, err := s.authorizeFlowBuilder(ctx, chat, userID)
		if err != nil {
			return nil, err
		}
		catalog, err := s.flowDraftCatalog(ctx, chat, actor, *chat.FlowBuilder.Draft)
		if err != nil {
			return nil, err
		}
		if err := s.labelFlowDraft(ctx, chat, chat.FlowBuilder.Draft, catalog); err != nil {
			return nil, err
		}
	}
	if err := s.chatRepo.Create(ctx, chat); err != nil {
		return nil, err
	}
	return chat, nil
}

func (s *DockChatService) saveFlowBuilderState(ctx context.Context, chat *model.DockChat) error {
	raw, err := json.Marshal(chat.FlowBuilder)
	if err != nil {
		return err
	}
	return s.chatRepo.Update(ctx, chat.WorkspaceID, chat.ID, map[string]interface{}{"flow_builder": string(raw)})
}

func (s *DockChatService) previewFlow(ctx context.Context, chat *model.DockChat, actor *authorization.Actor, draft model.FlowBuilderDraft) (*model.FlowBuilderState, error) {
	catalog, err := s.flowDraftCatalog(ctx, chat, actor, draft)
	if err != nil {
		return nil, err
	}
	if chat.FlowBuilder.CreatedFlowID != "" {
		return nil, fmt.Errorf("this flow has already been saved")
	}
	createsAgent := catalog.Template != nil && catalog.Template.Agent.Create != nil
	chat.FlowBuilder.CreatesAgent = createsAgent
	if catalog.Template != nil {
		if err := validateFlowAgentOverrides(draft, createsAgent); err != nil {
			return nil, err
		}
		if err := s.validateFlowAgentTools(ctx, chat.WorkspaceID, draft); err != nil {
			return nil, err
		}
		chat.FlowBuilder.TemplateVersion = catalog.Template.Version
		draft.TemplateInputs = effectiveFlowTemplateInputs(*catalog.Template, draft.TemplateInputs)
		missing := flowtemplates.MissingRequiredInputs(*catalog.Template, draft.TemplateInputs)
		if strings.TrimSpace(draft.Summary) == "" {
			missing = append(missing, "summary (describe the selected behavior and active settings)")
		}
		if len(missing) > 0 {
			return nil, fmt.Errorf("required for preview: %s", strings.Join(missing, ", "))
		}
		if err := s.validateFlowTemplateReferences(ctx, chat.WorkspaceID, *catalog.Template, draft.TemplateInputs, catalog); err != nil {
			return nil, err
		}
		preview, err := s.flowBuilder.installer.Preview(ctx, flowTemplateInstallRequest(chat, draft))
		if err != nil {
			return nil, err
		}
		draft.Name = preview.Rule.Name
		draft.Description = preview.Rule.Description
		draft.TeamID = preview.Rule.TeamID
		draft.WorkflowID = preview.Rule.WorkflowID
		draft.TriggerType = preview.Rule.TriggerType
		draft.TriggerConfig = preview.Rule.TriggerConfig
		draft.ActionType = preview.Rule.ActionType
		draft.ActionConfig = preview.Rule.ActionConfig
		chat.FlowBuilder.Agent = preview.Agent
		if err := s.validateFlowDraft(ctx, chat.WorkspaceID, draft, chat.FlowBuilder.SourceRule); err != nil {
			return nil, err
		}
	} else {
		issues, err := s.checkCustomFlow(ctx, draft, catalog)
		if err != nil {
			return nil, err
		}
		if err := issues.err(); err != nil {
			return nil, err
		}
	}
	latest, err := s.chatRepo.LatestFlowBuilderUserMessage(ctx, chat.WorkspaceID, chat.ID)
	if err != nil {
		return nil, err
	}
	if err := s.labelFlowDraft(ctx, chat, &draft, catalog); err != nil {
		return nil, err
	}
	if err := setFlowSchedulePreview(chat.FlowBuilder, &draft, catalog.Timezone, time.Now()); err != nil {
		return nil, err
	}
	chat.FlowBuilder.Draft = &draft
	chat.FlowBuilder.Revision = uuid.NewString()
	chat.FlowBuilder.UserMessageID = latest
	if err := s.saveFlowBuilderState(ctx, chat); err != nil {
		return nil, err
	}
	return chat.FlowBuilder, nil
}

func flowTemplateInstallRequest(chat *model.DockChat, d model.FlowBuilderDraft) flowtemplates.InstallRequest {
	return flowtemplates.InstallRequest{WorkspaceID: chat.WorkspaceID, TemplateKey: chat.FlowBuilder.TemplateKey, ActorID: chat.UserID, Name: d.Name, Description: derefString(d.Description), AgentName: d.AgentName, Inputs: d.TemplateInputs, AgentOverrides: d.AgentOverrides, Paused: d.Paused, SemanticCondition: d.SemanticCondition}
}

func (s *DockChatService) validateFlowDraft(ctx context.Context, workspaceID string, d model.FlowBuilderDraft, previous *model.AutomationRule) error {
	e := s.flowBuilder.engine
	if d.SemanticCondition != "" {
		var fields map[string]any
		if err := json.Unmarshal(d.TriggerConfig, &fields); err != nil {
			return err
		}
		fields["semantic_condition"] = map[string]string{"text": d.SemanticCondition}
		var err error
		d.TriggerConfig, err = json.Marshal(fields)
		if err != nil {
			return err
		}
	}
	if err := e.validateRuleRequest(d.TriggerType, d.TriggerConfig, d.ActionType, d.ActionConfig); err != nil {
		return err
	}
	previousTrigger := ""
	var previousConfig json.RawMessage
	if previous != nil {
		previousTrigger = previous.TriggerType
		previousConfig = previous.TriggerConfig
	}
	if err := e.validateSemanticConditionChange(workspaceID, d.TriggerType, d.TriggerConfig, previousTrigger, previousConfig); err != nil {
		return err
	}
	var cfg model.ActionConfigRunAgent
	if d.ActionType != model.ActionStartAgentRun {
		return nil
	}
	if err := json.Unmarshal(d.ActionConfig, &cfg); err != nil {
		return err
	}
	if cfg.Output != nil {
		if cfg.Output.Type != "docs_document" {
			return fmt.Errorf("unsupported flow output")
		}
		if cfg.Output.SpaceID == "" {
			return fmt.Errorf("choose an output space")
		}
		if err := s.chatRepo.ValidateFlowDocsReference(ctx, workspaceID, cfg.Output.SpaceID, derefString(cfg.Output.CollectionID), "any"); err != nil {
			return err
		}
	}
	if cfg.TargetType != "" && cfg.TargetType != "workspace" {
		exists, err := s.chatRepo.FlowBuilderReferenceExists(ctx, workspaceID, cfg.TargetType, cfg.TargetID)
		if err != nil {
			return err
		}
		if !exists {
			return fmt.Errorf("target is not in this workspace")
		}
	}
	return nil
}

func (s *DockChatService) validateFlowTemplateReferences(ctx context.Context, workspaceID string, tmpl flowtemplates.Template, inputs map[string]any, c flowBuilderCatalog) error {
	known := map[string]bool{"additional_instructions": true}
	for _, input := range tmpl.Inputs {
		known[input.Key] = true
		if !flowtemplates.InputVisible(input, inputs) {
			continue
		}
		value, _ := inputs[input.Key].(string)
		if value == "" {
			continue
		}
		switch input.Type {
		case "agent":
			found := false
			for _, a := range c.Agents {
				if a.ID == value {
					found = true
				}
			}
			if !found {
				return fmt.Errorf("choose an available agent")
			}
		case "state", "workflow_state":
			found := false
			dependency, _ := inputs[input.DependsOn].(string)
			if input.DependsOn != "" && dependency == "" {
				return fmt.Errorf("choose %s before %s", input.DependsOn, input.Label)
			}
			teamDependency := strings.Contains(input.DependsOn, "team")
			for _, w := range c.Workflows {
				if dependency != "" && ((teamDependency && derefString(w.Workflow.TeamID) != dependency) || (!teamDependency && w.Workflow.ID != dependency)) {
					continue
				}
				for _, state := range w.States {
					if state.ID == value {
						found = true
					}
				}
			}
			if !found {
				return fmt.Errorf("choose a state in the selected workflow")
			}
		case "space":
			spaceType := flowTemplateSpaceType(input)
			if err := s.chatRepo.ValidateFlowDocsReference(ctx, workspaceID, value, "", spaceType); err != nil {
				return err
			}
		case "collection":
			space, _ := inputs[input.DependsOn].(string)
			if input.DependsOn != "" && space == "" {
				return fmt.Errorf("choose a space before %s", input.Label)
			}
			if err := s.chatRepo.ValidateFlowDocsReference(ctx, workspaceID, space, value, "any"); err != nil {
				return err
			}
		case "repository", "workflow", "team", "task", "epic":
			exists, err := s.chatRepo.FlowBuilderReferenceExists(ctx, workspaceID, input.Type, value)
			if err != nil {
				return err
			}
			if !exists {
				return fmt.Errorf("%s is not in this workspace", input.Label)
			}
		}
	}
	for key := range inputs {
		if !known[key] {
			return fmt.Errorf("unsupported template input %q", key)
		}
	}
	return nil
}

func (s *DockChatService) labelFlowDraft(ctx context.Context, chat *model.DockChat, d *model.FlowBuilderDraft, c flowBuilderCatalog) error {
	labels := map[string]string{}
	for _, agent := range c.Agents {
		labels[agent.ID] = agent.Name
	}
	for _, team := range c.Teams {
		labels[team.ID] = team.Name
	}
	var cfg model.ActionConfigRunAgent
	if d.ActionType == model.ActionStartAgentRun {
		if err := json.Unmarshal(d.ActionConfig, &cfg); err != nil {
			return err
		}
		refs := map[string]string{cfg.TargetType: cfg.TargetID}
		if cfg.Output != nil {
			refs["space"] = cfg.Output.SpaceID
			refs["collection"] = derefString(cfg.Output.CollectionID)
		}
		for kind, id := range refs {
			if id == "" {
				continue
			}
			name, err := s.chatRepo.FlowBuilderReferenceLabel(ctx, chat.WorkspaceID, kind, id)
			if err != nil {
				return err
			}
			labels[id] = name
		}
	}
	if chat.FlowBuilder.CreatesAgent && chat.FlowBuilder.Agent != nil && len(chat.FlowBuilder.Agent.Skills) > 0 {
		catalog, err := s.agentService.ListSkillCatalog(ctx, chat.WorkspaceID)
		if err != nil {
			return err
		}
		for _, skill := range catalog.Skills {
			labels[skill.Key] = skill.Title
			if skill.ID != nil {
				labels[*skill.ID] = skill.Title
			}
		}
	}
	chat.FlowBuilder.Labels = labels
	return nil
}
