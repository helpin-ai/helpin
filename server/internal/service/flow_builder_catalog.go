package service

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	flowtemplates "github.com/helpin-ai/helpin/server/internal/templates"
)

type flowBuilderAgent struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Targets         []string `json:"targets"`
	PresetKey       string   `json:"preset_key,omitempty"`
	SourcePresetKey string   `json:"source_preset_key,omitempty"`
}
type flowBuilderRepository struct {
	ID       string `json:"id"`
	FullName string `json:"full_name"`
}
type flowBuilderTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"`
}
type flowBuilderCatalog struct {
	SourceRule         *model.AutomationRule      `json:"-"`
	WorkspaceName      string                     `json:"workspace_name"`
	WebsiteURL         *string                    `json:"website_url,omitempty"`
	Timezone           string                     `json:"timezone"`
	UTCOffsetMinutes   int                        `json:"utc_offset_minutes"`
	CurrentTime        string                     `json:"current_time"`
	Tools              []flowBuilderTool          `json:"tools,omitempty"`
	Skills             []model.SkillCatalogEntry  `json:"skills,omitempty"`
	Branches           []model.GitBranch          `json:"branches,omitempty"`
	WorkspaceID        string                     `json:"workspace_id"`
	Agents             []flowBuilderAgent         `json:"agents"`
	Repositories       []flowBuilderRepository    `json:"repositories"`
	Workflows          []model.WorkflowWithStates `json:"workflows"`
	Teams              []model.WorkspaceTeam      `json:"teams"`
	Template           *flowtemplates.Template    `json:"template,omitempty"`
	SemanticConditions bool                       `json:"semantic_conditions_available"`
}

func (s *DockChatService) flowDraftCatalog(ctx context.Context, chat *model.DockChat, actor *authorization.Actor, draft model.FlowBuilderDraft) (flowBuilderCatalog, error) {
	custom := chat.FlowBuilder.TemplateKey == ""
	c, err := s.loadFlowCatalog(ctx, chat, actor, custom)
	if err == nil && custom {
		err = s.addCustomDraftReferences(ctx, actor, draft, &c)
	}
	return c, err
}

// Setup reads only the reference types used by the selected template. Preview
// and save resolve custom drafts by exact reference. Templates use the full catalog for validation.
func (s *DockChatService) loadFlowCatalog(ctx context.Context, chat *model.DockChat, actor *authorization.Actor, templateSetup bool) (flowBuilderCatalog, error) {
	c := flowBuilderCatalog{WorkspaceID: chat.WorkspaceID, Timezone: "UTC", SourceRule: chat.FlowBuilder.SourceRule}
	workspace, err := s.commandService.workspaceRepo.GetByID(ctx, chat.WorkspaceID)
	if err != nil {
		return c, err
	}
	if workspace == nil {
		return c, fmt.Errorf("workspace not found")
	}
	c.WorkspaceName, c.WebsiteURL = workspace.Name, workspace.WebsiteURL
	if workspace.Timezone != "" {
		c.Timezone = workspace.Timezone
	}
	location, err := time.LoadLocation(c.Timezone)
	if err != nil {
		return c, fmt.Errorf("workspace timezone is invalid")
	}
	now := time.Now().In(location)
	_, offset := now.Zone()
	c.UTCOffsetMinutes, c.CurrentTime = offset/60, now.Format(time.RFC3339)
	if chat.FlowBuilder.TemplateKey != "" {
		tmpl, ok := s.flowBuilder.registry.Get(chat.FlowBuilder.TemplateKey)
		if !ok {
			return c, fmt.Errorf("template is no longer available")
		}
		c.Template = &tmpl
	}
	needs := func(kinds ...string) bool {
		return !templateSetup || c.Template != nil && slices.ContainsFunc(c.Template.Inputs, func(input flowtemplates.Input) bool {
			return slices.Contains(kinds, input.Type)
		})
	}
	if needs("agent") {
		agents, err := s.agentService.ListAgentsForActor(ctx, chat.WorkspaceID, actor)
		if err != nil {
			return c, err
		}
		for _, a := range agents {
			if templateSetup && c.Template != nil && c.Template.Agent.PickExisting != nil &&
				c.Template.Agent.PickExisting.Constraints.ValidateAgent(&a) != nil {
				continue
			}
			c.Agents = append(c.Agents, flowBuilderAgent{ID: a.ID, Name: a.Name, Targets: parseJSONStringSlice(a.AllowedTargets), PresetKey: a.PresetKey, SourcePresetKey: a.SourcePresetKey})
		}
	}
	if needs("repository", "branch") {
		repos, err := s.flowBuilder.engine.gitService.ListRepositories(ctx, chat.WorkspaceID)
		if err != nil {
			return c, err
		}
		for _, r := range repos {
			c.Repositories = append(c.Repositories, flowBuilderRepository{r.ID, r.FullName})
		}
	}
	if needs("workflow", "state", "workflow_state") {
		c.Workflows, err = s.flowBuilder.engine.workflowRepo.ListByWorkspace(ctx, chat.WorkspaceID)
		if err != nil {
			return c, err
		}
	}
	if needs("team") {
		c.Teams, err = s.commandService.workspaceRepo.ListTeams(ctx, chat.WorkspaceID)
		if err != nil {
			return c, err
		}
	}
	c.SemanticConditions = s.flowBuilder.engine.jevDecisions.SemanticConditionAvailability(chat.WorkspaceID).Available
	return c, nil
}

func flowTriggerFields(trigger string) []string {
	switch trigger {
	case model.TriggerTaskStateEntered:
		return []string{"state_id", "state_type", "semantic_condition"}
	case model.TriggerAgentRunApproved:
		return []string{"state_id", "semantic_condition"}
	case model.TriggerCron:
		return []string{"schedule", "category", "preset"}
	case model.TriggerGitHubPush, model.TriggerGitLabPush:
		return []string{"repo_full_name", "branch", "semantic_condition"}
	case model.TriggerGitHubPROpened, model.TriggerGitHubPRMerged, model.TriggerGitHubPRClosed, model.TriggerGitHubPRReviewReq, model.TriggerGitLabMROpened, model.TriggerGitLabMRMerged, model.TriggerGitLabMRClosed:
		return []string{"repo_full_name", "base_branch", "semantic_condition"}
	case model.TriggerGitHubReleasePub, model.TriggerGitLabReleasePub:
		return []string{"repo_full_name", "tag_name", "tag_pattern", "release_kinds", "include_prerelease", "semantic_condition"}
	case model.TriggerGitHubCheckSuite, model.TriggerGitLabPipeline:
		return []string{"repo_full_name", "branch", "conclusion", "semantic_condition"}
	default:
		return nil
	}
}
