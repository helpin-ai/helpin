package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	sdk "github.com/helpin-ai/agent-runtime-go"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/agentcontract"
	"github.com/helpin-ai/helpin/server/internal/agentskills"
	"github.com/helpin-ai/helpin/server/internal/aiusage"
	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/automationcatalog"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/websocket"
)

type supportRunSummary struct {
	DraftReply *supportDraftReply `json:"draft_reply,omitempty"`
}

type supportDraftReply struct {
	Content           string  `json:"content"`
	IsInternal        bool    `json:"is_internal"`
	SenderDisplayName *string `json:"sender_display_name,omitempty"`
	ApprovalRequired  bool    `json:"approval_required"`
}

const stuckPostRunThreshold = 2 * time.Minute
const staleQueuedRunThreshold = 30 * time.Second
const defaultSystemEpicPlannerName = "Atlas"

var (
	ErrAssignedAgentNotFound = errors.New("assigned agent not found")
	// ErrDockRunNotFound hides missing and non-owned runs behind one safe error.
	ErrDockRunNotFound = errors.New("dock agent run not found")
	// ErrDockRunInvalidCursor is returned for malformed run pagination cursors.
	ErrDockRunInvalidCursor = errors.New("invalid dock run cursor")
)

const supportAutoTriggerType = "support.auto"

var (
	ErrWorkspacePresetVersionNotFound = errors.New("workspace preset version not found")
	ErrWorkspacePresetVersionPinned   = errors.New("workspace preset version is pinned")
)

func defaultSystemAgentNameForPresetKey(presetKey string) string {
	switch normalizePresetKey(presetKey) {
	case model.AgentPresetEpicPlanner:
		return defaultSystemEpicPlannerName
	case model.AgentPresetTaskPlanner:
		return "Scribe"
	case model.AgentPresetCRMOperator:
		return "Beacon"
	case model.AgentPresetSupportAgent:
		return "Echo"
	case model.AgentPresetDocumentationAgent:
		return "Quill"
	case model.AgentPresetMarketer:
		return "Mira"
	case model.AgentPresetCodeBuilder:
		return "Forge"
	case model.AgentPresetReviewAgent:
		return "Lens"
	case model.AgentPresetCommandAgent:
		return "Sub-agent"
	case model.AgentPresetAskAgent:
		return "Ask Agent"
	case model.AgentPresetHelpAssistant:
		return "Help assistant"
	default:
		return "Agent"
	}
}

func manualRunTriggerContext() *model.AgentRunTriggerContext {
	now := time.Now().UTC()
	return &model.AgentRunTriggerContext{
		Source:      model.AgentRunTriggerSourceManual,
		TriggerType: model.AgentRunTriggerTypeManual,
		FiredAt:     &now,
	}
}

func systemRunTriggerContext(triggerType string) *model.AgentRunTriggerContext {
	triggerType = strings.TrimSpace(triggerType)
	if triggerType == "" {
		return nil
	}
	now := time.Now().UTC()
	return &model.AgentRunTriggerContext{
		Source:      model.AgentRunTriggerSourceSystem,
		TriggerType: triggerType,
		FiredAt:     &now,
	}
}

func agentRunActivityMetadata(agent *model.Agent, run *model.AgentRun, action string) map[string]interface{} {
	md := map[string]interface{}{
		"run_action":   action,
		"runtime_kind": string(run.RuntimeKind),
		"run_id":       run.ID,
	}
	var input struct {
		Trigger model.AgentRunTriggerContext `json:"trigger"`
	}
	if json.Unmarshal(run.Input, &input) == nil && input.Trigger.Source != "" {
		md["trigger_source"] = input.Trigger.Source
	}
	if agent != nil {
		md["agent_id"] = agent.ID
		md["agent_name"] = agent.Name
		if agent.PresetKey != "" {
			md["agent_preset_key"] = agent.PresetKey
		}
	}
	return md
}

func agentRunActivityNoteSnippet(content string) string {
	snippet := strings.Join(strings.Fields(content), " ")
	runes := []rune(snippet)
	if len(runes) <= 80 {
		return snippet
	}
	return string(runes[:77]) + "..."
}

func agentRunActivityActionForResumeIntent(intent string) string {
	switch intent {
	case model.AgentRunResumeIntentApprove:
		return "approved"
	case model.AgentRunResumeIntentRequestChanges:
		return "changes_requested"
	case model.AgentRunResumeIntentReply:
		return "note_added"
	default:
		return ""
	}
}

func agentRunActivityExtraForMessage(intent string, message *model.AgentRunMessage) map[string]interface{} {
	if intent != model.AgentRunResumeIntentReply || message == nil {
		return nil
	}
	snippet := agentRunActivityNoteSnippet(message.Content)
	if snippet == "" {
		return nil
	}
	return map[string]interface{}{"note_snippet": snippet}
}

func agentRuntimeRunID(run *model.AgentRun) (string, bool) {
	if run == nil || run.ExternalRuntime == nil || run.ExternalRuntimeID == nil {
		return "", false
	}
	if strings.TrimSpace(*run.ExternalRuntime) != agentRuntimeName {
		return "", false
	}
	runtimeRunID := strings.TrimSpace(*run.ExternalRuntimeID)
	return runtimeRunID, runtimeRunID != ""
}

func buildAgentRunInputPayload(targetType, targetID string, trigger *model.AgentRunTriggerContext, event *model.AgentRunEventContext, output *model.AgentRunOutputContext, additionalContext *string, allowedTools []string, workspaceContexts ...*model.AgentRunWorkspaceContext) ([]byte, error) {
	var workspaceContext *model.AgentRunWorkspaceContext
	if len(workspaceContexts) > 0 {
		workspaceContext = workspaceContexts[0]
	}
	payload := model.AgentRunInputPayload{
		Trigger:          trigger,
		Event:            event,
		Output:           output,
		AllowedTools:     normalizeStringSlice(allowedTools),
		WorkspaceContext: workspaceContext,
	}
	payload.SetTarget(targetType, targetID)
	if additionalContext != nil {
		payload.AdditionalContext = strings.TrimSpace(*additionalContext)
	}
	return json.Marshal(payload)
}

func (s *AgentService) workspaceContextForRun(ctx context.Context, workspaceID string) (*model.AgentRunWorkspaceContext, error) {
	if s == nil || s.workspaceRepo == nil {
		return nil, nil
	}
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		return nil, nil
	}
	ws, err := s.workspaceRepo.GetByID(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("get workspace context: %w", err)
	}
	if ws == nil {
		return nil, nil
	}
	companyProductContext := strings.TrimSpace(derefString(ws.CompanyProductContext))
	if companyProductContext == "" {
		companyProductContext = strings.TrimSpace(derefString(ws.Description))
	}
	workspaceContext := &model.AgentRunWorkspaceContext{
		Name:                  strings.TrimSpace(ws.Name),
		WebsiteURL:            strings.TrimSpace(derefString(ws.WebsiteURL)),
		CompanyProductContext: companyProductContext,
	}
	if workspaceContext.WebsiteURL == "" && workspaceContext.CompanyProductContext == "" {
		return nil, nil
	}
	return workspaceContext, nil
}

// delegatesRunToAgentRuntime is the launch-time delegation decision. Agent
// Runtime is the only execution path: every run with an agent and a target
// type delegates when AGENT_RUNTIME_LAUNCH_ENABLED is on. When the flag is
// off (or the runtime client is not configured) run starts fail loudly —
// there is no local executor fallback.
func (s *AgentService) delegatesRunToAgentRuntime(agent *model.Agent, targetType string) bool {
	if s == nil || !s.agentRuntimeLaunchEnabled {
		return false
	}
	return agent != nil && strings.TrimSpace(targetType) != ""
}

func shouldRetryAgentRuntimeStart(err error) bool {
	if err == nil {
		return false
	}
	var clientErr interface{ ClientError() bool }
	if errors.As(err, &clientErr) {
		return !clientErr.ClientError()
	}
	return !strings.Contains(err.Error(), " returned 4")
}

func runtimeAgentFromHelpinAgent(agent *model.Agent, appID string) AgentRuntimeAgent {
	if agent == nil {
		return AgentRuntimeAgent{}
	}
	if isExternalA2AAgent(agent) {
		return runtimeAgentFromExternalA2AAgent(agent, appID)
	}
	effectiveSystemPrompt := strings.TrimSpace(derefString(agent.SystemPrompt))
	if effectiveSystemPrompt == "" {
		if prompt := agentcontract.BuiltInPresetPrompt(strings.TrimSpace(agent.EffectivePresetKey())); prompt != nil {
			effectiveSystemPrompt = strings.TrimSpace(*prompt)
		}
	}
	effectiveSystemPrompt = agentcontract.EnsureSupportRuntimeDeliveryContract(agent.EffectivePresetKey(), effectiveSystemPrompt)
	effectiveSystemPrompt = agentcontract.EnsureAskAgentExecutionPolicy(agent.EffectivePresetKey(), effectiveSystemPrompt)
	effectiveSystemPrompt = agentcontract.EnsureDocumentArtifactEmbeddingPolicy(agent.EffectivePresetKey(), effectiveSystemPrompt)
	out := AgentRuntimeAgent{
		ID:                    strings.TrimSpace(agent.ID),
		AppID:                 strings.TrimSpace(appID),
		Name:                  strings.TrimSpace(agent.Name),
		RuntimeKind:           strings.TrimSpace(agent.RuntimeKind),
		Provider:              strings.TrimSpace(derefString(agent.Provider)),
		Model:                 strings.TrimSpace(derefString(agent.Model)),
		SystemPrompt:          effectiveSystemPrompt,
		Skills:                runtimeSkillRefsFromHelpinAgent(agent),
		AllowedTools:          withRequestedPublishTool(parseJSONStringSlice(agent.AllowedTools)),
		AllowedTargets:        parseJSONStringSlice(agent.AllowedTargets),
		ApprovalMode:          strings.TrimSpace(agent.ApprovalMode),
		DefaultInvocationMode: strings.TrimSpace(agent.DefaultInvocationMode),
	}
	// Ask Agent's repository reads are a managed Dock capability. Merge the
	// current preset surface at the final runtime boundary as well as during
	// preset reconciliation so an existing row with a stale allowed_tools
	// snapshot can use newly shipped read-only tools immediately.
	if normalizePresetKey(agent.EffectivePresetKey()) == model.AgentPresetAskAgent {
		out.AllowedTools = appendPresetTools(out.AllowedTools, askAgentPresetTools())
	}
	// Managed support capabilities must also reach existing preset copies.
	if normalizePresetKey(agent.EffectivePresetKey()) == model.AgentPresetSupportAgent {
		out.AllowedTools = appendPresetTools(out.AllowedTools, []string{"skip_support_reply", "send_support_progress", "add_support_conversation_note", "request_support_email_verification"})
	}
	// The help assistant's surface is fixed: stale rows get the current tools
	// and never more.
	if normalizePresetKey(agent.EffectivePresetKey()) == model.AgentPresetHelpAssistant {
		out.AllowedTools = slices.Clone(agentcontract.HelpAssistantTools)
		out.AllowedTargets = []string{model.HelpAssistantTurnTarget}
	}
	if normalizePresetKey(agent.EffectivePresetKey()) == model.AgentPresetCommandAgent && !slices.Contains(out.AllowedTargets, supportInvestigationTarget) {
		out.AllowedTargets = append(out.AllowedTargets, supportInvestigationTarget)
	}
	// Preview uses an isolated host target, while retaining the saved agent prompt.
	if slices.Contains(out.AllowedTargets, "support_conversation") && !slices.Contains(out.AllowedTargets, supportPreviewTarget) {
		out.AllowedTargets = append(out.AllowedTargets, supportPreviewTarget)
	}

	// Ask Agent owns skill discovery as a managed Dock capability. Keep those
	// tools registered even before a workspace assigns optional skills; an
	// empty discovery result is valid and the run contract must still match.
	if usesVersionOwnedSystemPrompt(agent) &&
		normalizePresetKey(agent.EffectivePresetKey()) != model.AgentPresetAskAgent &&
		!hasAvailableRuntimeSkills(out.Skills) {
		out.AllowedTools = slices.DeleteFunc(out.AllowedTools, func(toolName string) bool {
			switch agentcontract.CanonicalToolName(toolName) {
			case agentcontract.ToolFindSkills, agentcontract.ToolReadSkill:
				return true
			default:
				return false
			}
		})
	}
	if len(agent.ExecutionConfig) > 0 && strings.TrimSpace(string(agent.ExecutionConfig)) != "null" {
		out.ExecutionConfig = append([]byte(nil), agent.ExecutionConfig...)
	}
	out.ExecutionConfig = withAgentRuntimeExecutionConfig(out.ExecutionConfig, agent)
	if out.RuntimeKind == "" {
		out.RuntimeKind = "native_sdk"
	}
	if out.ApprovalMode == "" || out.ApprovalMode == "preset_default" {
		out.ApprovalMode = "never"
	}
	if out.DefaultInvocationMode == "" {
		out.DefaultInvocationMode = model.InvocationModeAutonomous
	}
	return out
}

func hasAvailableRuntimeSkills(refs []AgentRuntimeSkillRef) bool {
	for _, ref := range refs {
		var values map[string]any
		if json.Unmarshal(ref.Config, &values) == nil && strings.TrimSpace(fmt.Sprint(values[runtimeSkillRoleConfigKey])) == "available" {
			return true
		}
	}
	return false
}

const runtimeSkillRoleConfigKey = "runtime_skill_role"

func runtimeSkillRefsFromHelpinAgent(agent *model.Agent) []AgentRuntimeSkillRef {
	if agent == nil {
		return nil
	}
	refs := runtimeSkillRefsFromHelpin(agentskills.EffectiveRuntimeRefs(agent), agent.RuntimeKind)
	preset, ok := agentPresetVersionDefinition(agent.EffectivePresetKey(), agent.EffectivePresetVersionKey())
	if !ok {
		// Workspace-pinned versions do not use the built-in skill fallback.
		// Materialize the managed workflow at launch, preserving their other refs.
		key := normalizePresetKey(agent.EffectivePresetKey())
		if agent.IsSystem && (key == model.AgentPresetAskAgent || key == model.AgentPresetDocumentationAgent) &&
			len(filterAvailableSkillsForAllowedTools([]string{"document_editing"}, parseJSONStringSlice(agent.AllowedTools), nil)) > 0 &&
			helpinSkillRefSupportsRuntime(model.AgentSkillRef{Key: "document_editing"}, agent.RuntimeKind) {
			for i := range refs {
				if refs[i].Key == "document_editing" && refs[i].SkillID == "" {
					refs[i].Config = withRuntimeSkillRole(refs[i].Config, "available")
					return refs
				}
			}
			refs = append(refs, AgentRuntimeSkillRef{Key: "document_editing", Config: withRuntimeSkillRole(nil, "available")})
		}
		return refs
	}
	availableKeys := make(map[string]bool, len(preset.AvailableSkills))
	for _, key := range preset.AvailableSkills {
		key = agentcontract.CanonicalBuiltInSkillKey(key)
		if key != "" {
			availableKeys[key] = true
		}
	}
	availableRefs := make([]AgentRuntimeSkillRef, 0, len(preset.AvailableSkills))
	seenAvailableKeys := make(map[string]bool, len(preset.AvailableSkills))
	for _, ref := range refs {
		key := agentcontract.CanonicalBuiltInSkillKey(ref.Key)
		if !availableKeys[key] {
			continue
		}
		ref.Config = withRuntimeSkillRole(ref.Config, "available")
		availableRefs = append(availableRefs, ref)
		seenAvailableKeys[key] = true
	}
	// Managed general-purpose agents own product-curated catalogs of optional skills.
	// Materialize missing refs at launch so existing workspace rows gain that
	// catalog without a migration. Specialists continue to expose only the skill
	// refs explicitly persisted on their agent rows.
	if presetKey := normalizePresetKey(agent.EffectivePresetKey()); presetKey == model.AgentPresetAskAgent || presetKey == model.AgentPresetCommandAgent {
		for _, key := range preset.AvailableSkills {
			key = agentcontract.CanonicalBuiltInSkillKey(key)
			if key == "" || seenAvailableKeys[key] {
				continue
			}
			if _, ok := agentcontract.GetBuiltInSkill(key); !ok {
				continue
			}
			ref := model.AgentSkillRef{Key: key}
			if !helpinSkillRefSupportsRuntime(ref, agent.RuntimeKind) {
				continue
			}
			availableRefs = append(availableRefs, AgentRuntimeSkillRef{
				Key:    key,
				Config: withRuntimeSkillRole(nil, "available"),
			})
			seenAvailableKeys[key] = true
		}
	}
	return availableRefs
}

func usesVersionOwnedSystemPrompt(agent *model.Agent) bool {
	if agent == nil {
		return false
	}
	_, ok := agentPresetVersionDefinition(agent.EffectivePresetKey(), agent.EffectivePresetVersionKey())
	return ok
}

func withRuntimeSkillRole(config json.RawMessage, role string) json.RawMessage {
	values := map[string]any{}
	if len(config) > 0 && strings.TrimSpace(string(config)) != "null" {
		_ = json.Unmarshal(config, &values)
	}
	values[runtimeSkillRoleConfigKey] = role
	payload, err := json.Marshal(values)
	if err != nil {
		return config
	}
	return payload
}

func runtimeSkillRefsFromHelpin(refs model.AgentSkillRefs, runtimeKind string) []AgentRuntimeSkillRef {
	normalized := refs.Normalize()
	if len(normalized) == 0 {
		return nil
	}
	runtimeKind = strings.TrimSpace(runtimeKind)
	out := make([]AgentRuntimeSkillRef, 0, len(normalized))
	for _, ref := range normalized {
		if !helpinSkillRefSupportsRuntime(ref, runtimeKind) {
			continue
		}
		runtimeRef := AgentRuntimeSkillRef{
			SkillID:    strings.TrimSpace(derefString(ref.SkillID)),
			Key:        strings.TrimSpace(ref.Key),
			VersionKey: strings.TrimSpace(derefString(ref.VersionKey)),
		}
		if len(ref.Config) > 0 && strings.TrimSpace(string(ref.Config)) != "null" {
			runtimeRef.Config = append([]byte(nil), ref.Config...)
		}
		if runtimeRef.SkillID == "" && runtimeRef.Key == "" {
			continue
		}
		out = append(out, runtimeRef)
	}
	return out
}

func helpinSkillRefSupportsRuntime(ref model.AgentSkillRef, runtimeKind string) bool {
	if runtimeKind == "" || ref.SkillID != nil {
		return true
	}
	definition, ok := agentcontract.GetBuiltInSkill(ref.Key)
	if !ok {
		return true
	}
	if len(definition.SupportedRuntimes) == 0 {
		return true
	}
	for _, supported := range definition.SupportedRuntimes {
		if strings.TrimSpace(supported) == runtimeKind {
			return true
		}
	}
	// Keep delegated projection aligned with agentskills.ValidateRuntimeAndTools
	// and Agent Runtime's compatibility rule. Native-authored skill packages are
	// staged for Codex and use the same runtime-backed logical tool contracts.

	return false
}

func runtimeStartRunRequest(
	run *model.AgentRun,
	agent *model.Agent,
	runtimeAgent AgentRuntimeAgent,
) (AgentRuntimeStartRunRequest, error) {
	if run == nil {
		return AgentRuntimeStartRunRequest{}, nil
	}
	if err := rejectUnclaimedCRMPlaybookRun(run.Input); err != nil {
		return AgentRuntimeStartRunRequest{}, err
	}
	return buildRuntimeStartRunRequest(run, agent, runtimeAgent)
}

// buildRuntimeStartRunRequest is shared by ordinary and server-authorized bound launches.
// Callers must establish their own durable admission boundary before using it.
func buildRuntimeStartRunRequest(run *model.AgentRun, agent *model.Agent, runtimeAgent AgentRuntimeAgent) (AgentRuntimeStartRunRequest, error) {
	var input model.AgentRunInputPayload
	if len(run.Input) > 0 {
		_ = json.Unmarshal(run.Input, &input)
	}
	metadata := map[string]interface{}{
		"workspace_id":  strings.TrimSpace(run.WorkspaceID),
		"target_type":   strings.TrimSpace(run.TargetType),
		"target_id":     strings.TrimSpace(run.TargetID),
		"helpin_run_id": strings.TrimSpace(run.ID),
	}
	if agent != nil && strings.TrimSpace(agent.PresetKey) != "" {
		metadata["preset_key"] = strings.TrimSpace(agent.PresetKey)
	}
	if metering, ok := agentRunMeteringContext(run); ok {
		metadata["ai_usage_pricing_version"] = metering.PricingVersion
		metadata["ai_usage_reservation_id"] = metering.ReservationID
		metadata["max_billable_microusd"] = metering.MaxBillableMicrousd
		metadata["ai_usage_enforcement_mode"] = metering.EnforcementMode
		metadata["ai_usage_provider"] = metering.Route.Provider
		metadata["ai_usage_model"] = metering.Route.CanonicalModel
		metadata["ai_usage_route"] = metering.Route.Route
		metadata["ai_usage_service_tier"] = metering.Route.ServiceTier
		metadata["ai_usage_model_size"] = metering.Route.Tier
	}
	if requiredTools := targetCompletionRequiredTools(run.TargetType); len(requiredTools) > 0 {
		metadata["completion_required_tools"] = requiredTools
	}
	if strings.TrimSpace(input.Stage) != "" {
		metadata["planning_stage"] = strings.TrimSpace(input.Stage)
	}
	if run.RepositoryID != nil && strings.TrimSpace(*run.RepositoryID) != "" {
		metadata["repository_id"] = strings.TrimSpace(*run.RepositoryID)
		metadata["workspace_mode"] = "repository"
	}
	if run.RepoFullName != nil && strings.TrimSpace(*run.RepoFullName) != "" {
		metadata["repo_full_name"] = strings.TrimSpace(*run.RepoFullName)
		metadata["workspace_mode"] = "repository"
	}
	if run.BaseBranch != nil && strings.TrimSpace(*run.BaseBranch) != "" {
		metadata["base_branch"] = strings.TrimSpace(*run.BaseBranch)
	}
	if run.WorkingBranch != nil && strings.TrimSpace(*run.WorkingBranch) != "" {
		metadata["work_branch"] = strings.TrimSpace(*run.WorkingBranch)
	}
	if run.DeliveryTargetID != nil && strings.TrimSpace(*run.DeliveryTargetID) != "" {
		metadata["delivery_target_id"] = strings.TrimSpace(*run.DeliveryTargetID)
	}
	if run.ParentRunID != nil && strings.TrimSpace(*run.ParentRunID) != "" {
		metadata["parent_run_id"] = strings.TrimSpace(*run.ParentRunID)
	}
	if run.DockChatID != nil && strings.TrimSpace(*run.DockChatID) != "" {
		metadata["dock_chat_id"] = strings.TrimSpace(*run.DockChatID)
	}
	trigger := mapFromJSON(input.Trigger)
	if input.Event != nil {
		metadata["event"] = mapFromJSON(input.Event)
	}
	if input.Output != nil {
		metadata["output"] = mapFromJSON(input.Output)
	}
	if input.WorkspaceContext != nil {
		metadata["workspace_context"] = mapFromJSON(input.WorkspaceContext)
	}
	if len(input.TrustedUserMessages) > 0 {
		metadata["trusted_user_messages"] = append([]string(nil), input.TrustedUserMessages...)
	}
	mode := strings.TrimSpace(run.InvocationMode)
	if mode == "" && agent != nil {
		mode = strings.TrimSpace(agent.DefaultInvocationMode)
	}
	if mode == "" {
		mode = model.InvocationModeAutonomous
	}
	allowedTools, err := runtimeRunAllowedToolSubset(withRequestedPublishTool(input.AllowedTools), runtimeAgent.AllowedTools)
	if err != nil {
		return AgentRuntimeStartRunRequest{}, err
	}

	if isSupportInvestigationRun(run) {
		ceiling := supportInvestigationTools()
		if len(allowedTools) == 0 {
			return AgentRuntimeStartRunRequest{}, fmt.Errorf("background investigation requires explicit read-only tools")
		}
		for _, name := range allowedTools {
			if !slices.Contains(ceiling, name) {
				return AgentRuntimeStartRunRequest{}, fmt.Errorf("unsafe background investigation tool %s", name)
			}
		}
	}
	instructions := strings.TrimSpace(input.AdditionalContext)
	if agentRunIsPreview(run) {
		metadata["delivery_mode"] = "preview"
		instructions += "\nDelivery mode: preview. Keep requested changes local for review. Do not commit, push branches, or open pull requests. Automatic repository delivery is disabled for this run, including after resume."
		if len(allowedTools) == 0 {
			allowedTools = append([]string(nil), runtimeAgent.AllowedTools...)
		}
		filtered := make([]string, 0, len(allowedTools))
		for _, name := range allowedTools {
			if name != "commit_and_push" && name != "open_pr" {
				filtered = append(filtered, name)
			}
		}
		allowedTools = filtered
	}
	if run.TargetType == supportPreviewTarget {
		if _, err := supportPreviewSnapshot(run); err != nil {
			return AgentRuntimeStartRunRequest{}, err
		}
		for _, name := range allowedTools {
			if !slices.Contains(supportPreviewTools, name) {
				return AgentRuntimeStartRunRequest{}, fmt.Errorf("unsafe support preview tool %s", name)
			}
		}
		for _, name := range []string{"search_knowledge", "send_support_reply", "escalate_to_human"} {
			if !slices.Contains(allowedTools, name) {
				return AgentRuntimeStartRunRequest{}, fmt.Errorf("preview requires executable tool %s", name)
			}
		}
		instructions += "\nThis is an isolated support preview. Use the supplied conversation snapshot as the customer context. Use search_knowledge and finish with send_support_reply, escalate_to_human or skip_support_reply; the host captures the outcome without contacting a customer. Other tools are unavailable in preview. After the outcome, end your turn."
	}

	executionMode := agentRuntimeExecutionModeDurable
	if run.TargetType == model.HelpAssistantTurnTarget {
		if len(allowedTools) == 0 {
			allowedTools = append([]string(nil), runtimeAgent.AllowedTools...)
		}
		for _, name := range allowedTools {
			if !slices.Contains(agentcontract.HelpAssistantTools, name) {
				return AgentRuntimeStartRunRequest{}, fmt.Errorf("unsafe help assistant tool %s", name)
			}
		}
		for _, name := range agentcontract.HelpAssistantFinishTools {
			if !slices.Contains(allowedTools, name) {
				return AgentRuntimeStartRunRequest{}, fmt.Errorf("help assistant requires tool %s", name)
			}
		}
		executionMode = agentRuntimeExecutionModeLightweight
	}

	if err := validateScheduledSupportFollowUpTools(run, allowedTools); err != nil {
		return AgentRuntimeStartRunRequest{}, err
	}
	return AgentRuntimeStartRunRequest{
		HostRunID:       strings.TrimSpace(run.ID),
		AgentID:         firstNonEmptyString(strings.TrimSpace(runtimeAgent.ID), strings.TrimSpace(run.AgentID)),
		Target:          AgentRuntimeTargetRef{Type: strings.TrimSpace(run.TargetType), ID: strings.TrimSpace(run.TargetID), Metadata: metadata},
		Instructions:    instructions,
		AllowedTools:    allowedTools,
		ExternalActorID: strings.TrimSpace(derefString(run.TriggeredByUserID)),
		Mode:            mode,
		ExecutionMode:   executionMode,
		Trigger:         trigger,
		Metadata:        metadata,
		TurnPolicy:      runtimeTurnPolicy(run, agent, mode, 0),
	}, nil
}

// A caller already granted the general publisher can also use its narrower,
// human-request-bound variant, including on an existing saved agent.
func withRequestedPublishTool(names []string) []string {
	if slices.Contains(names, "publish_document") && !slices.Contains(names, requestedPublishTool) {
		return append(slices.Clone(names), requestedPublishTool)
	}
	return names
}

// runtimeRunAllowedToolSubset keeps the run-level narrowing contract within
// the exact agent contract that is upserted immediately before launch. Helpin
// may project an agent more narrowly than its persisted product definition
// (for example, by removing skill tools when no skills are available), while
// the durable run input still contains the broader product tool set.
func runtimeRunAllowedToolSubset(requested, agentAllowed []string) ([]string, error) {
	requested = agentcontract.NormalizeToolNames(requested)
	if len(requested) == 0 {
		return nil, nil
	}
	allowedSet := make(map[string]struct{}, len(agentAllowed))
	for _, toolName := range agentcontract.NormalizeToolNames(agentAllowed) {
		allowedSet[toolName] = struct{}{}
	}
	subset := make([]string, 0, len(requested))
	for _, toolName := range requested {
		if _, ok := allowedSet[toolName]; ok {
			subset = append(subset, toolName)
		}
	}
	if len(subset) == 0 {
		return nil, fmt.Errorf("run allowed_tools do not overlap the projected runtime agent tools")
	}
	return subset, nil
}

// defaultDockChatIdleTimeoutSeconds bounds how long a dock chat run stays
// paused awaiting the next user message before the runtime completes it (72h).
// Continuing an idle-expired chat starts a successor run in DockChatService.
const defaultDockChatIdleTimeoutSeconds = 72 * 60 * 60

// askAgentCompletionCorrections bounds model-level retries when an Ask turn
// ends without explicitly declaring that the requested work is complete.
const askAgentCompletionCorrections = 2

// defaultSupportChatIdleTimeoutSeconds bounds support conversation chat runs
// (24h): visitors rarely return later, and an idle-expired conversation gets
// a successor run with carry-forward in SupportChatService.
const defaultSupportChatIdleTimeoutSeconds = 24 * 60 * 60

// supportChatTriggerType marks runs created by the support chat lifecycle
// (visitor-message driven), as opposed to manual/auto draft runs.
const supportChatTriggerType = "support_chat"

// runInputTriggerType reads the trigger type stamped into a run's input.
// runInputPullRequestNumber returns the GitHub pull request number of the
// event that started a run, or 0 when the run was not started by one.
func runInputPullRequestNumber(raw []byte) int {
	var input model.AgentRunInputPayload
	if err := json.Unmarshal(raw, &input); err != nil || input.Event == nil || input.Event.GitHub == nil || input.Event.GitHub.PullRequest == nil {
		return 0
	}
	return input.Event.GitHub.PullRequest.Number
}

func runInputTriggerType(run *model.AgentRun) string {
	if run == nil || len(run.Input) == 0 {
		return ""
	}
	var input model.AgentRunInputPayload
	if err := json.Unmarshal(run.Input, &input); err != nil || input.Trigger == nil {
		return ""
	}
	return strings.TrimSpace(input.Trigger.TriggerType)
}

// runtimeTurnPolicy decides whether a run uses the runtime's chat loop.
// Agent Runtime's pause_after_assistant mode intentionally pauses after each
// assistant turn and waits for another user message. Most Helpin
// "interactive" runs still have a finite product outcome, so chat-loop
// behavior stays scoped to conversational surfaces: support conversations and
// dock chats (the ask_agent preset). A non-positive dockChatIdleSeconds falls
// back to the default.
func runtimeTurnPolicy(run *model.AgentRun, agent *model.Agent, mode string, dockChatIdleSeconds int) AgentRuntimeTurnPolicy {
	completeOnFinish := AgentRuntimeTurnPolicy{Mode: agentRuntimeTurnCompleteOnFinish}
	if run == nil {
		return completeOnFinish
	}
	if agent != nil && normalizePresetKey(agent.PresetKey) == model.AgentPresetAskAgent {
		if dockChatIdleSeconds <= 0 {
			dockChatIdleSeconds = defaultDockChatIdleTimeoutSeconds
		}
		return AgentRuntimeTurnPolicy{
			Mode:                     agentRuntimeTurnPauseAfterAssist,
			IdleTimeoutSeconds:       dockChatIdleSeconds,
			CompletionMode:           agentRuntimeTurnCompletionExplicit,
			MaxCompletionCorrections: askAgentCompletionCorrections,
		}
	}
	if strings.TrimSpace(run.TargetType) == "support_conversation" && runInputTriggerType(run) == supportChatTriggerType {
		// Visitor-message-driven support chats use the chat loop with a
		// bounded idle window; manual/auto draft runs keep complete_on_finish.
		return AgentRuntimeTurnPolicy{
			Mode:               agentRuntimeTurnPauseAfterAssist,
			IdleTimeoutSeconds: defaultSupportChatIdleTimeoutSeconds,
		}
	}
	if strings.TrimSpace(mode) != model.InvocationModeInteractive {
		return completeOnFinish
	}
	if strings.TrimSpace(run.TargetType) == "support_conversation" {
		return AgentRuntimeTurnPolicy{Mode: agentRuntimeTurnPauseAfterAssist}
	}
	return completeOnFinish
}

// runtimeResumeTurnPolicy upgrades existing Ask/dock runs when they next
// resume. Other chat consumers omit the additive policy and retain the
// runtime's legacy implicit end-of-turn behavior.
func runtimeResumeTurnPolicy(run *model.AgentRun) *AgentRuntimeTurnPolicy {
	if run == nil || run.DockChatID == nil || strings.TrimSpace(*run.DockChatID) == "" {
		return nil
	}
	policy := AgentRuntimeTurnPolicy{
		Mode:                     agentRuntimeTurnPauseAfterAssist,
		IdleTimeoutSeconds:       defaultDockChatIdleTimeoutSeconds,
		CompletionMode:           agentRuntimeTurnCompletionExplicit,
		MaxCompletionCorrections: askAgentCompletionCorrections,
	}
	return &policy
}

func mapFromJSON(value interface{}) map[string]interface{} {
	if value == nil {
		return nil
	}
	payload, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	var out map[string]interface{}
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func validateRunAllowedTools(requested []string, agent *model.Agent) error {
	if len(requested) == 0 {
		return nil
	}
	// Output-bound review tools are safe to grant per run. They validate the
	// run output context before doing anything, so older document agents can use
	// new review-candidate flows without requiring an agent row migration first.
	allowed := append(parseJSONStringSlice(agent.AllowedTools), "publish_document_change_proposal", "publish_ai_section_candidate")
	return validateAgentToolSubset(requested, allowed, agent.Name)
}

func validateAgentToolSubset(requested, allowed []string, agentName string) error {
	allowedSet := make(map[string]bool, len(allowed))
	for _, tool := range allowed {
		allowedSet[tool] = true
	}
	for _, tool := range normalizeStringSlice(requested) {
		if !allowedSet[tool] {
			return fmt.Errorf("tool %q is not allowed for agent %s", tool, strings.TrimSpace(agentName))
		}
	}
	return nil
}

func buildContinuationAdditionalContext(run *model.AgentRun, content string) string {
	content = strings.TrimSpace(content)
	if run == nil {
		return content
	}

	sections := []string{
		fmt.Sprintf("Continue from the previous run on the same %s. Reuse prior progress, artifacts, and transcript context instead of restarting from scratch unless necessary.", strings.TrimSpace(run.TargetType)),
	}
	if parentID := strings.TrimSpace(run.ID); parentID != "" {
		sections = append(sections, fmt.Sprintf("Previous run ID: %s", parentID))
	}
	if reason := strings.TrimSpace(derefString(run.ErrorMessage)); reason != "" {
		sections = append(sections, "Previous run failure reason:\n"+reason)
	}
	if content != "" {
		sections = append(sections, "Human follow-up:\n"+content)
	} else {
		sections = append(sections, "Human follow-up:\nRetry the work and continue from the previous progress.")
	}
	return strings.TrimSpace(strings.Join(sections, "\n\n"))
}

// AgentService contains agent business logic.
type AgentService struct {
	productAnalyticsEmitter
	agentRepo                  *repository.AgentRepository
	agentTemplateRepo          *repository.AgentTemplateRepository
	workspaceRepo              *repository.WorkspaceRepository
	workspacePresetVersionRepo *repository.WorkspaceAgentPresetVersionRepository
	runRepo                    *repository.AgentRunRepository
	commandBarPlanRepo         *repository.CommandBarPlanRepository
	// commandBarRunGroupRepo and commandBarRunGroupsEnabled put new pipeline
	// and DAG plans on Agent Runtime run groups (command_bar_run_groups.go).
	commandBarRunGroupRepo     *repository.CommandBarPlanRunGroupRepository
	commandBarRunGroupsEnabled bool
	triggerExecutionRepo       *repository.AgentTriggerExecutionRepository
	runMessageRepo             *repository.AgentRunMessageRepository
	artifactRepo               *repository.AgentRunArtifactRepository
	interactionRepo            *repository.AgentRunInteractionRepository
	sessionSnapshotRepo        *repository.CodingSessionStateSnapshotRepository
	taskRepo                   *repository.PMTaskRepository
	taskLinkRepo               *repository.PMTaskLinkRepository
	epicRepo                   *repository.PMEpicRepository
	conversationRepo           *repository.SupportConversationRepository
	messageRepo                *repository.SupportMessageRepository
	supportCoverageSvc         *SupportCoverageService
	handoffRepo                *repository.AgentHandoffRepository
	automationRuleRepo         *repository.AutomationRuleRepository
	installationRepo           *repository.SupportInboxInstallationRepository
	settingsRepo               *repository.SettingsRepository
	docsSpaceRepo              *repository.DocsSpaceRepository
	docsDocumentRepo           *repository.DocsDocumentRepository
	docsContentRepo            *repository.DocsContentRepository
	docsVersionRepo            *repository.DocsVersionRepository
	docsLinkRepo               *repository.DocsLinkRepository
	crmContactRepo             *repository.CRMContactRepository
	crmCompanyRepo             *repository.CRMCompanyRepository
	crmDealRepo                *repository.CRMDealRepository
	userRepo                   *repository.UserRepository
	workspaceSkillRepo         *repository.WorkspaceSkillRepository
	gitService                 *GitService
	taskService                *PMTaskService
	sprintService              *PMSprintService
	objectiveService           *PMObjectiveService
	workflowService            *PMWorkflowService
	activitySvc                *PMActivityService
	notificationService        *NotificationService
	wsPublisher                *websocket.Publisher
	ruleEngine                 *AutomationRuleEngine
	anthropicAPIKey            string
	openAIAPIKey               string
	openRouterAPIKey           string
	skillPackageStore          skillPackageStore
	agentDraftLLM              agentDraftLLM
	modelTierResolver          *AgentModelTierResolver
	entitlementSvc             EntitlementPolicy
	aiUsageMeter               *AIUsageMeter
	agentRuntimeClient         agentRuntimeSignalClient
	agentRuntimeProjection     agentRuntimeEventProjector
	agentRuntimeLaunchEnabled  bool
	externalA2ANames           externalA2ANameSyncer
	externalA2AConnections     externalA2AConnectionReader
	mcpRepo                    *repository.MCPRepository
	externalMCPService         *ExternalMCPService
	aiConnections              *AIConnectionService
	aiProfiles                 *AIProfileService
}

func (s *AgentService) SetModelTierResolver(resolver *AgentModelTierResolver) *AgentService {
	if s != nil {
		s.modelTierResolver = resolver
	}
	return s
}

func (s *AgentService) agentTierResolver() *AgentModelTierResolver {
	if s != nil && s.modelTierResolver != nil {
		return s.modelTierResolver
	}
	return loadDefaultAgentModelTierResolver()
}

type agentRuntimeSignalClient interface {
	ResumeRunWithProvenance(context.Context, string, AgentRuntimeResumeRunRequest, string) (*AgentRuntimeRun, error)
	GetRun(ctx context.Context, runtimeRunID string) (*AgentRuntimeRun, error)
	ListMessages(ctx context.Context, runtimeRunID string) ([]AgentRuntimeMessage, error)
	ListArtifacts(ctx context.Context, runtimeRunID string) ([]AgentRuntimeArtifact, error)
	ListInteractions(ctx context.Context, runtimeRunID string) ([]AgentRuntimeInteraction, error)
	ResumeRun(ctx context.Context, runtimeRunID string, req AgentRuntimeResumeRunRequest) (*AgentRuntimeRun, error)
	CancelRun(ctx context.Context, runtimeRunID string) (*AgentRuntimeRun, error)
	PauseRun(ctx context.Context, runtimeRunID string) (*AgentRuntimeRun, error)
}

type agentRuntimeEventProjector interface {
	ApplyEvent(context.Context, AgentRuntimeEventEnvelope) error
}

type agentRuntimeLaunchClient interface {
	AppID() string
	UpsertAgent(ctx context.Context, agent AgentRuntimeAgent) (*AgentRuntimeAgent, error)
	StartRun(ctx context.Context, req AgentRuntimeStartRunRequest) (*AgentRuntimeRun, error)
}

type agentRuntimeMCPCredentialClient interface {
	UpdateRunMCPCredential(ctx context.Context, runtimeRunID, serverID string, credential ExternalMCPRunCredential) error
}

// NewAgentService creates a new AgentService.
func NewAgentService(
	agentRepo *repository.AgentRepository,
	workspacePresetVersionRepo *repository.WorkspaceAgentPresetVersionRepository,
	runRepo *repository.AgentRunRepository,
	runMessageRepo *repository.AgentRunMessageRepository,
	artifactRepo *repository.AgentRunArtifactRepository,
	interactionRepo *repository.AgentRunInteractionRepository,
	sessionSnapshotRepo *repository.CodingSessionStateSnapshotRepository,
	taskRepo *repository.PMTaskRepository,
	taskLinkRepo *repository.PMTaskLinkRepository,
	epicRepo *repository.PMEpicRepository,
	conversationRepo *repository.SupportConversationRepository,
	messageRepo *repository.SupportMessageRepository,
	handoffRepo *repository.AgentHandoffRepository,
	automationRuleRepo *repository.AutomationRuleRepository,
	installationRepo *repository.SupportInboxInstallationRepository,
	settingsRepo *repository.SettingsRepository,
	docsSpaceRepo *repository.DocsSpaceRepository,
	docsDocumentRepo *repository.DocsDocumentRepository,
	docsContentRepo *repository.DocsContentRepository,
	docsVersionRepo *repository.DocsVersionRepository,
	docsLinkRepo *repository.DocsLinkRepository,
	gitService *GitService,
	taskService *PMTaskService,
	activitySvc *PMActivityService,
	wsPublisher *websocket.Publisher,
) *AgentService {
	return &AgentService{
		agentRepo:                  agentRepo,
		workspacePresetVersionRepo: workspacePresetVersionRepo,
		runRepo:                    runRepo,
		runMessageRepo:             runMessageRepo,
		artifactRepo:               artifactRepo,
		interactionRepo:            interactionRepo,
		sessionSnapshotRepo:        sessionSnapshotRepo,
		taskRepo:                   taskRepo,
		taskLinkRepo:               taskLinkRepo,
		epicRepo:                   epicRepo,
		conversationRepo:           conversationRepo,
		messageRepo:                messageRepo,
		handoffRepo:                handoffRepo,
		automationRuleRepo:         automationRuleRepo,
		installationRepo:           installationRepo,
		settingsRepo:               settingsRepo,
		docsSpaceRepo:              docsSpaceRepo,
		docsDocumentRepo:           docsDocumentRepo,
		docsContentRepo:            docsContentRepo,
		docsVersionRepo:            docsVersionRepo,
		docsLinkRepo:               docsLinkRepo,
		gitService:                 gitService,
		taskService:                taskService,
		activitySvc:                activitySvc,
		wsPublisher:                wsPublisher,
	}
}

func (s *AgentService) SetModelProviderConfig(
	anthropicAPIKey, openAIAPIKey, openRouterAPIKey string,
) *AgentService {
	s.anthropicAPIKey = strings.TrimSpace(anthropicAPIKey)
	s.openAIAPIKey = strings.TrimSpace(openAIAPIKey)
	s.openRouterAPIKey = strings.TrimSpace(openRouterAPIKey)
	return s
}

func (s *AgentService) SetTriggerExecutionRepository(repo *repository.AgentTriggerExecutionRepository) *AgentService {
	s.triggerExecutionRepo = repo
	return s
}

func (s *AgentService) SetCommandBarPlanRepository(repo *repository.CommandBarPlanRepository) *AgentService {
	s.commandBarPlanRepo = repo
	return s
}

func (s *AgentService) SetAgentTemplateRepository(repo *repository.AgentTemplateRepository) *AgentService {
	s.agentTemplateRepo = repo
	return s
}

func (s *AgentService) SetWorkspaceRepository(repo *repository.WorkspaceRepository) *AgentService {
	s.workspaceRepo = repo
	return s
}

// SetUserRepository injects the user repository so coding sessions can hydrate the triggering actor.
func (s *AgentService) SetUserRepository(repo *repository.UserRepository) *AgentService {
	s.userRepo = repo
	return s
}

// SetMCPRepository enables MCP-origin attribution on normal agent-run read models.
func (s *AgentService) SetMCPRepository(repo *repository.MCPRepository) *AgentService {
	s.mcpRepo = repo
	return s
}

// SetRuleEngine sets the automation rule engine (breaks circular dependency).
func (s *AgentService) SetRuleEngine(engine *AutomationRuleEngine) *AgentService {
	s.ruleEngine = engine
	return s
}

func (s *AgentService) SetWorkflowService(workflowService *PMWorkflowService) *AgentService {
	s.workflowService = workflowService
	return s
}

// SetPMSprintService enables direct sprint-targeted agent runs without
// expanding the positional AgentService constructor.
func (s *AgentService) SetPMSprintService(sprintService *PMSprintService) *AgentService {
	if s == nil {
		return s
	}
	s.sprintService = sprintService
	return s
}

// SetPMObjectiveService enables direct objective-targeted runs and target
// title enrichment without expanding the positional constructor.
func (s *AgentService) SetPMObjectiveService(objectiveService *PMObjectiveService) *AgentService {
	if s == nil {
		return s
	}
	s.objectiveService = objectiveService
	return s
}

func (s *AgentService) SetNotificationService(notificationService *NotificationService) *AgentService {
	s.notificationService = notificationService
	return s
}

func (s *AgentService) SetCRMRepositories(contactRepo *repository.CRMContactRepository, companyRepo *repository.CRMCompanyRepository, dealRepo *repository.CRMDealRepository) *AgentService {
	s.crmContactRepo = contactRepo
	s.crmCompanyRepo = companyRepo
	s.crmDealRepo = dealRepo
	return s
}

func (s *AgentService) SetSupportCoverageService(supportCoverageService *SupportCoverageService) *AgentService {
	s.supportCoverageSvc = supportCoverageService
	return s
}

func (s *AgentService) SetEntitlementService(entitlementSvc EntitlementPolicy) *AgentService {
	s.entitlementSvc = entitlementSvc
	return s
}

func (s *AgentService) SetAIUsageMeter(meter *AIUsageMeter) *AgentService {
	s.aiUsageMeter = meter
	return s
}

func (s *AgentService) SetAgentRuntimeClient(client agentRuntimeSignalClient) *AgentService {
	s.agentRuntimeClient = client
	return s
}

// SetAgentRuntimeProjectionService lets synchronous runtime commands project
// authoritative lifecycle responses immediately instead of depending solely
// on the asynchronous runtime event delivery path.
func (s *AgentService) SetAgentRuntimeProjectionService(projection *AgentRuntimeProjectionService) *AgentService {
	s.agentRuntimeProjection = projection
	return s
}

func (s *AgentService) SetAgentRuntimeLaunchEnabled(enabled bool) *AgentService {
	s.agentRuntimeLaunchEnabled = enabled
	return s
}

func (s *AgentService) SetExternalMCPService(externalMCPService *ExternalMCPService) *AgentService {
	s.externalMCPService = externalMCPService
	return s
}

// ResumeRunsAfterExternalMCPAuth rotates the run-scoped credential and resumes
// only runs paused by agent-runtime for authentication on this installation.
func (s *AgentService) ResumeRunsAfterExternalMCPAuth(ctx context.Context, workspaceID, serverID, actorID string) error {
	if s.externalMCPService == nil || s.agentRuntimeClient == nil {
		return nil
	}
	runtimeClient, ok := s.agentRuntimeClient.(agentRuntimeMCPCredentialClient)
	if !ok {
		return fmt.Errorf("agent runtime client does not support MCP credential rotation")
	}
	updates, err := s.externalMCPService.CredentialUpdatesForServer(ctx, workspaceID, serverID)
	if err != nil {
		return err
	}
	for _, update := range updates {
		if update.Credential == nil {
			continue
		}
		run, err := s.GetAgentRun(ctx, workspaceID, update.AgentRunID)
		if err != nil || run == nil || run.Status != model.AgentRunStatusPaused || run.PauseReason != model.AgentRunPauseReasonAuthentication {
			continue
		}
		if err := rejectUnclaimedCRMPlaybookRun(run.Input); err != nil {
			return err
		}
		if err := runtimeClient.UpdateRunMCPCredential(ctx, update.RuntimeRunID, update.ServerID, *update.Credential); err != nil {
			return fmt.Errorf("rotate external MCP run credential: %w", err)
		}
		if _, err := s.agentRuntimeClient.ResumeRun(ctx, update.RuntimeRunID, AgentRuntimeResumeRunRequest{
			Intent: model.AgentRunResumeIntentAuthCompleted, ExternalActorID: actorID,
			TurnPolicy: runtimeResumeTurnPolicy(run),
		}); err != nil {
			return fmt.Errorf("resume external MCP-authenticated run: %w", err)
		}
	}
	return nil
}

// SeedWorkspaceDefaults creates workspace-scoped built-in agents.
func (s *AgentService) SeedWorkspaceDefaults(ctx context.Context, workspaceID, actorID string) error {
	return s.ensureWorkspaceBuiltInAgents(ctx, workspaceID, actorID)
}

func (s *AgentService) ensureSystemProductPlannerAgent(ctx context.Context, workspaceID, actorID string) (*model.Agent, error) {
	return s.ensureBuiltInAgent(ctx, workspaceID, actorID, model.AgentPresetEpicPlanner)
}

func (s *AgentService) ensureWorkspaceBuiltInAgents(ctx context.Context, workspaceID, actorID string) error {
	if workspaceID == "" {
		return fmt.Errorf("workspace_id is required")
	}
	for _, presetKey := range builtInPresetKeys() {
		if err := s.reconcileBuiltInPresetAgent(ctx, workspaceID, actorID, presetKey); err != nil {
			return err
		}
	}
	return nil
}

func (s *AgentService) ensureBuiltInAgent(ctx context.Context, workspaceID, actorID, presetKey string) (*model.Agent, error) {
	if workspaceID == "" {
		return nil, fmt.Errorf("workspace_id is required")
	}

	presetKey = normalizePresetKey(presetKey)
	productDefaultVersionKey := defaultPresetVersionKeyForPresetKey(presetKey)

	existing, err := s.agentRepo.GetSystemByPreset(ctx, workspaceID, presetKey)
	if err != nil {
		return nil, err
	}
	presetVersionKey := productDefaultVersionKey
	if existing != nil {
		currentVersionKey := normalizePresetVersionKey(existing.PresetVersionKey)
		if currentVersionKey != "" && currentVersionKey != productDefaultVersionKey {
			workspaceVersionResolved := false
			if s.workspacePresetVersionRepo != nil && strings.TrimSpace(workspaceID) != "" {
				version, lookupErr := s.workspacePresetVersionRepo.GetByVersionKey(ctx, workspaceID, presetKey, currentVersionKey)
				if lookupErr != nil {
					slog.ErrorContext(ctx, "failed to resolve workspace preset version during reconcile",
						"workspace_id", workspaceID,
						"preset_key", presetKey,
						"version_key", currentVersionKey,
						"error", lookupErr,
					)
				} else if version != nil {
					workspaceVersionResolved = true
				}
			}
			if workspaceVersionResolved {
				presetVersionKey = currentVersionKey
			} else if _, resolved := agentPresetVersionDefinition(presetKey, currentVersionKey); !resolved {
				slog.WarnContext(ctx, "falling back to product default preset version during reconcile",
					"workspace_id", workspaceID,
					"preset_key", presetKey,
					"missing_version_key", currentVersionKey,
					"fallback_version_key", productDefaultVersionKey,
				)
			}
		}
	}
	preset, ok := s.resolvePresetDefinition(ctx, workspaceID, presetKey, presetVersionKey)
	if !ok {
		return nil, fmt.Errorf("unsupported built-in preset %q", presetKey)
	}
	preset = enforceManagedAskAgentCapabilities(preset)
	preset = enforceManagedDocumentationAgentCapabilities(preset)
	preset = enforceManagedCommandAgentCapabilities(preset)
	if existing != nil {
		changed := false
		beforePresetKey := existing.PresetKey
		beforeRole := existing.Role
		beforeRuntimeKind := existing.RuntimeKind
		beforeTriggerMode := existing.TriggerMode
		beforeApprovalMode := existing.ApprovalMode
		beforeDefaultInvocationMode := existing.DefaultInvocationMode
		beforeAllowedTools := string(existing.AllowedTools)
		beforeAllowedCommands := string(existing.AllowedCommands)
		beforeAllowedTargets := string(existing.AllowedTargets)
		beforeExecutionConfig := string(normalizeExecutionConfigJSON(existing.ExecutionConfig))
		beforeSystemPrompt := trimPtr(existing.SystemPrompt)
		beforeInstructionTemplateVersion := strings.TrimSpace(existing.InstructionTemplateVersion)
		hadPlanningNotes := existing.PlanningNotes != nil
		syncedSystemPrompt, syncedInstructionTemplateVersion := syncManagedSystemPromptForPreset(presetKey, existing.SystemPrompt, existing.PlanningNotes, existing.InstructionTemplateVersion)
		if !((beforeSystemPrompt == nil && trimPtr(syncedSystemPrompt) == nil) || (beforeSystemPrompt != nil && trimPtr(syncedSystemPrompt) != nil && *beforeSystemPrompt == *trimPtr(syncedSystemPrompt))) {
			existing.SystemPrompt = syncedSystemPrompt
			changed = true
		}
		if beforeInstructionTemplateVersion != syncedInstructionTemplateVersion {
			existing.InstructionTemplateVersion = syncedInstructionTemplateVersion
			changed = true
		}
		if existing.PlanningNotes != nil {
			existing.PlanningNotes = nil
			changed = true
		}
		if existing.PresetKey != presetKey {
			existing.PresetKey = presetKey
			changed = true
		}
		expectedName := defaultSystemAgentNameForPresetKey(presetKey)
		if strings.TrimSpace(existing.Name) != expectedName {
			existing.Name = expectedName
			changed = true
		}
		if existing.PresetVersionKey != presetVersionKey {
			existing.PresetVersionKey = presetVersionKey
			changed = true
		}
		expectedAllowedTools := normalizeAllowedToolsJSON(mustJSONStringSlice(preset.AllowedTools))
		expectedAllowedCommands := mustJSONStringSlice(preset.AllowedCommands)
		expectedAllowedTargets := mustJSONStringSlice(preset.AllowedTargetTypes)
		if string(existing.AllowedTools) != string(expectedAllowedTools) {
			existing.AllowedTools = expectedAllowedTools
			changed = true
		}
		if string(existing.AllowedCommands) != string(expectedAllowedCommands) {
			existing.AllowedCommands = expectedAllowedCommands
			changed = true
		}
		if string(existing.AllowedTargets) != string(expectedAllowedTargets) {
			existing.AllowedTargets = expectedAllowedTargets
			changed = true
		}
		if trimPtr(existing.Provider) == nil && trimPtr(preset.Provider) != nil {
			existing.Provider = trimPtr(preset.Provider)
			changed = true
		}
		if trimPtr(existing.Model) == nil && trimPtr(preset.Model) != nil {
			existing.Model = trimPtr(preset.Model)
			changed = true
		}
		if presetVersionKey == productDefaultVersionKey &&
			strings.TrimSpace(derefString(existing.Provider)) == model.AgentModelProviderOpenAI &&
			(strings.TrimSpace(derefString(existing.Model)) == "gpt-5.5" ||
				strings.TrimSpace(derefString(existing.Model)) == legacyOpenAIAgentModel) &&
			strings.TrimSpace(derefString(preset.Provider)) == model.AgentModelProviderOpenAI &&
			strings.TrimSpace(derefString(preset.Model)) == defaultOpenAIAgentModel {
			existing.Model = trimPtr(preset.Model)
			changed = true
		}
		// Ask Agent and Support Agent defaults moved from OpenAI to OpenRouter
		// (flash-tier model); upgrade rows still on the untouched old default.
		if (presetKey == model.AgentPresetAskAgent || presetKey == model.AgentPresetSupportAgent) &&
			strings.TrimSpace(derefString(existing.Provider)) == model.AgentModelProviderOpenAI &&
			strings.TrimSpace(derefString(existing.Model)) == legacyOpenAIAgentModel {
			existing.Provider = trimPtr(preset.Provider)
			existing.Model = trimPtr(preset.Model)
			changed = true
		}
		// The product-managed Sub-agent default moved from GPT-5.6 Terra to the
		// DeepSeek Flash route. Preserve explicit routing on workspace preset versions
		// and migrate only the untouched product default.
		if presetKey == model.AgentPresetCommandAgent &&
			presetVersionKey == productDefaultVersionKey &&
			strings.TrimSpace(derefString(existing.Provider)) == model.AgentModelProviderOpenAI &&
			strings.TrimSpace(derefString(existing.Model)) == legacyOpenAIAgentModel {
			existing.Provider = trimPtr(preset.Provider)
			existing.Model = trimPtr(preset.Model)
			changed = true
		}
		// Product-managed flash defaults moved to the Nitro DeepSeek route.
		// Migrate only the product default version and preserve workspace preset
		// versions and other explicit routing choices.
		if (presetKey == model.AgentPresetEpicPlanner ||
			presetKey == model.AgentPresetDocumentationAgent ||
			presetKey == model.AgentPresetAskAgent ||
			presetKey == model.AgentPresetSupportAgent ||
			presetKey == model.AgentPresetHelpAssistant ||
			presetKey == model.AgentPresetCommandAgent) &&
			presetVersionKey == productDefaultVersionKey &&
			trimPtr(existing.AIProfileID) == nil &&
			strings.TrimSpace(derefString(existing.Provider)) == model.AgentModelProviderOpenRouter &&
			(isLegacyDeepSeekFlashModel(derefString(existing.Model)) ||
				strings.TrimSpace(derefString(existing.Model)) == "z-ai/glm-5.3-flash:exacto") {
			existing.Provider = trimPtr(preset.Provider)
			existing.Model = trimPtr(preset.Model)
			changed = true
		}
		// Ask Agent and Sub-agent use DeepSeek V4.1 Flash Nitro. Upgrade the previous
		// managed Nitro defaults while preserving explicit workspace routing.
		if (presetKey == model.AgentPresetAskAgent || presetKey == model.AgentPresetCommandAgent) &&
			presetVersionKey == productDefaultVersionKey &&
			strings.TrimSpace(derefString(existing.Provider)) == model.AgentModelProviderOpenRouter &&
			(strings.TrimSpace(derefString(existing.Model)) == defaultFastOpenRouterAgentModel ||
				strings.TrimSpace(derefString(existing.Model)) == "z-ai/glm-5.3-flash:nitro") {
			existing.Provider = trimPtr(preset.Provider)
			existing.Model = trimPtr(preset.Model)
			changed = true
		}
		// Scribe's product default moved from DeepSeek on OpenRouter to Codex on
		// OpenAI. Only migrate the default preset when it still uses the previous
		// product default, preserving custom routing choices.
		if presetKey == model.AgentPresetTaskPlanner &&
			presetVersionKey == productDefaultVersionKey &&
			strings.TrimSpace(derefString(existing.Provider)) == model.AgentModelProviderOpenRouter &&
			strings.TrimSpace(derefString(existing.Model)) == "deepseek/deepseek-v4-flash" {
			existing.Provider = trimPtr(preset.Provider)
			existing.Model = trimPtr(preset.Model)
			changed = true
		}
		// Atlas and Quill product defaults moved from OpenAI to DeepSeek on
		// OpenRouter. Only migrate the default preset when it still uses a known
		// legacy product default, preserving custom routing choices.
		if (presetKey == model.AgentPresetEpicPlanner || presetKey == model.AgentPresetDocumentationAgent) &&
			presetVersionKey == productDefaultVersionKey &&
			strings.TrimSpace(derefString(existing.Provider)) == model.AgentModelProviderOpenAI &&
			(strings.TrimSpace(derefString(existing.Model)) == legacyOpenAIAgentModel ||
				strings.TrimSpace(derefString(existing.Model)) == "gpt-5.5") {
			existing.Provider = trimPtr(preset.Provider)
			existing.Model = trimPtr(preset.Model)
			changed = true
		}
		expectedExecutionConfig := normalizeExecutionConfigJSON(preset.ExecutionConfig)
		currentExecutionConfig := normalizeExecutionConfigJSON(existing.ExecutionConfig)
		if (presetKey == model.AgentPresetAskAgent || presetKey == model.AgentPresetCommandAgent) &&
			string(currentExecutionConfig) != string(expectedExecutionConfig) {
			// Ask Agent and Sub-agent execution settings are managed because stale workspace
			// versions may carry workspace.mode=repository. That mode makes the
			// runtime resolve the product workspace target as a repository and
			// prevents mixed repository-read/product-write Dock workflows. Keeping
			// these configs managed also enforces their product-owned tool-step cap.
			existing.ExecutionConfig = expectedExecutionConfig
			changed = true
		} else if string(currentExecutionConfig) == "{}" && string(expectedExecutionConfig) != "{}" {
			existing.ExecutionConfig = expectedExecutionConfig
			changed = true
		}
		if ok && strings.TrimSpace(preset.RuntimeKind) != "" && strings.TrimSpace(existing.RuntimeKind) != strings.TrimSpace(preset.RuntimeKind) {
			existing.RuntimeKind = preset.RuntimeKind
			changed = true
		} else if strings.TrimSpace(existing.RuntimeKind) == "" {
			existing.RuntimeKind = preset.RuntimeKind
			changed = true
		}
		if strings.TrimSpace(existing.ModelTier) != strings.TrimSpace(preset.ModelTier) {
			existing.ModelTier = strings.TrimSpace(preset.ModelTier)
			changed = true
		}
		if strings.TrimSpace(existing.DefaultInvocationMode) != strings.TrimSpace(preset.DefaultInvocationMode) {
			existing.DefaultInvocationMode = preset.DefaultInvocationMode
			changed = true
		}
		normalizeAgentRecord(existing)
		if existing.PresetKey != beforePresetKey ||
			strings.TrimSpace(existing.InstructionTemplateVersion) != beforeInstructionTemplateVersion ||
			existing.Role != beforeRole ||
			existing.RuntimeKind != beforeRuntimeKind ||
			existing.TriggerMode != beforeTriggerMode ||
			existing.ApprovalMode != beforeApprovalMode ||
			existing.DefaultInvocationMode != beforeDefaultInvocationMode ||
			string(existing.AllowedTools) != beforeAllowedTools ||
			string(existing.AllowedCommands) != beforeAllowedCommands ||
			string(existing.AllowedTargets) != beforeAllowedTargets ||
			string(normalizeExecutionConfigJSON(existing.ExecutionConfig)) != beforeExecutionConfig ||
			((beforeSystemPrompt == nil) != (trimPtr(existing.SystemPrompt) == nil)) ||
			(beforeSystemPrompt != nil && trimPtr(existing.SystemPrompt) != nil && *beforeSystemPrompt != *trimPtr(existing.SystemPrompt)) ||
			(hadPlanningNotes && existing.PlanningNotes == nil) {
			changed = true
		}
		if changed {
			if err := s.agentRepo.Update(ctx, existing); err != nil {
				return nil, err
			}
		}
		materializeAgentSystemPrompt(existing)
		return existing, nil
	}

	agent := newBuiltInAgentRecord(workspaceID, presetKey, presetVersionKey, preset)
	if err := s.assignInitialStandardProfile(ctx, agent, presetDefaultAITier(presetKey)); err != nil {
		return nil, err
	}
	if err := s.validateSharedAIProfile(ctx, agent.WorkspaceID, agent.AIProfileID); err != nil {
		return nil, err
	}
	if err := s.validateModelRouting(agent); err != nil {
		return nil, err
	}
	if err := s.agentRepo.Create(ctx, agent); err != nil {
		return nil, err
	}
	if s.activitySvc != nil && strings.TrimSpace(actorID) != "" {
		newValue := agent.Name
		_ = s.activitySvc.Log(ctx, agent.WorkspaceID, "agent", agent.ID, &actorID, "created", nil, nil, &newValue, nil)
	}
	if strings.TrimSpace(actorID) != "" {
		s.publishSimpleEvent("created", "agent", agent.ID, agent.WorkspaceID, actorID)
	}
	materializeAgentSystemPrompt(agent)
	return agent, nil
}

// newBuiltInAgentRecord is the common pure default constructor. It never reconciles saved settings.
func newBuiltInAgentRecord(workspaceID, presetKey, presetVersionKey string, preset model.AgentPresetDefinition) *model.Agent {
	agent := &model.Agent{
		WorkspaceID:                workspaceID,
		IsSystem:                   true,
		Name:                       defaultSystemAgentNameForPresetKey(presetKey),
		PresetKey:                  presetKey,
		PresetVersionKey:           presetVersionKey,
		Role:                       preset.DefaultRole,
		Status:                     "idle",
		RuntimeKind:                preset.RuntimeKind,
		ModelTier:                  preset.ModelTier,
		Skills:                     model.AgentSkillRefs{},
		TriggerMode:                preset.DefaultTriggerMode,
		Provider:                   trimPtr(preset.Provider),
		Model:                      trimPtr(preset.Model),
		ExecutionConfig:            normalizeExecutionConfigJSON(preset.ExecutionConfig),
		SystemPrompt:               nil,
		InstructionTemplateVersion: strings.TrimSpace(preset.InstructionTemplateVersion),
		PlanningNotes:              nil,
		AllowedTools:               normalizeAllowedToolsJSON(mustJSONStringSlice(preset.AllowedTools)),
		AllowedCommands:            mustJSONStringSlice(preset.AllowedCommands),
		AllowedTargets:             mustJSONStringSlice(preset.AllowedTargetTypes),
		ApprovalMode:               preset.ApprovalMode,
		MaxConcurrentRuns:          1,
		DefaultInvocationMode:      preset.DefaultInvocationMode,
	}
	normalizeAgentRecord(agent)
	return agent
}

func (s *AgentService) reconcileBuiltInPresetAgent(ctx context.Context, workspaceID, actorID, presetKey string) error {
	presetKey = normalizePresetKey(presetKey)
	if presetKey == "" {
		return nil
	}
	if _, ok := agentPresetDefinition(presetKey); !ok {
		return fmt.Errorf("unsupported built-in preset %q", presetKey)
	}

	agents, err := s.agentRepo.List(ctx, workspaceID)
	if err != nil {
		return err
	}

	systemCandidates := make([]model.Agent, 0)
	for _, agent := range agents {
		if normalizePresetKey(agent.PresetKey) != presetKey {
			continue
		}
		if agent.IsSystem {
			systemCandidates = append(systemCandidates, agent)
		}
	}

	systemAgent, err := s.ensureBuiltInAgent(ctx, workspaceID, actorID, presetKey)
	if err != nil {
		return err
	}

	for _, candidate := range systemCandidates {
		if systemAgent != nil && candidate.ID == systemAgent.ID {
			continue
		}
		if err := s.agentRepo.Delete(ctx, workspaceID, candidate.ID); err != nil {
			return err
		}
		if s.activitySvc != nil && strings.TrimSpace(actorID) != "" {
			_ = s.activitySvc.Log(ctx, workspaceID, "agent", candidate.ID, &actorID, "deleted", nil, nil, nil, nil)
		}
	}

	return nil
}

func materializeAgentSystemPrompt(agent *model.Agent) {
	if agent == nil {
		return
	}
	agent.SystemPrompt = resolveEffectiveSystemPromptForPreset(agent.EffectivePresetKey(), agent.SystemPrompt)
}

func agentVersionRepoFromAgentRepo(repo *repository.AgentRepository) *repository.AgentVersionRepository {
	if repo == nil {
		return nil
	}
	return repository.NewAgentVersionRepository(repo.DB())
}

func applyAgentVersionToAgent(agent *model.Agent, version *model.AgentVersion) {
	if agent == nil || version == nil || agent.IsSystem {
		return
	}
	agent.ActiveVersionID = &version.ID
	agent.RuntimeKind = version.RuntimeKind
	agent.AIProfileID = version.AIProfileID
	agent.ModelTier = version.ModelTier
	agent.Provider = version.Provider
	agent.Model = version.Model
	agent.ExecutionConfig = version.ExecutionConfig
	agent.SystemPrompt = version.SystemPrompt
	agent.Skills = version.Skills.Normalize()
	agent.AllowedTools = normalizeAllowedToolsJSON(version.AllowedTools)
	agent.AllowedTargets = normalizeJSONSlice(version.AllowedTargets)
	agent.DefaultInvocationMode = strings.TrimSpace(version.DefaultInvocationMode)
	if agent.DefaultInvocationMode == "" {
		agent.DefaultInvocationMode = model.InvocationModeAutonomous
	}
}

func modelTierExecutionConfig(snapshot AgentModelTierSnapshot, existing model.JSONBlob) model.JSONBlob {
	config, err := model.ParseAgentExecutionConfig(existing)
	if err != nil {
		// Validation reports malformed configuration; applying a tier must not erase it.
		return existing
	}
	config.ServiceTier = nil
	config.OpenRouter = nil
	serviceTier := strings.TrimSpace(snapshot.ServiceTier)
	if serviceTier != "" && serviceTier != defaultAICompletionServiceTier {
		config.ServiceTier = &serviceTier
	}
	if len(snapshot.ProviderQuantizations) > 0 {
		config.OpenRouter = &model.AgentOpenRouterExecutionConfig{
			Provider: &model.AgentOpenRouterProviderPreferences{
				Quantizations: append([]string(nil), snapshot.ProviderQuantizations...),
			},
		}
	}
	return model.MarshalAgentExecutionConfig(config)
}

func applyModelTierSnapshotToAgent(agent *model.Agent, snapshot AgentModelTierSnapshot) {
	if agent == nil {
		return
	}
	agent.ModelTier = snapshot.ModelTier
	agent.RuntimeKind = snapshot.RuntimeKind
	agent.Provider = trimPtr(&snapshot.Provider)
	agent.Model = trimPtr(&snapshot.Model)
	agent.ExecutionConfig = modelTierExecutionConfig(snapshot, agent.ExecutionConfig)
}

func applyModelTierSnapshotToVersion(version *model.AgentVersion, snapshot AgentModelTierSnapshot) {
	if version == nil {
		return
	}
	version.ModelTier = snapshot.ModelTier
	version.RuntimeKind = snapshot.RuntimeKind
	version.Provider = trimPtr(&snapshot.Provider)
	version.Model = trimPtr(&snapshot.Model)
	version.ExecutionConfig = modelTierExecutionConfig(snapshot, version.ExecutionConfig)
}

func agentVersionFromAgent(agent *model.Agent, actorID string) *model.AgentVersion {
	if agent == nil {
		return nil
	}
	version := &model.AgentVersion{
		WorkspaceID:           agent.WorkspaceID,
		AgentID:               agent.ID,
		VersionKey:            "default",
		Label:                 "Default",
		RuntimeKind:           strings.TrimSpace(agent.RuntimeKind),
		ModelTier:             strings.TrimSpace(agent.ModelTier),
		AIProfileID:           agent.AIProfileID,
		Provider:              agent.Provider,
		Model:                 agent.Model,
		ExecutionConfig:       normalizeExecutionConfigJSON(agent.ExecutionConfig),
		SystemPrompt:          agent.SystemPrompt,
		Skills:                agent.Skills.Normalize(),
		AllowedTools:          normalizeAllowedToolsJSON(agent.AllowedTools),
		AllowedTargets:        normalizeJSONSlice(agent.AllowedTargets),
		SupportedModes:        mustJSONStringSlice(supportedModesForRuntime(agent.RuntimeKind)),
		DefaultInvocationMode: strings.TrimSpace(agent.DefaultInvocationMode),
	}
	if version.RuntimeKind == "" {
		version.RuntimeKind = "native_sdk"
	}
	if version.DefaultInvocationMode == "" {
		version.DefaultInvocationMode = model.InvocationModeAutonomous
	}
	if actorID != "" {
		version.CreatedBy = &actorID
		version.UpdatedBy = &actorID
	}
	return version
}

func (s *AgentService) ensureCustomAgentDefaultVersion(ctx context.Context, agent *model.Agent, actorID string) error {
	if agent == nil || agent.IsSystem {
		return nil
	}
	versionRepo := agentVersionRepoFromAgentRepo(s.agentRepo)
	if versionRepo == nil {
		return nil
	}
	if agent.ActiveVersionID != nil && strings.TrimSpace(*agent.ActiveVersionID) != "" {
		if version, err := versionRepo.GetActive(ctx, agent); err == nil && version != nil {
			applyAgentVersionToAgent(agent, version)
			return nil
		} else if err != nil {
			if isMissingAgentVersionsStore(err) {
				return nil
			}
			return err
		}
	}
	version, err := versionRepo.GetByVersionKey(ctx, agent.WorkspaceID, agent.ID, "default")
	if err != nil {
		if isMissingAgentVersionsStore(err) {
			return nil
		}
		return err
	}
	if version == nil {
		version = agentVersionFromAgent(agent, actorID)
		if err := versionRepo.Create(ctx, version); err != nil {
			if isMissingAgentVersionsStore(err) {
				return nil
			}
			return err
		}
	}
	agent.ActiveVersionID = &version.ID
	applyAgentVersionToAgent(agent, version)
	return s.agentRepo.Update(ctx, agent)
}

func (s *AgentService) syncActiveCustomAgentVersionFromAgent(ctx context.Context, agent *model.Agent, actorID string) error {
	if agent == nil || agent.IsSystem {
		return nil
	}
	versionRepo := agentVersionRepoFromAgentRepo(s.agentRepo)
	if versionRepo == nil {
		return nil
	}
	var version *model.AgentVersion
	var err error
	if agent.ActiveVersionID != nil && strings.TrimSpace(*agent.ActiveVersionID) != "" {
		version, err = versionRepo.GetActive(ctx, agent)
		if err != nil {
			if isMissingAgentVersionsStore(err) {
				return nil
			}
			return err
		}
	}
	if version == nil {
		version, err = versionRepo.GetByVersionKey(ctx, agent.WorkspaceID, agent.ID, "default")
		if err != nil {
			if isMissingAgentVersionsStore(err) {
				return nil
			}
			return err
		}
	}
	next := agentVersionFromAgent(agent, actorID)
	if version == nil {
		if err := versionRepo.Create(ctx, next); err != nil {
			if isMissingAgentVersionsStore(err) {
				return nil
			}
			return err
		}
		agent.ActiveVersionID = &next.ID
		return nil
	}
	version.RuntimeKind = next.RuntimeKind
	version.Provider = next.Provider
	version.Model = next.Model
	version.ExecutionConfig = next.ExecutionConfig
	version.SystemPrompt = next.SystemPrompt
	version.Skills = next.Skills
	version.AllowedTools = next.AllowedTools
	version.AllowedTargets = next.AllowedTargets
	version.SupportedModes = next.SupportedModes
	version.DefaultInvocationMode = next.DefaultInvocationMode
	version.UpdatedBy = next.UpdatedBy
	if err := versionRepo.Update(ctx, version); err != nil {
		if isMissingAgentVersionsStore(err) {
			return nil
		}
		return err
	}
	agent.ActiveVersionID = &version.ID
	return nil
}

// ListAgents returns all agents in a workspace.
func (s *AgentService) ListAgents(ctx context.Context, workspaceID string) ([]model.Agent, error) {
	if workspaceID == "" {
		return nil, fmt.Errorf("workspace_id is required")
	}
	agents, err := s.agentRepo.List(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	for idx := range agents {
		if err := s.ensureCustomAgentDefaultVersion(ctx, &agents[idx], ""); err != nil {
			slog.WarnContext(ctx, "failed to resolve custom agent version for list", "agent_id", agents[idx].ID, "workspace_id", workspaceID, "error", err)
		}
		normalizeAgentRecord(&agents[idx])
		if err := s.validateAndMaterializeAgentSkills(ctx, &agents[idx]); err != nil {
			slog.WarnContext(ctx, "failed to resolve agent skills for list", "agent_id", agents[idx].ID, "workspace_id", workspaceID, "error", err)
			agents[idx].ResolvedSkillInstructions = ""
		}
		materializeAgentSystemPrompt(&agents[idx])
	}
	return agents, nil
}

func (s *AgentService) ListAgentsForActor(ctx context.Context, workspaceID string, actor *authorization.Actor) ([]model.Agent, error) {
	agents, err := s.ListAgents(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	if actor != nil && (actor.Role == "admin" || actor.Role == "owner") {
		return agents, nil
	}
	actorTeamIDs := map[string]struct{}{}
	if actor != nil {
		actorTeamIDs = make(map[string]struct{}, len(actor.TeamMemberships))
		for _, tm := range actor.TeamMemberships {
			teamID := strings.TrimSpace(tm.TeamID)
			if teamID != "" {
				actorTeamIDs[teamID] = struct{}{}
			}
		}
	}
	filtered := make([]model.Agent, 0, len(agents))
	for _, agent := range agents {
		if agentVisibleToActorTeams(agent, actorTeamIDs) {
			filtered = append(filtered, agent)
		}
	}
	return filtered, nil
}

// RequireActorCanUseAgent enforces the actor boundary for team-scoped agents.
// Agent team access controls who can see and manually start an agent; tools and target RBAC
// control what the agent can access after it starts.
func (s *AgentService) RequireActorCanUseAgent(ctx context.Context, workspaceID, agentID string, actor *authorization.Actor) error {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return fmt.Errorf("agent_id is required")
	}
	agent, err := s.agentRepo.GetByID(ctx, workspaceID, agentID)
	if err != nil {
		return err
	}
	if agent == nil {
		return fmt.Errorf("agent not found")
	}
	// Access checks must allow repairing an invalid execution configuration.
	// Launch and update paths validate skills after applying the requested configuration.
	if actor != nil && (actor.Role == "admin" || actor.Role == "owner") {
		return nil
	}
	actorTeamIDs := map[string]struct{}{}
	if actor != nil {
		actorTeamIDs = make(map[string]struct{}, len(actor.TeamMemberships))
		for _, tm := range actor.TeamMemberships {
			teamID := strings.TrimSpace(tm.TeamID)
			if teamID != "" {
				actorTeamIDs[teamID] = struct{}{}
			}
		}
	}
	if !agentVisibleToActorTeams(*agent, actorTeamIDs) {
		return fmt.Errorf("agent is not available to this actor")
	}
	return nil
}

// GetAgent returns a single agent.
func (s *AgentService) GetAgent(ctx context.Context, workspaceID, id string) (*model.Agent, error) {
	agent, err := s.agentRepo.GetByID(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	if agent == nil {
		return nil, fmt.Errorf("agent not found")
	}
	if err := s.ensureCustomAgentDefaultVersion(ctx, agent, ""); err != nil {
		return nil, err
	}
	normalizeAgentRecord(agent)
	if err := s.validateAndMaterializeAgentSkills(ctx, agent); err != nil {
		return nil, err
	}
	materializeAgentSystemPrompt(agent)
	return agent, nil
}

// GetAgentUsageSummary returns the inbound trigger bindings for an agent.
func (s *AgentService) GetAgentUsageSummary(ctx context.Context, workspaceID, id string) (*model.AgentTriggerUsageSummary, error) {
	agent, err := s.GetAgent(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}

	items := make([]model.AgentTriggerUsage, 0, 8)

	if s.automationRuleRepo != nil {
		rules, err := s.automationRuleRepo.ListByWorkspace(ctx, workspaceID)
		if err != nil {
			return nil, fmt.Errorf("list automation rules for agent usage: %w", err)
		}
		managePath := "/w/$slug/settings/workflows"
		for _, rule := range rules {
			if rule.ActionType != model.ActionStartAgentRun {
				continue
			}
			var cfg model.ActionConfigRunAgent
			if err := json.Unmarshal(rule.ActionConfig, &cfg); err != nil {
				continue
			}
			if strings.TrimSpace(cfg.AgentID) != agent.ID {
				continue
			}
			ruleID := rule.ID
			triggerType := rule.TriggerType
			path := managePath
			executionSearch := automationcatalog.ExecutionSearchPresetForTrigger(
				model.AgentRunTriggerSourceAutomationRule,
				rule.TriggerType,
				"",
				&ruleID,
			)
			items = append(items, model.AgentTriggerUsage{
				ID:              "automation_rule:" + rule.ID,
				Kind:            "automation_rule",
				Title:           rule.Name,
				Description:     describeAutomationRuleBinding(rule),
				TriggerType:     &triggerType,
				Enabled:         rule.Enabled,
				ReferenceID:     &ruleID,
				ReferenceType:   strPtr("automation_rule"),
				ManagePath:      &path,
				ExecutionSearch: executionSearch,
			})
		}
	}

	if s.installationRepo != nil {
		inst, err := s.installationRepo.GetByWorkspace(ctx, workspaceID)
		if err != nil {
			return nil, fmt.Errorf("get support installation for agent usage: %w", err)
		}
		if inst != nil {
			settings := parseSettings(inst.Settings)
			if settings.AIEnabled && strings.TrimSpace(derefString(settings.AIAgentID)) == agent.ID {
				triggerType := supportAutoTriggerType
				managePath := "/w/$slug/settings/chat-general"
				items = append(items, model.AgentTriggerUsage{
					ID:              "support.widget_message",
					Kind:            "support_widget",
					Title:           "Support widget AI auto-replies",
					Description:     "Runs this agent automatically on new visitor messages in the chat widget.",
					TriggerType:     &triggerType,
					Enabled:         true,
					ManagePath:      &managePath,
					ExecutionSearch: automationcatalog.ExecutionSearchPresetForDefinitionID("support.widget_message", nil),
				})
			}
		}
	}

	usageByID := make(map[string]*model.AgentTriggerUsage, len(items))
	usageByReference := make(map[string]*model.AgentTriggerUsage)
	for idx := range items {
		usageByID[items[idx].ID] = &items[idx]
		if items[idx].ReferenceType != nil && *items[idx].ReferenceType == "automation_rule" && items[idx].ReferenceID != nil {
			usageByReference[*items[idx].ReferenceID] = &items[idx]
		}
	}
	if s.triggerExecutionRepo != nil {
		executions, err := s.triggerExecutionRepo.ListByAgent(ctx, workspaceID, agent.ID, 200)
		if err != nil {
			return nil, fmt.Errorf("list trigger executions for agent usage: %w", err)
		}
		for _, execution := range executions {
			var item *model.AgentTriggerUsage
			if derefString(execution.ReferenceType) == "automation_rule" && execution.ReferenceID != nil {
				item = usageByReference[derefString(execution.ReferenceID)]
			}
			if item == nil {
				item = usageByID[execution.BindingID]
			}
			if item == nil {
				if def, ok := automationcatalog.ResolveDefinitionForExecution(execution.BindingID, execution.BindingKind, derefString(execution.TriggerType)); ok {
					item = usageByID[def.ID]
				}
			}
			if item == nil {
				continue
			}
			if item.LastTriggeredAt == nil || execution.FiredAt.After(*item.LastTriggeredAt) {
				ts := execution.FiredAt
				item.LastTriggeredAt = &ts
			}
			switch strings.TrimSpace(execution.Status) {
			case model.AgentTriggerExecutionStatusCompleted:
				if item.LastSuccessAt == nil {
					successAt := execution.FiredAt
					if execution.CompletedAt != nil {
						successAt = *execution.CompletedAt
					}
					ts := successAt
					item.LastSuccessAt = &ts
				}
			case model.AgentTriggerExecutionStatusFailed:
				if item.LastErrorAt == nil {
					errorAt := execution.FiredAt
					if execution.CompletedAt != nil {
						errorAt = *execution.CompletedAt
					}
					ts := errorAt
					item.LastErrorAt = &ts
					item.LastError = execution.ErrorMessage
				}
			}
			if len(item.RecentExecutions) < 5 {
				item.RecentExecutions = append(item.RecentExecutions, model.AgentTriggerExecutionSummary{
					ExecutionID:   execution.ID,
					RunID:         execution.RunID,
					Status:        execution.Status,
					TargetType:    derefString(execution.TargetType),
					TargetID:      derefString(execution.TargetID),
					FiredAt:       execution.FiredAt,
					StartedAt:     execution.StartedAt,
					CompletedAt:   execution.CompletedAt,
					ErrorMessage:  execution.ErrorMessage,
					TriggerType:   execution.TriggerType,
					ReferenceID:   execution.ReferenceID,
					ReferenceType: execution.ReferenceType,
				})
			}
		}
	} else if s.runRepo != nil {
		runs, _, err := s.runRepo.ListByAgent(ctx, workspaceID, agent.ID, model.PMPagination{Page: 1, PerPage: 100})
		if err != nil {
			return nil, fmt.Errorf("list agent runs for trigger usage: %w", err)
		}
		for _, run := range runs {
			usageID, triggeredAt := usageBindingIDForRun(run)
			if usageID == "" {
				continue
			}
			item := usageByID[usageID]
			if item == nil {
				if def, ok := automationcatalog.ResolveDefinitionForExecution(usageID, "", ""); ok {
					item = usageByID[def.ID]
				}
			}
			if item == nil {
				continue
			}
			if item.LastTriggeredAt == nil || triggeredAt.After(*item.LastTriggeredAt) {
				ts := triggeredAt
				item.LastTriggeredAt = &ts
			}
			if run.Status == model.AgentRunStatusCompleted && item.LastSuccessAt == nil {
				completedAt := run.CreatedAt
				if run.CompletedAt != nil {
					completedAt = *run.CompletedAt
				}
				ts := completedAt
				item.LastSuccessAt = &ts
			}
			if run.Status == model.AgentRunStatusFailed && item.LastErrorAt == nil {
				errorAt := run.CreatedAt
				if run.CompletedAt != nil {
					errorAt = *run.CompletedAt
				}
				ts := errorAt
				item.LastErrorAt = &ts
				item.LastError = run.ErrorMessage
			}
			if len(item.RecentExecutions) < 5 {
				item.RecentExecutions = append(item.RecentExecutions, model.AgentTriggerExecutionSummary{
					ExecutionID:  run.ID,
					RunID:        &run.ID,
					Status:       run.Status,
					TargetType:   run.TargetType,
					TargetID:     run.TargetID,
					FiredAt:      triggeredAt,
					StartedAt:    run.StartedAt,
					CompletedAt:  run.CompletedAt,
					ErrorMessage: run.ErrorMessage,
				})
			}
		}
	}

	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Kind != items[j].Kind {
			return items[i].Kind < items[j].Kind
		}
		return items[i].Title < items[j].Title
	})

	return &model.AgentTriggerUsageSummary{
		AgentID:   agent.ID,
		AgentName: agent.Name,
		Items:     items,
	}, nil
}

func describeAutomationRuleBinding(rule model.AutomationRule) string {
	description := describeAutomationRuleTrigger(rule)
	var actionCfg model.ActionConfigRunAgent
	if err := json.Unmarshal(rule.ActionConfig, &actionCfg); err == nil {
		targetType := strings.TrimSpace(actionCfg.TargetType)
		targetID := strings.TrimSpace(actionCfg.TargetID)
		if targetType != "" && targetID != "" {
			description += fmt.Sprintf(" Uses fixed %s target `%s`.", targetType, targetID)
		}
	}
	return description
}

func describeAutomationRuleTrigger(rule model.AutomationRule) string {
	switch rule.TriggerType {
	case model.TriggerTaskStateEntered:
		var cfg model.TriggerConfigStateEntered
		if err := json.Unmarshal(rule.TriggerConfig, &cfg); err == nil {
			if strings.TrimSpace(cfg.StateID) != "" {
				return "Runs when a task enters the configured workflow state."
			}
			if strings.TrimSpace(cfg.StateType) != "" {
				return fmt.Sprintf("Runs when a task enters any `%s` workflow state.", strings.TrimSpace(cfg.StateType))
			}
		}
		return "Runs when a task enters a matching workflow state."
	case model.TriggerAgentRunApproved:
		return "Runs after an interactive task run is explicitly approved."
	case model.TriggerAgentRunCompleted:
		return "Runs after a task agent run completes successfully."
	case model.TriggerGitHubPush:
		var cfg model.TriggerConfigGitHubPush
		if err := json.Unmarshal(rule.TriggerConfig, &cfg); err == nil {
			parts := make([]string, 0, 2)
			if strings.TrimSpace(cfg.Branch) != "" {
				parts = append(parts, fmt.Sprintf("branch `%s`", strings.TrimSpace(cfg.Branch)))
			}
			if strings.TrimSpace(cfg.RepoFullName) != "" {
				parts = append(parts, fmt.Sprintf("repo `%s`", strings.TrimSpace(cfg.RepoFullName)))
			}
			if len(parts) > 0 {
				return "Runs when GitHub receives a push for " + strings.Join(parts, " in ") + "."
			}
		}
		return "Runs when GitHub receives a push webhook."
	case model.TriggerGitHubPROpened:
		return describeGitHubPullRequestTrigger(rule, "opened")
	case model.TriggerGitHubPRMerged:
		return describeGitHubPullRequestTrigger(rule, "merged")
	case model.TriggerGitHubPRClosed:
		return describeGitHubPullRequestTrigger(rule, "closed")
	case model.TriggerGitHubPRReviewReq:
		return describeGitHubPullRequestTrigger(rule, "review requested")
	case model.TriggerGitHubReleasePub:
		var cfg model.TriggerConfigGitHubReleasePublished
		if err := json.Unmarshal(rule.TriggerConfig, &cfg); err == nil {
			parts := make([]string, 0, 2)
			if strings.TrimSpace(cfg.TagName) != "" {
				parts = append(parts, fmt.Sprintf("tag `%s`", strings.TrimSpace(cfg.TagName)))
			}
			if strings.TrimSpace(cfg.RepoFullName) != "" {
				parts = append(parts, fmt.Sprintf("repo `%s`", strings.TrimSpace(cfg.RepoFullName)))
			}
			if len(parts) > 0 {
				return "Runs when a GitHub release is published for " + strings.Join(parts, " in ") + "."
			}
		}
		return "Runs when a GitHub release is published."
	case model.TriggerGitHubCheckSuite:
		var cfg model.TriggerConfigGitHubCheckSuiteCompleted
		if err := json.Unmarshal(rule.TriggerConfig, &cfg); err == nil {
			parts := make([]string, 0, 3)
			if strings.TrimSpace(cfg.Conclusion) != "" {
				parts = append(parts, fmt.Sprintf("conclusion `%s`", strings.TrimSpace(cfg.Conclusion)))
			}
			if strings.TrimSpace(cfg.Branch) != "" {
				parts = append(parts, fmt.Sprintf("branch `%s`", strings.TrimSpace(cfg.Branch)))
			}
			if strings.TrimSpace(cfg.RepoFullName) != "" {
				parts = append(parts, fmt.Sprintf("repo `%s`", strings.TrimSpace(cfg.RepoFullName)))
			}
			if len(parts) > 0 {
				return "Runs when a GitHub check suite completes for " + strings.Join(parts, " in ") + "."
			}
		}
		return "Runs when a GitHub check suite completes."
	case model.TriggerCron:
		var cfg model.TriggerConfigCron
		if err := json.Unmarshal(rule.TriggerConfig, &cfg); err == nil && strings.TrimSpace(cfg.Category) != "" {
			return fmt.Sprintf("Runs on automation-rule cron category `%s`.", strings.TrimSpace(cfg.Category))
		}
		return "Runs on the automation-rule cron schedule."
	default:
		return "Runs from a flow."
	}
}

func describeGitHubPullRequestTrigger(rule model.AutomationRule, action string) string {
	var cfg model.TriggerConfigGitHubPullRequest
	if err := json.Unmarshal(rule.TriggerConfig, &cfg); err == nil {
		parts := make([]string, 0, 2)
		if strings.TrimSpace(cfg.BaseBranch) != "" {
			parts = append(parts, fmt.Sprintf("PR base branch `%s`", strings.TrimSpace(cfg.BaseBranch)))
		}
		if strings.TrimSpace(cfg.RepoFullName) != "" {
			parts = append(parts, fmt.Sprintf("repo `%s`", strings.TrimSpace(cfg.RepoFullName)))
		}
		if len(parts) > 0 {
			return "Runs when a GitHub pull request is " + action + " for " + strings.Join(parts, " in ") + "."
		}
	}
	return "Runs when a GitHub pull request is " + action + "."
}

func usageBindingIDForRun(run model.AgentRun) (string, time.Time) {
	triggeredAt := run.CreatedAt
	if len(run.Input) == 0 {
		return "", triggeredAt
	}

	var input model.AgentRunInputPayload
	if err := json.Unmarshal(run.Input, &input); err != nil || input.Trigger == nil {
		return "", triggeredAt
	}
	if input.Trigger.FiredAt != nil {
		triggeredAt = *input.Trigger.FiredAt
	}

	switch strings.TrimSpace(input.Trigger.Source) {
	case model.AgentRunTriggerSourceAutomationRule:
		if bindingID, _, ok := automationcatalog.ResolveBindingForTrigger(input.Trigger.Source, input.Trigger.TriggerType, targetTypeFromRun(run)); ok {
			return bindingID, triggeredAt
		}
	case model.AgentRunTriggerSourceSystem:
		switch strings.TrimSpace(input.Trigger.TriggerType) {
		case supportAutoTriggerType:
			return "support.widget_message", triggeredAt
		case "task.assigned_agent_state_change":
			return "task.assigned_agent_state_change", triggeredAt
		}
	}

	return "", triggeredAt
}

func targetTypeFromRun(run model.AgentRun) string {
	return strings.TrimSpace(run.TargetType)
}

func triggerExecutionBinding(trigger *model.AgentRunTriggerContext, targetType string) (bindingID, bindingKind string, referenceID, referenceType *string, ok bool) {
	if trigger == nil {
		return "", "", nil, nil, false
	}

	bindingID, bindingKind, ok = automationcatalog.ResolveBindingForTrigger(
		strings.TrimSpace(trigger.Source),
		strings.TrimSpace(trigger.TriggerType),
		strings.TrimSpace(targetType),
	)
	if !ok {
		return "", "", nil, nil, false
	}
	if strings.TrimSpace(trigger.Source) == model.AgentRunTriggerSourceAutomationRule && trigger.RuleID != nil && strings.TrimSpace(*trigger.RuleID) != "" {
		ruleID := strings.TrimSpace(*trigger.RuleID)
		refType := "automation_rule"
		return bindingID, bindingKind, &ruleID, &refType, true
	}
	return bindingID, bindingKind, nil, nil, true
}

func triggerExecutionStatus(run *model.AgentRun, err error) string {
	if run != nil && strings.TrimSpace(run.Status) != "" {
		return strings.TrimSpace(run.Status)
	}
	if err == nil {
		return model.AgentTriggerExecutionStatusQueued
	}
	if isSkippedTriggerExecutionError(err) {
		return model.AgentTriggerExecutionStatusSkipped
	}
	return model.AgentTriggerExecutionStatusFailed
}

func isSkippedTriggerExecutionError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrTaskDeliveryTargetRequired) {
		return true
	}
	msg := strings.ToLower(strings.TrimSpace(err.Error()))
	return strings.Contains(msg, "already active") || strings.Contains(msg, "skipping")
}

func (s *AgentService) recordTriggerExecution(
	ctx context.Context,
	workspaceID, agentID string,
	trigger *model.AgentRunTriggerContext,
	targetType, targetID string,
	run *model.AgentRun,
	err error,
) {
	if s == nil || s.triggerExecutionRepo == nil || strings.TrimSpace(workspaceID) == "" || strings.TrimSpace(agentID) == "" {
		return
	}

	bindingID, bindingKind, referenceID, referenceType, ok := triggerExecutionBinding(trigger, targetType)
	if !ok {
		return
	}

	firedAt := time.Now().UTC()
	triggerType := (*string)(nil)
	if trigger != nil {
		if trigger.FiredAt != nil {
			firedAt = *trigger.FiredAt
		}
		if strings.TrimSpace(trigger.TriggerType) != "" {
			triggerValue := strings.TrimSpace(trigger.TriggerType)
			triggerType = &triggerValue
		}
	}

	targetType = strings.TrimSpace(targetType)
	targetID = strings.TrimSpace(targetID)
	status := triggerExecutionStatus(run, err)
	var (
		runID        *string
		startedAt    *time.Time
		completedAt  *time.Time
		errorMessage *string
	)
	if run != nil {
		runID = &run.ID
		startedAt = run.StartedAt
		completedAt = run.CompletedAt
		if run.ErrorMessage != nil && strings.TrimSpace(*run.ErrorMessage) != "" {
			errorMessage = run.ErrorMessage
		}
		if targetType == "" {
			targetType = strings.TrimSpace(run.TargetType)
		}
		if targetID == "" {
			targetID = strings.TrimSpace(run.TargetID)
		}
	}
	if err != nil && (errorMessage == nil || strings.TrimSpace(*errorMessage) == "") {
		msg := strings.TrimSpace(err.Error())
		if msg != "" {
			errorMessage = &msg
		}
	}
	if completedAt == nil && (status == model.AgentTriggerExecutionStatusFailed || status == model.AgentTriggerExecutionStatusSkipped) {
		completedAt = &firedAt
	}

	execution := &model.AgentTriggerExecution{
		WorkspaceID:   workspaceID,
		AgentID:       agentID,
		ActorID:       trigger.ActorID,
		BindingID:     bindingID,
		BindingKind:   bindingKind,
		TriggerType:   triggerType,
		ReferenceID:   referenceID,
		ReferenceType: referenceType,
		TargetType:    nilIfEmpty(targetType),
		TargetID:      nilIfEmpty(targetID),
		RunID:         runID,
		Status:        status,
		ErrorMessage:  errorMessage,
		FiredAt:       firedAt,
		StartedAt:     startedAt,
		CompletedAt:   completedAt,
	}
	if createErr := s.triggerExecutionRepo.Create(ctx, execution); createErr != nil {
		slog.WarnContext(ctx, "failed to record trigger execution",
			"workspace_id", workspaceID,
			"agent_id", agentID,
			"binding_id", bindingID,
			"error", createErr,
		)
	}
}

func (s *AgentService) ListAgentPresets(ctx context.Context, workspaceID string) []model.AgentPresetDefinition {
	productPresets := ListAgentPresets()
	if strings.TrimSpace(workspaceID) == "" || s.workspacePresetVersionRepo == nil {
		return productPresets
	}
	workspaceVersions, err := s.workspacePresetVersionRepo.ListByWorkspace(ctx, workspaceID)
	if err != nil {
		slog.ErrorContext(ctx, "failed to list workspace preset versions", "workspace_id", workspaceID, "error", err)
		return productPresets
	}
	if len(workspaceVersions) == 0 {
		return productPresets
	}
	byFamily := make(map[string]model.AgentPresetDefinition, len(productPresets))
	for _, preset := range productPresets {
		if preset.IsDefaultVersion {
			byFamily[preset.FamilyKey] = preset
		}
	}
	out := make([]model.AgentPresetDefinition, 0, len(productPresets)+len(workspaceVersions))
	out = append(out, productPresets...)
	for _, version := range workspaceVersions {
		base, ok := byFamily[normalizePresetKey(version.FamilyKey)]
		if !ok {
			continue
		}
		out = append(out, workspacePresetDefinition(base, version))
	}
	return out
}

func (s *AgentService) resolvePresetDefinition(ctx context.Context, workspaceID, presetKey, presetVersionKey string) (model.AgentPresetDefinition, bool) {
	familyKey := normalizePresetKey(presetKey)
	if familyKey == "" {
		return model.AgentPresetDefinition{}, false
	}
	if s.workspacePresetVersionRepo != nil && strings.TrimSpace(workspaceID) != "" && strings.TrimSpace(presetVersionKey) != "" {
		version, err := s.workspacePresetVersionRepo.GetByVersionKey(ctx, workspaceID, familyKey, presetVersionKey)
		if err != nil {
			slog.ErrorContext(ctx, "failed to resolve workspace preset version", "workspace_id", workspaceID, "family_key", familyKey, "version_key", presetVersionKey, "error", err)
		} else if version != nil {
			base, ok := agentPresetVersionDefinition(familyKey, defaultPresetVersionKeyForPresetKey(familyKey))
			if !ok {
				return model.AgentPresetDefinition{}, false
			}
			return workspacePresetDefinition(base, *version), true
		}
	}
	return agentPresetVersionDefinition(familyKey, presetVersionKey)
}

func (s *AgentService) CreateWorkspacePresetVersion(ctx context.Context, req model.CreateWorkspaceAgentPresetVersionRequest, actorID string) (*model.AgentPresetDefinition, error) {
	if s.workspacePresetVersionRepo == nil {
		return nil, fmt.Errorf("workspace preset version repository is not configured")
	}
	workspaceID := strings.TrimSpace(req.WorkspaceID)
	familyKey := normalizePresetKey(req.FamilyKey)
	if workspaceID == "" || familyKey == "" {
		return nil, fmt.Errorf("workspace_id and family_key are required")
	}
	baseVersionKey := strings.TrimSpace(stringOrDefault(req.SourceVersionKey, ""))
	basePreset, ok := s.resolvePresetDefinition(ctx, workspaceID, familyKey, baseVersionKey)
	if !ok {
		return nil, fmt.Errorf("source preset version %q is not supported for family %q", baseVersionKey, familyKey)
	}
	label := strings.TrimSpace(req.Label)
	if label == "" {
		return nil, fmt.Errorf("label is required")
	}
	runtimeKind := strings.TrimSpace(stringOrDefault(req.RuntimeKind, basePreset.RuntimeKind))
	if runtimeKind == "" {
		runtimeKind = basePreset.RuntimeKind
	}
	if err := validateRuntimeKind(runtimeKind); err != nil {
		return nil, err
	}
	if !runtimeAllowedForPreset(familyKey, runtimeKind) {
		return nil, fmt.Errorf("runtime_kind %q is not supported for family %q", runtimeKind, familyKey)
	}
	supportedModes := supportedModesForRuntime(runtimeKind)
	if len(req.SupportedModes) > 0 {
		supportedModes = parseJSONStringSlice(req.SupportedModes)
	}
	normalizedSupportedModes, err := validateSupportedModes(runtimeKind, supportedModes)
	if err != nil {
		return nil, err
	}
	defaultInvocationMode := strings.TrimSpace(stringOrDefault(req.DefaultInvocationMode, basePreset.DefaultInvocationMode))
	if defaultInvocationMode == "" {
		defaultInvocationMode = basePreset.DefaultInvocationMode
	}
	if !slices.Contains(normalizedSupportedModes, defaultInvocationMode) {
		return nil, fmt.Errorf("default_invocation_mode %q must be included in supported_modes", defaultInvocationMode)
	}
	versionKey := fmt.Sprintf("%s_workspace_%d", familyKey, time.Now().UTC().UnixNano())
	version := &model.WorkspaceAgentPresetVersion{
		WorkspaceID:                workspaceID,
		FamilyKey:                  familyKey,
		VersionKey:                 versionKey,
		Label:                      label,
		Description:                trimPtr(req.Description),
		SourceVersionKey:           trimPtr(req.SourceVersionKey),
		RuntimeKind:                runtimeKind,
		ModelTier:                  strings.TrimSpace(basePreset.ModelTier),
		Provider:                   trimPtr(req.Provider),
		Model:                      nil,
		ExecutionConfig:            normalizeExecutionConfigJSON(req.ExecutionConfig),
		SystemPrompt:               trimPtr(req.SystemPrompt),
		InstructionSkills:          mustJSONStringSlice(nil),
		AvailableSkills:            model.JSONBlob(mustJSONStringSlice(basePreset.AvailableSkills)),
		InstructionTemplateVersion: strings.TrimSpace(basePreset.InstructionTemplateVersion),
		AllowedTools:               normalizeAllowedToolsJSON(mustJSONStringSlice(basePreset.AllowedTools)),
		AllowedTargets:             mustJSONStringSlice(basePreset.AllowedTargetTypes),
		SupportedModes:             mustJSONStringSlice(normalizedSupportedModes),
		ApprovalMode:               basePreset.ApprovalMode,
		DefaultInvocationMode:      defaultInvocationMode,
		CreatedBy:                  trimPtr(&actorID),
	}
	if req.AllowedTools != nil {
		version.AllowedTools = normalizeAllowedToolsJSON(normalizeJSONSlice(req.AllowedTools))
	}
	if req.AllowedTargets != nil {
		version.AllowedTargets = normalizeJSONSlice(req.AllowedTargets)
	}
	version.AllowedTargets = ensureWorkspacePresetAllowedTargets(version.AllowedTargets, basePreset.AllowedTargetTypes)
	if req.Model != nil {
		modelValue := strings.TrimSpace(*req.Model)
		version.Model = &modelValue
	}
	hasPreamble := req.InstructionPreamble != nil
	hasSkills := req.InstructionSkills != nil
	instructionSkillsForAvailable := basePreset.InstructionSkills
	if hasSkills {
		instructionSkillsForAvailable = parseJSONStringSlice(req.InstructionSkills)
	}
	if req.AvailableSkills != nil {
		version.AvailableSkills = model.JSONBlob(mustJSONStringSlice(filterAvailableSkillsForAllowedTools(parseJSONStringSlice(req.AvailableSkills), parseJSONStringSlice(version.AllowedTools), instructionSkillsForAvailable)))
	} else {
		version.AvailableSkills = model.JSONBlob(mustJSONStringSlice(filterAvailableSkillsForAllowedTools(basePreset.AvailableSkills, parseJSONStringSlice(version.AllowedTools), instructionSkillsForAvailable)))
	}
	if version.SystemPrompt != nil {
		// Raw system_prompt is the custom-version source of truth. Legacy
		// instruction decomposition must not overwrite it when both are sent.
		emptyPreamble := ""
		version.InstructionPreamble = &emptyPreamble
		if hasSkills {
			version.InstructionSkills = mustJSONStringSlice(parseJSONStringSlice(req.InstructionSkills))
		} else {
			version.InstructionSkills = mustJSONStringSlice(nil)
		}
		version.InstructionTemplateVersion = ""
	} else if hasPreamble || hasSkills {
		preamble := strings.TrimSpace(stringOrDefault(req.InstructionPreamble, basePreset.InstructionPreamble))
		skills := basePreset.InstructionSkills
		if hasSkills {
			skills = parseJSONStringSlice(req.InstructionSkills)
		}
		version.InstructionPreamble = &preamble
		version.InstructionSkills = mustJSONStringSlice(skills)
		availableSkills := parseJSONStringSlice(json.RawMessage(version.AvailableSkills))
		compiled := agentcontract.CompilePresetInstructionsWithAvailableSkills(preamble, skills, availableSkills)
		version.SystemPrompt = &compiled
		version.InstructionTemplateVersion = agentcontract.InstructionTemplateVersionForPresetWithAvailableSkills(preamble, skills, availableSkills)
	} else {
		version.SystemPrompt = trimPtr(basePreset.SystemPrompt)
	}
	if version.Provider == nil {
		version.Provider = trimPtr(basePreset.Provider)
	}
	if req.Model == nil && version.Model == nil {
		version.Model = trimPtr(basePreset.Model)
	}
	if string(version.ExecutionConfig) == "{}" {
		version.ExecutionConfig = normalizeExecutionConfigJSON(basePreset.ExecutionConfig)
	}
	// Copies start from the family's default size, independent of the source's model override.
	version.ModelTier = presetDefaultAITier(familyKey)
	standard, err := standardModelForTier(version.ModelTier)
	if err != nil {
		return nil, err
	}
	version.Provider, version.Model = &standard.Provider, &standard.Model
	version.ExecutionConfig, err = executionConfigWithModelControls(version.ExecutionConfig, standard.Controls)
	if err != nil {
		return nil, err
	}
	versionValidationAgent := &model.Agent{
		IsSystem:         true,
		PresetKey:        familyKey,
		PresetVersionKey: version.VersionKey,
		RuntimeKind:      version.RuntimeKind,
		Provider:         version.Provider,
		Model:            version.Model,
		ExecutionConfig:  version.ExecutionConfig,
		AllowedTargets:   version.AllowedTargets,
	}
	if _, err := parseAndValidateExecutionConfig(versionValidationAgent); err != nil {
		return nil, err
	}
	if err := s.workspacePresetVersionRepo.Create(ctx, version); err != nil {
		return nil, err
	}
	definition := workspacePresetDefinition(basePreset, *version)
	slog.InfoContext(ctx, "workspace preset version created",
		"workspace_id", workspaceID,
		"family_key", familyKey,
		"version_key", version.VersionKey,
		"actor_id", strings.TrimSpace(actorID),
	)
	return &definition, nil
}

func workspacePresetBaseDefinition(familyKey string) (model.AgentPresetDefinition, error) {
	base, ok := agentPresetVersionDefinition(familyKey, defaultPresetVersionKeyForPresetKey(familyKey))
	if !ok {
		return model.AgentPresetDefinition{}, fmt.Errorf("unsupported preset family %q", familyKey)
	}
	return base, nil
}

func workspacePresetCurrentDefinition(version *model.WorkspaceAgentPresetVersion) (model.AgentPresetDefinition, error) {
	if version == nil {
		return model.AgentPresetDefinition{}, fmt.Errorf("workspace preset version is required")
	}
	base, err := workspacePresetBaseDefinition(normalizePresetKey(version.FamilyKey))
	if err != nil {
		return model.AgentPresetDefinition{}, err
	}
	return workspacePresetDefinition(base, *version), nil
}

func filterAvailableSkillsForAllowedTools(availableSkills, allowedTools, instructionSkills []string) []string {
	if len(availableSkills) == 0 {
		return nil
	}
	instructionSet := make(map[string]struct{}, len(instructionSkills))
	for _, skillKey := range instructionSkills {
		skillKey = agentcontract.CanonicalBuiltInSkillKey(skillKey)
		if skillKey != "" {
			instructionSet[skillKey] = struct{}{}
		}
	}
	allowedSet := make(map[string]struct{}, len(allowedTools))
	for _, toolName := range agentcontract.NormalizeToolNames(allowedTools) {
		allowedSet[toolName] = struct{}{}
	}
	filtered := make([]string, 0, len(availableSkills))
	for _, skillKey := range availableSkills {
		skillKey = strings.TrimSpace(skillKey)
		if skillKey == "" {
			continue
		}
		if _, ok := instructionSet[agentcontract.CanonicalBuiltInSkillKey(skillKey)]; ok {
			continue
		}
		definition, ok := agentcontract.GetBuiltInSkill(skillKey)
		if !ok {
			filtered = append(filtered, skillKey)
			continue
		}
		supported := true
		for _, requiredTool := range agentcontract.NormalizeToolNames(definition.RequiredTools) {
			if _, ok := allowedSet[requiredTool]; !ok {
				supported = false
				break
			}
		}
		if supported {
			filtered = append(filtered, skillKey)
		}
	}
	return filtered
}

func (s *AgentService) ListAgentVersions(ctx context.Context, workspaceID, agentID string) ([]model.AgentVersion, error) {
	agent, err := s.agentRepo.GetByID(ctx, workspaceID, agentID)
	if err != nil {
		return nil, err
	}
	if agent == nil {
		return nil, fmt.Errorf("agent not found")
	}
	if agent.IsSystem {
		return nil, fmt.Errorf("system agents use preset versions")
	}
	if err := s.ensureCustomAgentDefaultVersion(ctx, agent, ""); err != nil {
		return nil, err
	}
	return agentVersionRepoFromAgentRepo(s.agentRepo).ListByAgent(ctx, workspaceID, agentID)
}

func (s *AgentService) CreateAgentVersion(ctx context.Context, workspaceID, agentID string, req model.CreateAgentVersionRequest, actorID string) (*model.AgentVersion, error) {
	agent, err := s.agentRepo.GetByID(ctx, workspaceID, agentID)
	if err != nil {
		return nil, err
	}
	if agent == nil {
		return nil, fmt.Errorf("agent not found")
	}
	if agent.IsSystem {
		return nil, fmt.Errorf("system agents use preset versions")
	}
	if s.entitlementSvc != nil {
		if err := s.entitlementSvc.RequireFeature(ctx, workspaceID, EntitlementFeatureCustomAgents); err != nil {
			return nil, err
		}
	}
	if err := s.ensureCustomAgentDefaultVersion(ctx, agent, actorID); err != nil {
		return nil, err
	}
	versionRepo := agentVersionRepoFromAgentRepo(s.agentRepo)
	base, err := versionRepo.GetActive(ctx, agent)
	if err != nil {
		return nil, err
	}
	if req.SourceVersionID != nil && strings.TrimSpace(*req.SourceVersionID) != "" {
		base, err = versionRepo.GetByID(ctx, workspaceID, agentID, strings.TrimSpace(*req.SourceVersionID))
		if err != nil {
			return nil, err
		}
		if base == nil {
			return nil, fmt.Errorf("source version not found")
		}
	}
	if base == nil {
		return nil, fmt.Errorf("active version not found")
	}
	label := strings.TrimSpace(req.Label)
	if label == "" {
		label = fmt.Sprintf("%s Copy", base.Label)
	}
	version := *base
	version.ID = ""
	version.VersionKey = fmt.Sprintf("custom_%d", time.Now().UTC().UnixNano())
	version.Label = label
	version.Description = trimPtr(req.Description)
	version.CreatedBy = nil
	version.UpdatedBy = nil
	version.DeletedAt = nil
	version.CreatedAt = time.Time{}
	version.UpdatedAt = time.Time{}
	if actorID != "" {
		version.CreatedBy = &actorID
		version.UpdatedBy = &actorID
	}
	applyAgentVersionCreateRequest(&version, req)
	if req.ModelTier != nil {
		resolver := s.agentTierResolver()
		if resolver == nil {
			return nil, fmt.Errorf("model size temporarily unavailable")
		}
		snapshot, resolveErr := resolver.ResolveCustom(
			aiusage.Tier(strings.ToLower(strings.TrimSpace(*req.ModelTier))),
		)
		if resolveErr != nil {
			return nil, resolveErr
		}
		applyModelTierSnapshotToVersion(&version, snapshot)
	}
	if err := s.validateSharedAIProfile(ctx, workspaceID, version.AIProfileID); err != nil {
		return nil, err
	}
	if err := validateAgentVersion(&version); err != nil {
		return nil, err
	}
	if err := versionRepo.Create(ctx, &version); err != nil {
		return nil, err
	}
	return &version, nil
}

func (s *AgentService) UpdateAgentVersion(ctx context.Context, workspaceID, agentID, versionID string, req model.UpdateAgentVersionRequest, actorID string) (*model.AgentVersion, error) {
	agent, err := s.agentRepo.GetByID(ctx, workspaceID, agentID)
	if err != nil {
		return nil, err
	}
	if agent == nil {
		return nil, fmt.Errorf("agent not found")
	}
	if agent.IsSystem {
		return nil, fmt.Errorf("system agents use preset versions")
	}
	versionRepo := agentVersionRepoFromAgentRepo(s.agentRepo)
	version, err := versionRepo.GetByID(ctx, workspaceID, agentID, versionID)
	if err != nil {
		return nil, err
	}
	if version == nil {
		return nil, fmt.Errorf("agent version not found")
	}
	applyAgentVersionUpdateRequest(version, req)
	if req.ModelTier != nil {
		resolver := s.agentTierResolver()
		if resolver == nil {
			return nil, fmt.Errorf("model size temporarily unavailable")
		}
		snapshot, resolveErr := resolver.ResolveCustom(
			aiusage.Tier(strings.ToLower(strings.TrimSpace(*req.ModelTier))),
		)
		if resolveErr != nil {
			return nil, resolveErr
		}
		applyModelTierSnapshotToVersion(version, snapshot)
	}
	if actorID != "" {
		version.UpdatedBy = &actorID
	}
	if err := s.validateSharedAIProfile(ctx, workspaceID, version.AIProfileID); err != nil {
		return nil, err
	}
	if err := validateAgentVersion(version); err != nil {
		return nil, err
	}
	if err := versionRepo.Update(ctx, version); err != nil {
		return nil, err
	}
	if agent.ActiveVersionID != nil && *agent.ActiveVersionID == version.ID {
		applyAgentVersionToAgent(agent, version)
		normalizeAgentRecord(agent)
		if err := s.validateAndMaterializeAgentSkills(ctx, agent); err != nil {
			return nil, err
		}
		if err := s.agentRepo.Update(ctx, agent); err != nil {
			return nil, err
		}
	}
	return version, nil
}

func (s *AgentService) ActivateAgentVersion(ctx context.Context, workspaceID, agentID, versionID string, actorID string) (*model.Agent, error) {
	agent, err := s.agentRepo.GetByID(ctx, workspaceID, agentID)
	if err != nil {
		return nil, err
	}
	if agent == nil {
		return nil, fmt.Errorf("agent not found")
	}
	if agent.IsSystem {
		return nil, fmt.Errorf("system agents use preset versions")
	}
	versionRepo := agentVersionRepoFromAgentRepo(s.agentRepo)
	version, err := versionRepo.GetByID(ctx, workspaceID, agentID, versionID)
	if err != nil {
		return nil, err
	}
	if version == nil {
		return nil, fmt.Errorf("agent version not found")
	}
	applyAgentVersionToAgent(agent, version)
	normalizeAgentRecord(agent)
	if err := s.validateAndMaterializeAgentSkills(ctx, agent); err != nil {
		return nil, err
	}
	if err := validateRuntimeForAgent(agent); err != nil {
		return nil, err
	}
	if err := s.validateSharedAIProfile(ctx, agent.WorkspaceID, agent.AIProfileID); err != nil {
		return nil, err
	}
	if err := s.validateModelRouting(agent); err != nil {
		return nil, err
	}
	if err := s.agentRepo.Update(ctx, agent); err != nil {
		return nil, err
	}
	s.publishSimpleEvent("updated", "agent", agent.ID, agent.WorkspaceID, actorID)
	materializeAgentSystemPrompt(agent)
	return agent, nil
}

func (s *AgentService) DeleteAgentVersion(ctx context.Context, workspaceID, agentID, versionID string) error {
	agent, err := s.agentRepo.GetByID(ctx, workspaceID, agentID)
	if err != nil {
		return err
	}
	if agent == nil {
		return fmt.Errorf("agent not found")
	}
	if agent.IsSystem {
		return fmt.Errorf("system agents use preset versions")
	}
	versionRepo := agentVersionRepoFromAgentRepo(s.agentRepo)
	version, err := versionRepo.GetByID(ctx, workspaceID, agentID, versionID)
	if err != nil {
		return err
	}
	if version == nil {
		return fmt.Errorf("agent version not found")
	}
	if version.VersionKey == "default" {
		return fmt.Errorf("default version cannot be deleted")
	}
	if agent.ActiveVersionID != nil && *agent.ActiveVersionID == version.ID {
		return fmt.Errorf("active version cannot be deleted")
	}
	return versionRepo.Delete(ctx, workspaceID, agentID, versionID)
}

func applyAgentVersionCreateRequest(version *model.AgentVersion, req model.CreateAgentVersionRequest) {
	if req.AIProfileID != nil {
		version.AIProfileID = trimPtr(req.AIProfileID)
	}
	if req.ModelTier != nil {
		version.ModelTier = strings.TrimSpace(*req.ModelTier)
	}
	if req.RuntimeKind != nil {
		version.RuntimeKind = strings.TrimSpace(*req.RuntimeKind)
	}
	if req.Provider != nil {
		version.Provider = trimPtr(req.Provider)
	}
	if req.Model != nil {
		version.Model = trimPtr(req.Model)
	}
	if req.ExecutionConfig != nil {
		version.ExecutionConfig = normalizeExecutionConfigJSON(req.ExecutionConfig)
	}
	if req.SystemPrompt != nil {
		version.SystemPrompt = trimPtr(req.SystemPrompt)
	}
	if req.Skills != nil {
		version.Skills = req.Skills.Normalize()
	}
	if req.AllowedTools != nil {
		version.AllowedTools = normalizeAllowedToolsJSON(normalizeJSONSlice(req.AllowedTools))
	}
	if req.AllowedTargets != nil {
		version.AllowedTargets = normalizeJSONSlice(req.AllowedTargets)
	}
	if req.SupportedModes != nil {
		version.SupportedModes = normalizeJSONSlice(req.SupportedModes)
	}
	if req.DefaultInvocationMode != nil {
		version.DefaultInvocationMode = strings.TrimSpace(*req.DefaultInvocationMode)
	}
}

func applyAgentVersionUpdateRequest(version *model.AgentVersion, req model.UpdateAgentVersionRequest) {
	if req.Label != nil {
		version.Label = strings.TrimSpace(*req.Label)
	}
	if req.Description != nil {
		version.Description = trimPtr(req.Description)
	}
	applyAgentVersionCreateRequest(version, model.CreateAgentVersionRequest{
		RuntimeKind:           req.RuntimeKind,
		ModelTier:             req.ModelTier,
		AIProfileID:           req.AIProfileID,
		Provider:              req.Provider,
		Model:                 req.Model,
		ExecutionConfig:       req.ExecutionConfig,
		SystemPrompt:          req.SystemPrompt,
		Skills:                req.Skills,
		AllowedTools:          req.AllowedTools,
		AllowedTargets:        req.AllowedTargets,
		SupportedModes:        req.SupportedModes,
		DefaultInvocationMode: req.DefaultInvocationMode,
	})
}

func validateAgentVersion(version *model.AgentVersion) error {
	if version == nil {
		return fmt.Errorf("version is required")
	}
	if strings.TrimSpace(version.Label) == "" {
		return fmt.Errorf("version label is required")
	}
	if err := validateRuntimeKind(version.RuntimeKind); err != nil {
		return err
	}
	if err := validateVersionInvocationMode(version.DefaultInvocationMode, version.RuntimeKind, version.SupportedModes); err != nil {
		return err
	}
	return nil
}

func validateVersionInvocationMode(defaultMode, runtimeKind string, supportedModesJSON json.RawMessage) error {
	defaultMode = strings.TrimSpace(defaultMode)
	if defaultMode == "" {
		defaultMode = model.InvocationModeAutonomous
	}
	supportedModes := normalizeVersionSupportedModes(supportedModesJSON, runtimeKind)
	if !slices.Contains(supportedModes, defaultMode) {
		return fmt.Errorf("default_invocation_mode %q must be included in supported_modes", defaultMode)
	}
	return nil
}

func normalizeVersionSupportedModes(raw json.RawMessage, runtimeKind string) []string {
	var values []string
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &values)
	}
	allowed := supportedModesForRuntime(runtimeKind)
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, mode := range allowed {
		allowedSet[mode] = struct{}{}
	}
	seen := make(map[string]struct{}, len(values))
	normalized := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if _, ok := allowedSet[value]; !ok {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		normalized = append(normalized, value)
	}
	if len(normalized) == 0 {
		return allowed
	}
	return normalized
}

func isMissingAgentVersionsStore(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "no such table: agent_versions") ||
		strings.Contains(msg, `relation "agent_versions" does not exist`)
}

func (s *AgentService) cloneWithTx(tx *gorm.DB) *AgentService {
	if tx == nil {
		return s
	}
	clone := *s
	if s.agentRepo != nil {
		clone.agentRepo = s.agentRepo.WithTx(tx)
	}
	if s.workspacePresetVersionRepo != nil {
		clone.workspacePresetVersionRepo = s.workspacePresetVersionRepo.WithTx(tx)
	}
	return &clone
}

func (s *AgentService) applyPresetToSystemAgent(agent *model.Agent, preset model.AgentPresetDefinition, presetVersionKey string) {
	if agent == nil {
		return
	}
	systemPresetKey := normalizePresetKey(agent.PresetKey)
	if systemPresetKey == "" {
		systemPresetKey = normalizePresetKey(preset.FamilyKey)
	}
	if systemPresetKey == "" {
		systemPresetKey = model.AgentPresetEpicPlanner
	}
	presetVersionKey = normalizePresetVersionKey(presetVersionKey)
	if presetVersionKey == "" {
		presetVersionKey = defaultPresetVersionKeyForPresetKey(systemPresetKey)
	}

	agent.PresetKey = systemPresetKey
	agent.PresetVersionKey = presetVersionKey
	if strings.TrimSpace(preset.RuntimeKind) != "" {
		agent.RuntimeKind = preset.RuntimeKind
	} else {
		agent.RuntimeKind = defaultRuntimeKindForPresetKey(systemPresetKey)
	}
	agent.ModelTier = strings.TrimSpace(preset.ModelTier)
	if strings.TrimSpace(preset.DefaultTriggerMode) != "" {
		agent.TriggerMode = preset.DefaultTriggerMode
	} else {
		agent.TriggerMode = defaultTriggerModeForPresetKey(systemPresetKey)
	}
	agent.Provider = trimPtr(preset.Provider)
	agent.Model = trimPtr(preset.Model)
	agent.ExecutionConfig = normalizeExecutionConfigJSON(preset.ExecutionConfig)
	agent.AllowedTools = normalizeAllowedToolsJSON(mustJSONStringSlice(preset.AllowedTools))
	agent.AllowedCommands = mustJSONStringSlice(preset.AllowedCommands)
	agent.AllowedTargets = mustJSONStringSlice(preset.AllowedTargetTypes)
	agent.Skills = skillRefsFromKeys(runtimeSkillKeysForPreset(preset))
	agent.TeamID = nil
	agent.TeamIDs = nil
	agent.ApprovalMode = "never"
	agent.DefaultInvocationMode = preset.DefaultInvocationMode
	if preset.Scope == "workspace" {
		agent.SystemPrompt = preset.SystemPrompt
		agent.InstructionTemplateVersion = preset.InstructionTemplateVersion
	} else {
		agent.SystemPrompt, agent.InstructionTemplateVersion = syncManagedSystemPromptForPreset(systemPresetKey, agent.SystemPrompt, agent.PlanningNotes, agent.InstructionTemplateVersion)
	}
	agent.PlanningNotes = nil
}

func (s *AgentService) validateSystemAgentPresetState(ctx context.Context, agent *model.Agent, preset model.AgentPresetDefinition) error {
	if agent == nil {
		return nil
	}
	normalizeAgentRecord(agent)
	if err := s.validateAndMaterializeAgentSkills(ctx, agent); err != nil {
		return err
	}
	if err := validateAgentPresetKey(agent.PresetKey); err != nil {
		return err
	}
	if err := validateRuntimeForAgentWithPreset(agent, &preset); err != nil {
		return err
	}
	if err := validateTriggerModeForAgent(agent.TriggerMode, agent); err != nil {
		return err
	}
	if err := s.validateSharedAIProfile(ctx, agent.WorkspaceID, agent.AIProfileID); err != nil {
		return err
	}
	if err := s.validateModelRouting(agent); err != nil {
		return err
	}
	return nil
}

func (s *AgentService) propagateWorkspacePresetVersionToPinnedAgents(ctx context.Context, workspaceID string, version *model.WorkspaceAgentPresetVersion, preset model.AgentPresetDefinition) error {
	if s.agentRepo == nil || version == nil {
		return nil
	}
	agents, err := s.agentRepo.List(ctx, workspaceID)
	if err != nil {
		return err
	}
	for idx := range agents {
		agent := &agents[idx]
		if !agent.IsSystem {
			continue
		}
		if normalizePresetKey(agent.PresetKey) != normalizePresetKey(version.FamilyKey) {
			continue
		}
		if normalizePresetVersionKey(agent.PresetVersionKey) != normalizePresetVersionKey(version.VersionKey) {
			continue
		}
		s.applyPresetToSystemAgent(agent, preset, version.VersionKey)
		if err := s.validateSystemAgentPresetState(ctx, agent, preset); err != nil {
			return err
		}
		if err := s.agentRepo.Update(ctx, agent); err != nil {
			return err
		}
	}
	return nil
}

// UpdateWorkspacePresetVersion applies ordinary edits to a workspace preset version.
// Label changes are treated like any other edit and are tracked only via UpdatedBy/LastEditedAt.
func (s *AgentService) UpdateWorkspacePresetVersion(ctx context.Context, workspaceID, versionID string, req model.UpdateWorkspaceAgentPresetVersionRequest, actorID string) (*model.AgentPresetDefinition, error) {
	if s.workspacePresetVersionRepo == nil {
		return nil, fmt.Errorf("workspace preset version repository is not configured")
	}
	workspaceID = strings.TrimSpace(workspaceID)
	versionID = strings.TrimSpace(versionID)
	if workspaceID == "" || versionID == "" {
		return nil, fmt.Errorf("workspace_id and version id are required")
	}

	var definition *model.AgentPresetDefinition
	txDB := s.workspacePresetVersionRepo.DB()
	if txDB == nil {
		return nil, fmt.Errorf("workspace preset version repository db is not configured")
	}
	if err := txDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txSvc := s.cloneWithTx(tx)

		version, err := txSvc.workspacePresetVersionRepo.GetByID(ctx, workspaceID, versionID)
		if err != nil {
			return err
		}
		if version == nil {
			return fmt.Errorf("%w: version %q not found", ErrWorkspacePresetVersionNotFound, versionID)
		}

		currentPreset, err := workspacePresetCurrentDefinition(version)
		if err != nil {
			return err
		}
		familyKey := normalizePresetKey(version.FamilyKey)

		label := strings.TrimSpace(currentPreset.VersionLabel)
		if req.Label != nil {
			label = strings.TrimSpace(*req.Label)
		}
		if label == "" {
			return fmt.Errorf("label is required")
		}

		runtimeKind := strings.TrimSpace(currentPreset.RuntimeKind)
		if req.RuntimeKind != nil {
			runtimeKind = strings.TrimSpace(*req.RuntimeKind)
		}
		if runtimeKind == "" {
			runtimeKind = currentPreset.RuntimeKind
		}
		if err := validateRuntimeKind(runtimeKind); err != nil {
			return err
		}
		if !runtimeAllowedForPreset(familyKey, runtimeKind) {
			return fmt.Errorf("runtime_kind %q is not supported for family %q", runtimeKind, familyKey)
		}

		supportedModes := slices.Clone(currentPreset.SupportedModes)
		if len(req.SupportedModes) > 0 {
			supportedModes = parseJSONStringSlice(req.SupportedModes)
		}
		normalizedSupportedModes, err := validateSupportedModes(runtimeKind, supportedModes)
		if err != nil {
			return err
		}

		defaultInvocationMode := strings.TrimSpace(currentPreset.DefaultInvocationMode)
		if req.DefaultInvocationMode != nil {
			defaultInvocationMode = strings.TrimSpace(*req.DefaultInvocationMode)
		}
		if defaultInvocationMode == "" {
			defaultInvocationMode = currentPreset.DefaultInvocationMode
		}
		if !slices.Contains(normalizedSupportedModes, defaultInvocationMode) {
			return fmt.Errorf("default_invocation_mode %q must be included in supported_modes", defaultInvocationMode)
		}

		version.Label = label
		if req.Description != nil {
			version.Description = trimPtr(req.Description)
		} else {
			version.Description = trimPtr(&currentPreset.Description)
		}
		version.RuntimeKind = runtimeKind
		version.ModelTier = strings.TrimSpace(currentPreset.ModelTier)
		if req.Provider != nil {
			version.Provider = trimPtr(req.Provider)
		} else {
			version.Provider = trimPtr(currentPreset.Provider)
		}
		if req.Model != nil {
			modelValue := strings.TrimSpace(*req.Model)
			version.Model = &modelValue
		} else if currentPreset.Model != nil {
			modelValue := strings.TrimSpace(*currentPreset.Model)
			version.Model = &modelValue
		} else {
			version.Model = nil
		}
		if req.ExecutionConfig != nil {
			version.ExecutionConfig = normalizeExecutionConfigJSON(req.ExecutionConfig)
		} else {
			version.ExecutionConfig = normalizeExecutionConfigJSON(currentPreset.ExecutionConfig)
		}
		version.ModelTier = strings.TrimSpace(currentPreset.ModelTier)
		if version.ModelTier == "" {
			version.ModelTier = deriveAgentModelTier(version.Provider, version.Model, version.ExecutionConfig)
		}
		if req.AllowedTools != nil {
			version.AllowedTools = normalizeAllowedToolsJSON(normalizeJSONSlice(req.AllowedTools))
		} else {
			version.AllowedTools = normalizeAllowedToolsJSON(mustJSONStringSlice(currentPreset.AllowedTools))
		}
		if req.AllowedTargets != nil {
			version.AllowedTargets = normalizeJSONSlice(req.AllowedTargets)
		} else {
			version.AllowedTargets = mustJSONStringSlice(currentPreset.AllowedTargetTypes)
		}
		version.AllowedTargets = ensureWorkspacePresetAllowedTargets(version.AllowedTargets, currentPreset.AllowedTargetTypes)
		version.SupportedModes = mustJSONStringSlice(normalizedSupportedModes)
		version.DefaultInvocationMode = defaultInvocationMode
		version.ApprovalMode = "never"

		hasPreamble := req.InstructionPreamble != nil
		hasSkills := req.InstructionSkills != nil
		instructionSkillsForAvailable := slices.Clone(currentPreset.InstructionSkills)
		if hasSkills {
			instructionSkillsForAvailable = parseJSONStringSlice(req.InstructionSkills)
		}
		availableSkills := slices.Clone(currentPreset.AvailableSkills)
		if req.AvailableSkills != nil {
			availableSkills = filterAvailableSkillsForAllowedTools(parseJSONStringSlice(req.AvailableSkills), parseJSONStringSlice(version.AllowedTools), instructionSkillsForAvailable)
		} else {
			availableSkills = filterAvailableSkillsForAllowedTools(availableSkills, parseJSONStringSlice(version.AllowedTools), instructionSkillsForAvailable)
		}
		version.AvailableSkills = model.JSONBlob(mustJSONStringSlice(availableSkills))
		if req.SystemPrompt != nil {
			version.SystemPrompt = trimPtr(req.SystemPrompt)
			version.InstructionTemplateVersion = ""
			emptyPreamble := ""
			version.InstructionPreamble = &emptyPreamble
			if hasSkills {
				version.InstructionSkills = mustJSONStringSlice(parseJSONStringSlice(req.InstructionSkills))
			} else {
				version.InstructionSkills = mustJSONStringSlice(nil)
			}
		} else if hasPreamble || hasSkills {
			preamble := currentPreset.InstructionPreamble
			if req.InstructionPreamble != nil {
				preamble = strings.TrimSpace(*req.InstructionPreamble)
			}
			skills := slices.Clone(currentPreset.InstructionSkills)
			if hasSkills {
				skills = parseJSONStringSlice(req.InstructionSkills)
			}
			version.InstructionPreamble = &preamble
			version.InstructionSkills = mustJSONStringSlice(skills)
			compiled := agentcontract.CompilePresetInstructionsWithAvailableSkills(preamble, skills, availableSkills)
			version.SystemPrompt = &compiled
			version.InstructionTemplateVersion = agentcontract.InstructionTemplateVersionForPresetWithAvailableSkills(preamble, skills, availableSkills)
		} else {
			version.SystemPrompt = trimPtr(currentPreset.SystemPrompt)
			version.InstructionTemplateVersion = strings.TrimSpace(currentPreset.InstructionTemplateVersion)
			preamble := currentPreset.InstructionPreamble
			version.InstructionPreamble = &preamble
			version.InstructionSkills = mustJSONStringSlice(currentPreset.InstructionSkills)
		}

		now := time.Now().UTC()
		version.UpdatedBy = trimPtr(&actorID)
		version.LastEditedAt = &now

		currentDefinition, err := workspacePresetCurrentDefinition(version)
		if err != nil {
			return err
		}
		versionValidationAgent := &model.Agent{
			IsSystem:  true,
			PresetKey: familyKey,
		}
		txSvc.applyPresetToSystemAgent(versionValidationAgent, currentDefinition, version.VersionKey)
		if err := txSvc.validateSystemAgentPresetState(ctx, versionValidationAgent, currentDefinition); err != nil {
			return err
		}
		if err := txSvc.workspacePresetVersionRepo.Update(ctx, version); err != nil {
			return err
		}
		if err := txSvc.propagateWorkspacePresetVersionToPinnedAgents(ctx, workspaceID, version, currentDefinition); err != nil {
			return err
		}
		definition = &currentDefinition
		return nil
	}); err != nil {
		return nil, err
	}

	slog.InfoContext(ctx, "workspace preset version updated",
		"workspace_id", workspaceID,
		"family_key", normalizePresetKey(definition.FamilyKey),
		"version_key", definition.VersionKey,
		"actor_id", strings.TrimSpace(actorID),
	)
	return definition, nil
}

func (s *AgentService) DeleteWorkspacePresetVersion(ctx context.Context, workspaceID, versionID, actorID string) error {
	if s.workspacePresetVersionRepo == nil {
		return fmt.Errorf("workspace preset version repository is not configured")
	}
	workspaceID = strings.TrimSpace(workspaceID)
	versionID = strings.TrimSpace(versionID)
	if workspaceID == "" || versionID == "" {
		return fmt.Errorf("workspace_id and version id are required")
	}

	version, err := s.workspacePresetVersionRepo.GetByID(ctx, workspaceID, versionID)
	if err != nil {
		return err
	}
	if version == nil {
		return fmt.Errorf("%w: version %q not found", ErrWorkspacePresetVersionNotFound, versionID)
	}

	agents, err := s.agentRepo.List(ctx, workspaceID)
	if err != nil {
		return err
	}
	for _, agent := range agents {
		if !agent.IsSystem {
			continue
		}
		if normalizePresetKey(agent.PresetKey) != normalizePresetKey(version.FamilyKey) {
			continue
		}
		if normalizePresetVersionKey(agent.PresetVersionKey) != strings.TrimSpace(version.VersionKey) {
			continue
		}
		return fmt.Errorf("%w: cannot delete preset version while pinned to %s", ErrWorkspacePresetVersionPinned, strings.TrimSpace(agent.Name))
	}

	if err := s.workspacePresetVersionRepo.Delete(ctx, workspaceID, versionID); err != nil {
		return err
	}
	slog.InfoContext(ctx, "workspace preset version deleted",
		"workspace_id", workspaceID,
		"family_key", normalizePresetKey(version.FamilyKey),
		"version_key", strings.TrimSpace(version.VersionKey),
		"actor_id", strings.TrimSpace(actorID),
	)
	return nil
}

// ListToolCatalog returns the tool catalog with categories and preset mappings.
func (s *AgentService) ListToolCatalog() model.ToolCatalogResponse {
	catalog := agentcontract.ListToolCatalog()
	presets := ListAgentPresets()
	for idx := range catalog.Tools {
		tool := &catalog.Tools[idx]
		presetSet := make(map[string]struct{}, len(presets))
		presetKeys := make([]string, 0, len(presets))
		for _, preset := range presets {
			if slices.Contains(preset.AllowedTools, tool.Name) {
				if _, exists := presetSet[preset.Key]; exists {
					continue
				}
				presetSet[preset.Key] = struct{}{}
				presetKeys = append(presetKeys, preset.Key)
			}
		}
		tool.Presets = presetKeys
	}
	return catalog
}

// ListToolCatalogForWorkspace merges the frozen host-tool contract with the
// workspace's enabled, discovered external MCP aliases.
func (s *AgentService) ListToolCatalogForWorkspace(ctx context.Context, workspaceID string) (model.ToolCatalogResponse, error) {
	catalog := s.ListToolCatalog()
	if s.externalMCPService == nil || !s.externalMCPService.Enabled() || strings.TrimSpace(workspaceID) == "" {
		return catalog, nil
	}
	externalTools, err := s.externalMCPService.ListToolCatalog(ctx, workspaceID)
	if err != nil {
		return model.ToolCatalogResponse{}, err
	}
	if len(externalTools) == 0 {
		return catalog, nil
	}
	catalog.Tools = append(catalog.Tools, externalTools...)
	if !slices.Contains(catalog.Categories, "External MCP") {
		catalog.Categories = append(catalog.Categories, "External MCP")
	}
	return catalog, nil
}

func (s *AgentService) ListModelProviders() []model.AgentModelProviderOption {
	options := make([]model.AgentModelProviderOption, 0, 3)
	if s.isModelProviderConfigured(model.AgentModelProviderAnthropic) {
		options = append(options, model.AgentModelProviderOption{
			Value:                   model.AgentModelProviderAnthropic,
			Label:                   "Anthropic",
			DefaultModel:            defaultAnthropicAgentModel,
			ModelPlaceholder:        defaultAnthropicAgentModel,
			SupportsReasoningEffort: false,
			SupportsServiceTier:     false,
		})
	}
	if s.isModelProviderConfigured(model.AgentModelProviderOpenAI) {
		options = append(options, model.AgentModelProviderOption{
			Value:                     model.AgentModelProviderOpenAI,
			Label:                     "OpenAI",
			DefaultModel:              defaultOpenAIAgentModel,
			ModelPlaceholder:          defaultOpenAIAgentModel,
			SupportsReasoningEffort:   true,
			SupportedReasoningEfforts: slices.Clone(supportedAgentReasoningEfforts),
			SupportsServiceTier:       true,
			SupportedServiceTiers:     slices.Clone(supportedAgentServiceTiers),
		})
	}
	if s.isModelProviderConfigured(model.AgentModelProviderOpenRouter) {
		options = append(options, model.AgentModelProviderOption{
			Value:                     model.AgentModelProviderOpenRouter,
			Label:                     "OpenRouter",
			DefaultModel:              defaultOpenRouterAgentModel,
			ModelPlaceholder:          defaultOpenRouterAgentModel,
			SupportsReasoningEffort:   true,
			SupportedReasoningEfforts: slices.Clone(supportedAgentReasoningEfforts),
			SupportsServiceTier:       false,
		})
	}
	return options
}

// CreateAgent creates a new agent.
func (s *AgentService) CreateAgent(ctx context.Context, req model.CreateAgentRequest, actorID string) (*model.Agent, error) {
	return s.createCustomAgent(ctx, req, actorID, nil)
}

func (s *AgentService) createCustomAgent(ctx context.Context, req model.CreateAgentRequest, actorID string, sourceTemplate *model.AgentTemplate) (*model.Agent, error) {
	if req.WorkspaceID == "" || strings.TrimSpace(req.Name) == "" {
		return nil, fmt.Errorf("workspace_id and name are required")
	}
	if s.entitlementSvc != nil {
		if err := s.entitlementSvc.RequireFeature(ctx, req.WorkspaceID, EntitlementFeatureCustomAgents); err != nil {
			return nil, err
		}
	}
	if req.PresetKey != nil && strings.TrimSpace(*req.PresetKey) != "" {
		return nil, fmt.Errorf("custom agents cannot specify preset_key")
	}
	if req.PresetVersionKey != nil && strings.TrimSpace(*req.PresetVersionKey) != "" {
		return nil, fmt.Errorf("custom agents cannot specify preset_version_key")
	}
	if req.IconKey != nil {
		if err := validateAgentIconKey(*req.IconKey); err != nil {
			return nil, err
		}
	}

	skills := req.Skills.Normalize()
	if skills == nil {
		skills = model.AgentSkillRefs{}
	}

	role := strings.TrimSpace(req.Role)
	if role == "" {
		role = "Custom Agent"
	}
	runtimeKind := strings.TrimSpace(stringOrDefault(req.RuntimeKind, "native_sdk"))
	if runtimeKind == "" {
		runtimeKind = "native_sdk"
	}
	triggerMode := stringOrDefault(req.TriggerMode, "manual")
	if triggerMode == "" {
		triggerMode = "manual"
	}
	if err := validateRuntimeKind(runtimeKind); err != nil {
		return nil, err
	}

	approvalMode := "risk_based"
	if req.ApprovalMode != nil && *req.ApprovalMode != "" {
		approvalMode = *req.ApprovalMode
	}
	maxConcurrentRuns := 1
	if req.MaxConcurrentRuns != nil && *req.MaxConcurrentRuns > 0 {
		maxConcurrentRuns = *req.MaxConcurrentRuns
	}
	teamIDs := resolveCreateAgentTeamIDs(req)

	agent := &model.Agent{
		WorkspaceID:                req.WorkspaceID,
		Name:                       strings.TrimSpace(req.Name),
		IconKey:                    normalizeAgentIconKey(stringOrDefault(req.IconKey, "")),
		PresetKey:                  "",
		PresetVersionKey:           "",
		SourcePresetKey:            "",
		SourcePresetVersionKey:     "",
		Role:                       role,
		Status:                     "idle",
		RuntimeKind:                runtimeKind,
		ModelTier:                  strings.TrimSpace(stringOrDefault(req.ModelTier, "")),
		AIProfileID:                trimPtr(req.AIProfileID),
		Skills:                     skills,
		TriggerMode:                triggerMode,
		Provider:                   trimPtr(req.Provider),
		Model:                      trimPtr(req.Model),
		ExecutionConfig:            normalizeExecutionConfigJSON(req.ExecutionConfig),
		SystemPrompt:               trimPtr(req.SystemPrompt),
		InstructionTemplateVersion: "",
		PlanningNotes:              nil,
		MonthlyTokenBudget:         normalizeTokenBudget(req.MonthlyTokenBudget),
		TeamID:                     firstTeamIDPtr(teamIDs),
		TeamIDs:                    teamIDs,
		AllowedTools:               normalizeAllowedToolsJSON(normalizeJSONSlice(req.AllowedTools)),
		AllowedCommands:            normalizeJSONSlice(req.AllowedCommands),
		AllowedTargets:             sliceOrPresetJSON(req.AllowedTargets, []string{"task"}),
		ApprovalMode:               approvalMode,
		MaxConcurrentRuns:          maxConcurrentRuns,
		DefaultInvocationMode:      stringOrDefault(req.DefaultInvocationMode, model.InvocationModeInteractive),
	}
	if req.ModelTier != nil {
		resolver := s.agentTierResolver()
		if resolver == nil {
			return nil, fmt.Errorf("model size temporarily unavailable")
		}
		snapshot, err := resolver.ResolveCustom(
			aiusage.Tier(strings.ToLower(strings.TrimSpace(*req.ModelTier))),
		)
		if err != nil {
			return nil, err
		}
		applyModelTierSnapshotToAgent(agent, snapshot)
	}
	if sourceTemplate != nil {
		agent.SourceTemplateID = &sourceTemplate.ID
		agent.SourceTemplateKey = strings.TrimSpace(sourceTemplate.Key)
	}
	if err := s.assignInitialStandardProfile(ctx, agent, "small"); err != nil {
		return nil, err
	}
	normalizeAgentRecord(agent)
	if err := s.validateAndMaterializeAgentSkills(ctx, agent); err != nil {
		return nil, err
	}
	if err := validateRuntimeForAgent(agent); err != nil {
		return nil, err
	}
	if err := validateTriggerModeForAgent(agent.TriggerMode, agent); err != nil {
		return nil, err
	}
	if err := s.validateSharedAIProfile(ctx, agent.WorkspaceID, agent.AIProfileID); err != nil {
		return nil, err
	}
	if err := s.validateModelRouting(agent); err != nil {
		return nil, err
	}

	if err := s.agentRepo.Create(ctx, agent); err != nil {
		return nil, err
	}
	if err := s.ensureCustomAgentDefaultVersion(ctx, agent, actorID); err != nil {
		return nil, err
	}

	newValue := agent.Name
	if s.activitySvc != nil {
		_ = s.activitySvc.Log(ctx, agent.WorkspaceID, "agent", agent.ID, &actorID, "created", nil, nil, &newValue, nil)
	}

	s.publishSimpleEvent("created", "agent", agent.ID, agent.WorkspaceID, actorID)

	materializeAgentSystemPrompt(agent)
	s.trackProductEvent(ctx, ProductAnalyticsEvent{
		SemanticKey: "agent_created:" + agent.ID, UserID: actorID,
		WorkspaceID: agent.WorkspaceID, Name: "agent_created", Source: "api", OccurredAt: agent.CreatedAt,
		Attributes: map[string]any{"entity_id": agent.ID, "runtime_kind": agent.RuntimeKind, "trigger_mode": agent.TriggerMode, "source_template_id": agent.SourceTemplateID, "module": "automation"},
	})
	return agent, nil
}

// UpdateAgent updates an existing agent.
func (s *AgentService) UpdateAgent(ctx context.Context, workspaceID, id string, req model.UpdateAgentRequest, actorID string) (*model.Agent, error) {
	agent, err := s.agentRepo.GetByID(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	if agent == nil {
		return nil, fmt.Errorf("agent not found")
	}
	if !agent.IsSystem && s.entitlementSvc != nil {
		if err := s.entitlementSvc.RequireFeature(ctx, workspaceID, EntitlementFeatureCustomAgents); err != nil {
			return nil, err
		}
	}
	if req.TeamID != nil && req.TeamIDs != nil {
		return nil, fmt.Errorf("team_ids and legacy team_id cannot both be set")
	}
	if isExternalA2AAgent(agent) {
		if req, err = sanitizeExternalA2AAgentUpdate(agent, req); err != nil {
			return nil, err
		}
	}
	if agent.IsSystem {
		if req.ModelTier != nil {
			return nil, fmt.Errorf("built-in model size is Helpin-managed")
		}
		systemPresetKey := normalizePresetKey(agent.PresetKey)
		if systemPresetKey == "" {
			systemPresetKey = model.AgentPresetEpicPlanner
		}
		if req.PresetKey != nil && normalizePresetKey(*req.PresetKey) != systemPresetKey {
			return nil, fmt.Errorf("system agent preset cannot be changed")
		}
		if (req.TeamID != nil && trimPtr(req.TeamID) != nil) || (req.TeamIDs != nil && len(normalizeServiceTeamIDs(*req.TeamIDs)) > 0) {
			return nil, fmt.Errorf("system agent cannot be restricted to a team")
		}
		if req.Skills != nil {
			return nil, fmt.Errorf("system agent skills are preset-owned")
		}
		if req.IconKey != nil {
			return nil, fmt.Errorf("system agent icon is preset-owned")
		}
	} else {
		if req.PresetKey != nil && strings.TrimSpace(*req.PresetKey) != "" {
			return nil, fmt.Errorf("custom agents cannot specify preset_key")
		}
		if req.PresetVersionKey != nil && strings.TrimSpace(*req.PresetVersionKey) != "" {
			return nil, fmt.Errorf("custom agents cannot specify preset_version_key")
		}
	}
	if req.IconKey != nil {
		if err := validateAgentIconKey(*req.IconKey); err != nil {
			return nil, err
		}
	}

	presetChanged := false
	if req.Name != nil {
		agent.Name = strings.TrimSpace(*req.Name)
	}
	if req.IconKey != nil {
		agent.IconKey = normalizeAgentIconKey(*req.IconKey)
	}
	if req.PresetKey != nil && agent.IsSystem {
		agent.PresetKey = normalizePresetKey(*req.PresetKey)
		presetChanged = true
	}
	if req.PresetVersionKey != nil && agent.IsSystem {
		agent.PresetVersionKey = normalizePresetVersionKey(*req.PresetVersionKey)
		presetChanged = true
	} else if req.PresetKey != nil && agent.IsSystem {
		agent.PresetVersionKey = defaultPresetVersionKeyForPresetKey(agent.PresetKey)
		presetChanged = true
	}
	if req.Role != nil {
		agent.Role = strings.TrimSpace(*req.Role)
	}
	if req.Status != nil {
		agent.Status = *req.Status
	}
	resolvedPresetKey := normalizePresetKey(agent.EffectivePresetKey())
	if resolvedPresetKey == "" {
		resolvedPresetKey = defaultPresetKeyForAgent(agent.IsSystem)
	}
	resolvedPresetVersionKey := normalizePresetVersionKey(agent.EffectivePresetVersionKey())
	if resolvedPresetVersionKey == "" {
		resolvedPresetVersionKey = defaultPresetVersionKeyForPresetKey(resolvedPresetKey)
	}
	preset, hasPreset := s.resolvePresetDefinition(ctx, workspaceID, resolvedPresetKey, resolvedPresetVersionKey)
	if agent.IsSystem && req.PresetVersionKey != nil && !hasPreset {
		return nil, fmt.Errorf("%w: preset version %q no longer exists", ErrWorkspacePresetVersionNotFound, resolvedPresetVersionKey)
	}
	if agent.IsSystem && req.RuntimeKind != nil && strings.TrimSpace(*req.RuntimeKind) != "" {
		expectedRuntimeKind := defaultRuntimeKindForPresetKey(resolvedPresetKey)
		if hasPreset && strings.TrimSpace(preset.RuntimeKind) != "" {
			expectedRuntimeKind = strings.TrimSpace(preset.RuntimeKind)
		}
		if strings.TrimSpace(*req.RuntimeKind) != expectedRuntimeKind {
			return nil, fmt.Errorf("system agent runtime must match preset runtime %q", expectedRuntimeKind)
		}
	}
	if req.RuntimeKind != nil && strings.TrimSpace(*req.RuntimeKind) != "" {
		if err := validateRuntimeKind(*req.RuntimeKind); err != nil {
			return nil, err
		}
		agent.RuntimeKind = *req.RuntimeKind
	} else if presetChanged {
		if hasPreset && preset.RuntimeKind != "" {
			agent.RuntimeKind = preset.RuntimeKind
		} else {
			agent.RuntimeKind = "native_sdk"
		}
	}
	if req.AIProfileID != nil {
		agent.AIProfileID = trimPtr(req.AIProfileID)
	}
	if req.ModelTier != nil {
		agent.ModelTier = strings.TrimSpace(*req.ModelTier)
	}
	if req.Skills != nil {
		agent.Skills = req.Skills.Normalize()
	}
	if req.TriggerMode != nil && strings.TrimSpace(*req.TriggerMode) != "" {
		agent.TriggerMode = *req.TriggerMode
	} else if presetChanged {
		if hasPreset && preset.DefaultTriggerMode != "" {
			agent.TriggerMode = preset.DefaultTriggerMode
		} else {
			agent.TriggerMode = "manual"
		}
	}
	if req.Provider != nil {
		agent.Provider = trimPtr(req.Provider)
	}
	if req.Model != nil {
		agent.Model = trimPtr(req.Model)
	}
	if req.ExecutionConfig != nil {
		agent.ExecutionConfig = normalizeExecutionConfigJSON(req.ExecutionConfig)
	} else if presetChanged && hasPreset {
		agent.ExecutionConfig = normalizeExecutionConfigJSON(preset.ExecutionConfig)
	}
	if req.SystemPrompt != nil {
		agent.SystemPrompt = trimPtr(req.SystemPrompt)
		agent.InstructionTemplateVersion = ""
	}
	if req.PlanningNotes != nil {
		agent.PlanningNotes = trimPtr(req.PlanningNotes)
	}
	if req.MonthlyTokenBudget != nil {
		agent.MonthlyTokenBudget = normalizeTokenBudget(req.MonthlyTokenBudget)
	}
	if req.ActiveTaskID != nil {
		agent.ActiveTaskID = req.ActiveTaskID
	}
	if req.TeamIDs != nil {
		agent.TeamIDs = normalizeServiceTeamIDs(*req.TeamIDs)
		agent.TeamID = firstTeamIDPtr(agent.TeamIDs)
	} else if req.TeamID != nil {
		agent.TeamIDs = resolveLegacyAgentTeamIDs(req.TeamID)
		agent.TeamID = firstTeamIDPtr(agent.TeamIDs)
	}
	if req.AllowedTools != nil {
		agent.AllowedTools = normalizeAllowedToolsJSON(normalizeJSONSlice(req.AllowedTools))
	} else if presetChanged && hasPreset {
		agent.AllowedTools = normalizeAllowedToolsJSON(mustJSONStringSlice(preset.AllowedTools))
	}
	if req.AllowedCommands != nil {
		agent.AllowedCommands = normalizeJSONSlice(req.AllowedCommands)
	} else if presetChanged && hasPreset {
		agent.AllowedCommands = mustJSONStringSlice(preset.AllowedCommands)
	}
	if req.AllowedTargets != nil {
		agent.AllowedTargets = normalizeJSONSlice(req.AllowedTargets)
	} else if presetChanged && hasPreset {
		agent.AllowedTargets = mustJSONStringSlice(preset.AllowedTargetTypes)
	}
	if req.ApprovalMode != nil && *req.ApprovalMode != "" {
		agent.ApprovalMode = *req.ApprovalMode
	} else if presetChanged && hasPreset && preset.ApprovalMode != "" {
		agent.ApprovalMode = preset.ApprovalMode
	}
	if req.MaxConcurrentRuns != nil && *req.MaxConcurrentRuns > 0 {
		agent.MaxConcurrentRuns = *req.MaxConcurrentRuns
	}
	if req.DefaultInvocationMode != nil {
		agent.DefaultInvocationMode = strings.TrimSpace(*req.DefaultInvocationMode)
	} else if presetChanged && hasPreset {
		agent.DefaultInvocationMode = preset.DefaultInvocationMode
	}
	if presetChanged && (req.Role == nil || strings.TrimSpace(*req.Role) == "") {
		if hasPreset && preset.DefaultRole != "" {
			agent.Role = preset.DefaultRole
		} else {
			agent.Role = "Agent"
		}
	}
	if agent.IsSystem {
		systemPresetKey := normalizePresetKey(agent.PresetKey)
		if systemPresetKey == "" {
			systemPresetKey = model.AgentPresetEpicPlanner
		}
		agent.PresetKey = systemPresetKey
		if hasPreset {
			s.applyPresetToSystemAgent(agent, preset, resolvedPresetVersionKey)
			if req.Provider != nil {
				agent.Provider = trimPtr(req.Provider)
			}
			if req.Model != nil {
				agent.Model = trimPtr(req.Model)
			}
			if req.ExecutionConfig != nil {
				agent.ExecutionConfig = normalizeExecutionConfigJSON(req.ExecutionConfig)
			}
		} else {
			agent.PresetVersionKey = resolvedPresetVersionKey
			agent.RuntimeKind = defaultRuntimeKindForPresetKey(systemPresetKey)
			agent.TriggerMode = defaultTriggerModeForPresetKey(systemPresetKey)
			agent.TeamID = nil
			agent.TeamIDs = nil
			agent.ApprovalMode = "never"
			agent.SystemPrompt, agent.InstructionTemplateVersion = syncManagedSystemPromptForPreset(systemPresetKey, agent.SystemPrompt, agent.PlanningNotes, agent.InstructionTemplateVersion)
			agent.PlanningNotes = nil
		}
	} else {
		agent.SourcePresetKey = ""
		agent.SourcePresetVersionKey = ""
		agent.PresetKey = ""
		agent.PresetVersionKey = ""
		agent.InstructionTemplateVersion = ""
		if resolvedPresetKey != model.AgentPresetEpicPlanner {
			agent.PlanningNotes = nil
		}
		if req.ModelTier != nil {
			resolver := s.agentTierResolver()
			if resolver == nil {
				return nil, fmt.Errorf("model size temporarily unavailable")
			}
			snapshot, resolveErr := resolver.ResolveCustom(
				aiusage.Tier(strings.ToLower(strings.TrimSpace(*req.ModelTier))),
			)
			if resolveErr != nil {
				return nil, resolveErr
			}
			applyModelTierSnapshotToAgent(agent, snapshot)
		}
	}
	normalizeAgentRecord(agent)
	if err := s.validateAndMaterializeAgentSkills(ctx, agent); err != nil {
		return nil, err
	}
	if err := validateAgentPresetKey(agent.PresetKey); err != nil {
		return nil, err
	}
	if hasPreset {
		if err := validateRuntimeForAgentWithPreset(agent, &preset); err != nil {
			return nil, err
		}
	} else if err := validateRuntimeForAgent(agent); err != nil {
		return nil, err
	}
	if err := validateTriggerModeForAgent(agent.TriggerMode, agent); err != nil {
		return nil, err
	}
	if err := s.validateSharedAIProfile(ctx, agent.WorkspaceID, agent.AIProfileID); err != nil {
		return nil, err
	}
	if err := s.validateModelRouting(agent); err != nil {
		return nil, err
	}
	if !agent.IsSystem {
		if err := s.syncActiveCustomAgentVersionFromAgent(ctx, agent, actorID); err != nil {
			return nil, err
		}
	}

	if err := s.agentRepo.Update(ctx, agent); err != nil {
		return nil, err
	}
	if isExternalA2AAgent(agent) && req.Name != nil && s.externalA2ANames != nil {
		if err := s.externalA2ANames.SyncNameForAgent(ctx, agent.WorkspaceID, agent.ID, agent.Name); err != nil {
			return nil, err
		}
	}

	if s.activitySvc != nil {
		_ = s.activitySvc.Log(ctx, agent.WorkspaceID, "agent", agent.ID, &actorID, "updated", nil, nil, nil, nil)
	}

	s.publishSimpleEvent("updated", "agent", agent.ID, agent.WorkspaceID, actorID)
	materializeAgentSystemPrompt(agent)
	return agent, nil
}

// DeleteAgent removes an agent.
func (s *AgentService) DeleteAgent(ctx context.Context, workspaceID, id, actorID string) error {
	agent, err := s.agentRepo.GetByID(ctx, workspaceID, id)
	if err != nil {
		return err
	}
	if agent == nil {
		return fmt.Errorf("agent not found")
	}
	if agent.IsSystem {
		return fmt.Errorf("system agents cannot be deleted")
	}

	if err := s.agentRepo.Delete(ctx, workspaceID, id); err != nil {
		return err
	}

	_ = s.activitySvc.Log(ctx, workspaceID, "agent", id, &actorID, "deleted", nil, nil, nil, nil)

	s.publishSimpleEvent("deleted", "agent", id, workspaceID, actorID)

	return nil
}

// ListAgentRuns returns runs for an agent.
func (s *AgentService) ListAgentRuns(ctx context.Context, workspaceID, agentID string, pagination model.PMPagination) ([]model.AgentRun, int64, error) {
	if workspaceID == "" {
		return nil, 0, fmt.Errorf("workspace_id is required")
	}
	runs, total, err := s.runRepo.ListByAgent(ctx, workspaceID, agentID, pagination)
	if err != nil {
		return nil, 0, err
	}
	normalized := s.normalizeRunCollection(s.reconcileStuckRuns(ctx, runs))
	s.enrichRunTargets(ctx, workspaceID, normalized)
	return normalized, total, nil
}

// ListWorkspaceRuns returns runs across the entire workspace.
func (s *AgentService) ListWorkspaceRuns(ctx context.Context, workspaceID string, pagination model.PMPagination) ([]model.AgentRun, int64, error) {
	if workspaceID == "" {
		return nil, 0, fmt.Errorf("workspace_id is required")
	}
	runs, total, err := s.runRepo.ListByWorkspace(ctx, workspaceID, pagination)
	if err != nil {
		return nil, 0, err
	}
	normalized := s.normalizeRunCollection(s.reconcileStuckRuns(ctx, runs))
	s.enrichRunTargets(ctx, workspaceID, normalized)
	return normalized, total, nil
}

// CountWorkspaceRunsRequiringAttention returns the lightweight workspace badge
// count without hydrating agent run input or output payloads.
func (s *AgentService) CountWorkspaceRunsRequiringAttention(ctx context.Context, workspaceID string) (int64, error) {
	if workspaceID == "" {
		return 0, fmt.Errorf("workspace_id is required")
	}
	count, err := s.runRepo.CountWorkspaceRunsRequiringAttention(ctx, workspaceID)
	if err != nil {
		return 0, err
	}
	return count, nil
}

// GetAgentAnalytics returns bucketed run and token trends for one agent.
func (s *AgentService) GetAgentAnalytics(ctx context.Context, workspaceID, agentID, rangeKey string) (*model.AgentAnalyticsResponse, error) {
	if workspaceID == "" {
		return nil, fmt.Errorf("workspace_id is required")
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, fmt.Errorf("agent_id is required")
	}
	agent, err := s.agentRepo.GetByID(ctx, workspaceID, agentID)
	if err != nil {
		return nil, err
	}
	if agent == nil {
		return nil, fmt.Errorf("agent not found")
	}

	now := time.Now().UTC()
	rangeKey = strings.TrimSpace(rangeKey)
	if rangeKey == "" {
		rangeKey = "30d"
	}
	bucket := "day"
	var starts []time.Time
	switch rangeKey {
	case "7d":
		starts = dayBucketStarts(now, 7)
	case "30d":
		starts = dayBucketStarts(now, 30)
	case "90d":
		starts = dayBucketStarts(now, 90)
	case "12m":
		bucket = "month"
		starts = monthBucketStarts(now, 12)
	default:
		return nil, fmt.Errorf("unsupported analytics range %q", rangeKey)
	}
	if len(starts) == 0 {
		return &model.AgentAnalyticsResponse{Range: rangeKey, Bucket: bucket, Series: []model.AgentAnalyticsPoint{}}, nil
	}

	runs, err := s.runRepo.ListByAgentSince(ctx, workspaceID, agentID, starts[0])
	if err != nil {
		return nil, err
	}
	points := make([]model.AgentAnalyticsPoint, len(starts))
	indexByPeriod := make(map[string]int, len(starts))
	for idx, start := range starts {
		period := analyticsPeriodKey(start, bucket)
		points[idx] = model.AgentAnalyticsPoint{Period: period}
		indexByPeriod[period] = idx
	}
	for _, run := range runs {
		period := analyticsPeriodKey(run.CreatedAt.UTC(), bucket)
		idx, ok := indexByPeriod[period]
		if !ok {
			continue
		}
		points[idx].Runs++
		points[idx].Tokens += run.TokensUsed
		status, _ := model.NormalizeAgentRunStatus(run.Status, run.PauseReason, run.ApprovalState, run.ExecutionStage)
		switch status {
		case model.AgentRunStatusCompleted:
			points[idx].Completed++
		case model.AgentRunStatusFailed:
			points[idx].Failed++
		case model.AgentRunStatusPaused:
			points[idx].NeedsAttention++
		}
	}
	return &model.AgentAnalyticsResponse{
		Range:  rangeKey,
		Bucket: bucket,
		Series: points,
	}, nil
}

func dayBucketStarts(now time.Time, count int) []time.Time {
	if count <= 0 {
		return nil
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	starts := make([]time.Time, count)
	for idx := 0; idx < count; idx++ {
		starts[idx] = today.AddDate(0, 0, idx-count+1)
	}
	return starts
}

func monthBucketStarts(now time.Time, count int) []time.Time {
	if count <= 0 {
		return nil
	}
	thisMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	starts := make([]time.Time, count)
	for idx := 0; idx < count; idx++ {
		starts[idx] = thisMonth.AddDate(0, idx-count+1, 0)
	}
	return starts
}

func analyticsPeriodKey(t time.Time, bucket string) string {
	t = t.UTC()
	if bucket == "month" {
		return t.Format("2006-01")
	}
	return t.Format("2006-01-02")
}

// ListRecentRunsForActor returns the most recent runs the given user triggered
// in the workspace. Used by the command runs rail to rehydrate standalone runs
// after a refresh.
func (s *AgentService) ListRecentRunsForActor(ctx context.Context, workspaceID, actorID string, limit int) ([]model.AgentRun, error) {
	if workspaceID == "" {
		return nil, fmt.Errorf("workspace_id is required")
	}
	if actorID == "" {
		return []model.AgentRun{}, nil
	}
	runs, err := s.runRepo.ListRecentForActor(ctx, workspaceID, actorID, limit)
	if err != nil {
		return nil, err
	}
	normalized := s.normalizeRunCollection(s.reconcileStuckRuns(ctx, runs))
	s.enrichRunTargets(ctx, workspaceID, normalized)
	return normalized, nil
}

type dockRunCursor struct {
	ActivityAt time.Time `json:"activity_at"`
	ID         string    `json:"id"`
}

func encodeDockRunCursor(activityAt time.Time, id string) string {
	payload, _ := json.Marshal(dockRunCursor{ActivityAt: activityAt, ID: id})
	return base64.RawURLEncoding.EncodeToString(payload)
}

func decodeDockRunCursor(value string) (time.Time, string, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return time.Time{}, "", ErrDockRunInvalidCursor
	}
	var cursor dockRunCursor
	if err := json.Unmarshal(decoded, &cursor); err != nil || cursor.ActivityAt.IsZero() || strings.TrimSpace(cursor.ID) == "" {
		return time.Time{}, "", ErrDockRunInvalidCursor
	}
	return cursor.ActivityAt, cursor.ID, nil
}

// ListDockRunsForActor returns the current user's active runs followed by one
// stable cursor page of settled non-chat runs.
func (s *AgentService) ListDockRunsForActor(
	ctx context.Context,
	workspaceID string,
	actorID string,
	limit int,
	encodedCursor string,
) (*model.DockRunListResponse, error) {
	if strings.TrimSpace(workspaceID) == "" {
		return nil, fmt.Errorf("workspace_id is required")
	}
	if strings.TrimSpace(actorID) == "" {
		return &model.DockRunListResponse{Runs: []model.DockRunSummary{}}, nil
	}
	if limit <= 0 {
		limit = 30
	}
	if limit > 50 {
		limit = 50
	}
	var before *time.Time
	var beforeID string
	if encodedCursor != "" {
		decodedAt, decodedID, err := decodeDockRunCursor(encodedCursor)
		if err != nil {
			return nil, err
		}
		before = &decodedAt
		beforeID = decodedID
	}
	var runs []model.AgentRun
	if encodedCursor == "" {
		active, err := s.runRepo.ListActiveDockRunsForActor(ctx, workspaceID, actorID)
		if err != nil {
			return nil, err
		}
		runs = append(runs, active...)
	}
	settled, err := s.runRepo.ListSettledDockRunsForActor(ctx, workspaceID, actorID, limit+1, before, beforeID)
	if err != nil {
		return nil, err
	}
	response := &model.DockRunListResponse{}
	if len(settled) > limit {
		settled = settled[:limit]
		last := settled[len(settled)-1]
		next := encodeDockRunCursor(last.UpdatedAt, last.ID)
		response.NextCursor = &next
	}
	runs = append(runs, settled...)
	summaries, err := s.summarizeDockRuns(ctx, workspaceID, actorID, runs)
	if err != nil {
		return nil, err
	}
	summaries.NextCursor = response.NextCursor
	return summaries, nil
}

func (s *AgentService) summarizeDockRuns(ctx context.Context, workspaceID, actorID string, runs []model.AgentRun) (*model.DockRunListResponse, error) {
	response := &model.DockRunListResponse{}
	normalized := s.normalizeDockRunCollection(s.reconcileStuckRuns(ctx, runs))
	s.enrichRunTargets(ctx, workspaceID, normalized)

	agentIDs := make([]string, 0, len(normalized))
	seenAgentIDs := make(map[string]struct{}, len(normalized))
	for _, run := range normalized {
		if _, seen := seenAgentIDs[run.AgentID]; seen {
			continue
		}
		seenAgentIDs[run.AgentID] = struct{}{}
		agentIDs = append(agentIDs, run.AgentID)
	}
	agents, err := s.agentRepo.ListByIDs(ctx, workspaceID, agentIDs)
	if err != nil {
		return nil, err
	}
	agentsByID := make(map[string]model.Agent, len(agents))
	for _, agent := range agents {
		agentsByID[agent.ID] = agent
	}

	var settledIDs []string
	for i := range normalized {
		if standaloneResult(&normalized[i]) != nil {
			settledIDs = append(settledIDs, normalized[i].ID)
		}
	}
	reads, start, err := s.runRepo.DockReadCursors(ctx, workspaceID, actorID, settledIDs)
	if err != nil {
		return nil, err
	}
	response.Runs = make([]model.DockRunSummary, 0, len(normalized))
	for _, run := range normalized {
		agent := agentsByID[run.AgentID]
		agentID := run.AgentID
		agentName := "Agent"
		if agent.ID != "" {
			agentID = agent.ID
		}
		if strings.TrimSpace(agent.Name) != "" {
			agentName = agent.Name
		}
		attentionKind := dockRunAttentionKind(run)
		if attentionKind != "" {
			response.AttentionCount++
		}
		result := standaloneResult(&run)
		if result != nil {
			result.Unseen = result.At.After(start) && result.At.After(reads[run.ID].Through)
		}
		response.Runs = append(response.Runs, model.DockRunSummary{
			Result: result,
			Run:    run,
			Agent: model.DockAgentIdentity{
				ID:        agentID,
				Name:      agentName,
				IconKey:   agent.IconKey,
				PresetKey: agent.PresetKey,
			},
			AttentionKind:  attentionKind,
			LastActivityAt: run.UpdatedAt,
		})
	}
	return response, nil
}

func isPassiveDockPause(run model.AgentRun) bool {
	return run.Status == model.AgentRunStatusPaused &&
		(run.PauseReason == "" || run.PauseReason == model.AgentRunPauseReasonNone) &&
		run.ApprovalState != "pending" && !isDockAttentionStage(run.ExecutionStage)
}

func dockRunState(run model.AgentRun) (string, string) {
	if isPassiveDockPause(run) {
		return run.Status, model.AgentRunPauseReasonNone
	}
	return model.NormalizeAgentRunStatus(run.Status, run.PauseReason, run.ApprovalState, run.ExecutionStage)
}

func (s *AgentService) normalizeDockRunCollection(runs []model.AgentRun) []model.AgentRun {
	// The general run projection treats an unspecified pause as a request for
	// input. In the dock, only an explicit request should raise attention.
	passivePauses := make(map[string]struct{})
	for _, run := range runs {
		if isPassiveDockPause(run) {
			passivePauses[run.ID] = struct{}{}
		}
	}
	normalized := s.normalizeRunCollection(runs)
	for i := range normalized {
		if _, passive := passivePauses[normalized[i].ID]; passive {
			normalized[i].PauseReason = model.AgentRunPauseReasonNone
		}
	}
	return normalized
}

// GetDockRunForActor returns a non-chat run only when it belongs to the actor.
func (s *AgentService) GetDockRunForActor(ctx context.Context, workspaceID, actorID, runID string) (*model.AgentRun, error) {
	if strings.TrimSpace(workspaceID) == "" || strings.TrimSpace(actorID) == "" || strings.TrimSpace(runID) == "" {
		return nil, ErrDockRunNotFound
	}
	run, err := s.runRepo.GetByID(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	if run == nil || run.TriggeredByUserID == nil || strings.TrimSpace(*run.TriggeredByUserID) != strings.TrimSpace(actorID) || run.DockChatID != nil {
		return nil, ErrDockRunNotFound
	}
	run.Status, run.PauseReason = dockRunState(*run)
	return run, nil
}

func dockRunAttentionKind(run model.AgentRun) string {
	if run.Status != model.AgentRunStatusPaused {
		return ""
	}
	switch run.PauseReason {
	case model.AgentRunPauseReasonHumanInput:
		return "input"
	case model.AgentRunPauseReasonHumanApproval:
		return "approval"
	case model.AgentRunPauseReasonAuthentication:
		return "authentication"
	default:
		return ""
	}
}

func isDockAttentionStage(stage *string) bool {
	switch strings.TrimSpace(derefString(stage)) {
	case "awaiting_approval", "awaiting_input", "awaiting_auth":
		return true
	default:
		return false
	}
}

// GetAgentRun returns a single run.
func (s *AgentService) GetAgentRun(ctx context.Context, workspaceID, runID string) (*model.AgentRun, error) {
	run, err := s.runRepo.GetByID(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	if run == nil {
		return nil, fmt.Errorf("agent run not found")
	}
	if err := requireSupportPreviewReader(ctx, run); err != nil {
		return nil, err
	}

	if updated := s.reconcileStuckRun(ctx, run); updated != nil {
		run = updated
	}
	model.NormalizeAgentRunPauseState(run)
	single := []model.AgentRun{*run}
	s.enrichRunTargets(ctx, workspaceID, single)
	run.TargetInfo = single[0].TargetInfo
	run.MCPAttribution = single[0].MCPAttribution
	return run, nil
}

// ListRunArtifacts returns artifacts for a run.
func (s *AgentService) ListRunArtifacts(ctx context.Context, workspaceID, runID string) ([]model.AgentRunArtifact, error) {
	if workspaceID == "" {
		return nil, fmt.Errorf("workspace_id is required")
	}
	if err := s.requireSupportPreviewReader(ctx, workspaceID, runID); err != nil {
		return nil, err
	}

	artifacts, err := s.artifactRepo.ListByRun(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	// Object keys are storage internals. User-facing callers receive the
	// artifact id and resolve private content through the authorized endpoint.
	for i := range artifacts {
		artifacts[i].ObjectKey = nil
	}
	return artifacts, nil
}

// ListRunMessages returns persisted conversation history for a run.
func (s *AgentService) ListRunMessages(ctx context.Context, workspaceID, runID string) ([]model.AgentRunMessage, error) {
	if workspaceID == "" {
		return nil, fmt.Errorf("workspace_id is required")
	}
	if s.runMessageRepo == nil {
		return []model.AgentRunMessage{}, nil
	}
	run, err := s.GetAgentRun(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	if run == nil {
		return nil, fmt.Errorf("agent run not found")
	}
	return s.runMessageRepo.ListByRun(ctx, workspaceID, runID)
}

// ListTargetRuns returns runs for a specific target object.
func (s *AgentService) ListTargetRuns(ctx context.Context, workspaceID, targetType, targetID string) ([]model.AgentRun, error) {
	if workspaceID == "" {
		return nil, fmt.Errorf("workspace_id is required")
	}
	if strings.TrimSpace(targetType) == "" || strings.TrimSpace(targetID) == "" {
		return nil, fmt.Errorf("target_type and target_id are required")
	}
	runs, err := s.runRepo.ListByTarget(ctx, workspaceID, targetType, targetID)
	if err != nil {
		return nil, err
	}
	normalized := s.normalizeRunCollection(s.reconcileStuckRuns(ctx, runs))
	s.enrichRunTargets(ctx, workspaceID, normalized)
	return normalized, nil
}

// RunAgent creates a new task-targeted agent run and starts its Temporal workflow.
func (s *AgentService) RunAgent(ctx context.Context, workspaceID, taskID, actorID string) (*model.AgentRun, error) {
	return s.RunTaskAgent(ctx, workspaceID, taskID, actorID, model.StartAgentRunRequest{})
}

// RunTaskAgent starts a task-targeted agent run for an explicit agent.
func (s *AgentService) RunTaskAgent(ctx context.Context, workspaceID, taskID, actorID string, req model.StartAgentRunRequest) (*model.AgentRun, error) {
	task, err := s.taskRepo.GetRawByID(ctx, taskID)
	if err != nil {
		return nil, fmt.Errorf("get task: %w", err)
	}
	if task == nil || task.WorkspaceID != workspaceID {
		return nil, fmt.Errorf("task not found")
	}

	agentID := strings.TrimSpace(req.AgentID)
	if agentID == "" {
		return nil, fmt.Errorf("agent_id is required")
	}

	req.AgentID = agentID
	return s.StartTargetRun(ctx, workspaceID, "task", task.ID, req, actorID)
}

// RunEpicAgent starts a direct planner run for an epic.
func (s *AgentService) RunEpicAgent(ctx context.Context, workspaceID, epicID, actorID string, req model.StartAgentRunRequest) (*model.AgentRun, error) {
	epicWithStats, err := s.epicRepo.GetByID(ctx, epicID)
	if err != nil {
		return nil, fmt.Errorf("get epic: %w", err)
	}
	if epicWithStats == nil || epicWithStats.Epic.WorkspaceID != workspaceID {
		return nil, fmt.Errorf("epic not found")
	}
	epic := &epicWithStats.Epic

	agentID := strings.TrimSpace(req.AgentID)
	if agentID == "" {
		systemPlanner, err := s.ensureSystemProductPlannerAgent(ctx, workspaceID, actorID)
		if err != nil {
			return nil, err
		}
		agentID = systemPlanner.ID
	}

	agent, err := s.requireRunnableAgent(ctx, workspaceID, agentID, "epic")
	if err != nil {
		if strings.TrimSpace(req.AgentID) == "" {
			systemPlanner, ensureErr := s.ensureSystemProductPlannerAgent(ctx, workspaceID, actorID)
			if ensureErr == nil && systemPlanner != nil && systemPlanner.ID != agentID {
				agent, err = s.requireRunnableAgent(ctx, workspaceID, systemPlanner.ID, "epic")
				if err == nil {
					agentID = systemPlanner.ID
				}
			}
		}
		if err != nil {
			return nil, err
		}
	}
	if agent.IsSystem && normalizePresetKey(agent.PresetKey) == model.AgentPresetEpicPlanner {
		refreshedPlanner, err := s.ensureSystemProductPlannerAgent(ctx, workspaceID, actorID)
		if err != nil {
			return nil, err
		}
		if refreshedPlanner != nil {
			agentID = refreshedPlanner.ID
		}
	}

	req.AgentID = agentID
	run, err := s.StartTargetRun(ctx, workspaceID, "epic", epic.ID, req, actorID)
	if err != nil {
		return nil, err
	}

	epic.LastPlanningRunID = &run.ID
	if err := s.epicRepo.Update(ctx, epic); err != nil {
		return nil, err
	}
	return run, nil
}

// StartTargetRun starts a direct agent run for a supported target type.
func (s *AgentService) StartTargetRun(ctx context.Context, workspaceID, targetType, targetID string, req model.StartAgentRunRequest, actorID string) (*model.AgentRun, error) {
	return s.startTargetRun(ctx, workspaceID, targetType, targetID, req, strPtr(actorID), manualRunTriggerContext(), nil, nil)
}

func targetCompletionRequiredTools(targetType string) []string {
	switch strings.TrimSpace(targetType) {
	case "support_coverage_gap":
		return []string{agentcontract.ToolCompleteSupportCoverageGap}
	default:
		return nil
	}
}

// runAllowedToolsForTargetContract applies target-owned completion
// requirements without expanding the selected agent's saved authorization.
// An empty requested set means the run inherits the full agent tool set.
func runAllowedToolsForTargetContract(agent *model.Agent, targetType string, requested []string) ([]string, error) {
	required := targetCompletionRequiredTools(targetType)
	tools := agentcontract.NormalizeToolNames(requested)
	if len(required) == 0 {
		return tools, nil
	}
	if agent == nil {
		return nil, fmt.Errorf("agent is required for target %q", strings.TrimSpace(targetType))
	}

	agentAllowed := make(map[string]struct{})
	for _, toolName := range agentcontract.NormalizeToolNames(parseJSONStringSlice(agent.AllowedTools)) {
		agentAllowed[toolName] = struct{}{}
	}
	requestedSet := make(map[string]struct{}, len(tools))
	for _, toolName := range tools {
		requestedSet[toolName] = struct{}{}
	}
	for _, toolName := range required {
		if _, ok := agentAllowed[toolName]; !ok {
			return nil, fmt.Errorf("agent %q must allow tool %q to run target %q", strings.TrimSpace(agent.Name), toolName, strings.TrimSpace(targetType))
		}
		if len(tools) > 0 {
			if _, ok := requestedSet[toolName]; !ok {
				tools = append(tools, toolName)
				requestedSet[toolName] = struct{}{}
			}
		}
	}
	return tools, nil
}

func supportCoverageGapRunContext(detail *model.SupportCoverageGapDetail, extra *string) string {
	sections := make([]string, 0, 5)
	if trimmed := strings.TrimSpace(derefString(extra)); trimmed != "" {
		sections = append(sections, "Operator notes:\n"+trimmed)
	}
	if detail == nil {
		return strings.TrimSpace(strings.Join(sections, "\n\n"))
	}

	var b strings.Builder
	b.WriteString("Support coverage gap context:\n")
	writeRunFact := func(label, value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		b.WriteString(fmt.Sprintf("- %s=%s\n", label, value))
	}
	writeRunFact("gap_id", detail.ID)
	writeRunFact("title", detail.Title)
	writeRunFact("topic", firstNonEmptyCoverageContext(detail.TopicTitle, detail.IssueKey))
	writeRunFact("gap_kind", detail.GapKind)
	writeRunFact("gap_category", detail.GapCategory)
	writeRunFact("v1_gap_type", detail.V1GapType)
	writeRunFact("recommended_action", supportCoverageGapAgentAction(detail))
	writeRunFact("failure_mode", detail.FailureMode)
	writeRunFact("source_signal", detail.SourceSignal)
	writeRunFact("status", detail.Status)
	b.WriteString(fmt.Sprintf("- confidence=%.2f\n", detail.Confidence))
	b.WriteString(fmt.Sprintf("- evidence_count=%d\n", detail.EvidenceCount))
	if detail.AnalysisExplanation != nil {
		b.WriteString("\nAnalysis explanation:\n")
		writeRunFact("customer_need", detail.AnalysisExplanation.CustomerNeed)
		writeRunFact("ai_failure", detail.AnalysisExplanation.AIFailure)
		writeRunFact("human_resolution", detail.AnalysisExplanation.HumanResolution)
		writeRunFact("decision_reason", detail.AnalysisExplanation.DecisionReason)
	}
	if len(detail.RelatedArticles) > 0 {
		b.WriteString("\nRelated docs:\n")
		for i, article := range detail.RelatedArticles {
			if i >= 8 {
				break
			}
			title := firstNonEmptyCoverageContext(article.ArticleTitle, "Untitled article")
			b.WriteString(fmt.Sprintf("- document_id=%s title=%q\n", article.DocumentID, title))
		}
	}
	if len(detail.Recommendations) > 0 {
		b.WriteString("\nRecommendations:\n")
		for i, rec := range detail.Recommendations {
			if i >= 6 {
				break
			}
			b.WriteString(fmt.Sprintf("- type=%s priority=%s target_type=%s target_id=%s title=%q\n",
				strings.TrimSpace(rec.RecommendationType),
				strings.TrimSpace(rec.Priority),
				strings.TrimSpace(rec.TargetType),
				strings.TrimSpace(derefString(rec.TargetID)),
				strings.TrimSpace(rec.TargetTitle),
			))
			if change := strings.TrimSpace(rec.SuggestedChange); change != "" {
				b.WriteString("  suggested_change: " + truncateRunContextText(change, 700) + "\n")
			}
			if notes := strings.TrimSpace(rec.ImplementationNotes); notes != "" {
				b.WriteString("  implementation_notes: " + truncateRunContextText(notes, 500) + "\n")
			}
			if rationale := strings.TrimSpace(rec.Rationale); rationale != "" {
				b.WriteString("  rationale: " + truncateRunContextText(rationale, 500) + "\n")
			}
		}
	}
	if len(detail.Evidence) > 0 {
		b.WriteString("\nEvidence excerpts:\n")
		for i, ev := range detail.Evidence {
			if i >= 10 {
				break
			}
			b.WriteString(fmt.Sprintf("- evidence_type=%s source_signal=%s sender=%s conversation_id=%s document_id=%s\n",
				strings.TrimSpace(ev.EvidenceType),
				strings.TrimSpace(ev.SourceSignal),
				strings.TrimSpace(ev.SenderRole),
				strings.TrimSpace(derefString(ev.ConversationID)),
				strings.TrimSpace(derefString(ev.DocumentID)),
			))
			if excerpt := strings.TrimSpace(ev.Excerpt); excerpt != "" {
				b.WriteString("  excerpt: " + truncateRunContextText(excerpt, 700) + "\n")
			}
		}
	}
	sections = append(sections, strings.TrimSpace(b.String()))
	sections = append(sections, supportCoverageGapAgentInstructions(detail))
	return strings.TrimSpace(strings.Join(sections, "\n\n"))
}

func supportCoverageGapAgentAction(detail *model.SupportCoverageGapDetail) string {
	if detail == nil {
		return "investigate_documentation_gap"
	}
	if primary := primarySupportCoverageRecommendationType(detail); primary != "" {
		switch primary {
		case model.SupportCoverageFixCreateArticle, model.SupportCoverageFixCreateWebsitePage:
			return "write_new_doc_or_route_to_better_docs_surface"
		case model.SupportCoverageFixUpdateArticle, model.SupportCoverageFixUpdateWebsitePage:
			return "improve_existing_doc_and_avoid_duplicate_docs"
		case model.SupportCoverageFixAddData:
			return "identify_missing_data_and_prepare_docs_or_data_handoff"
		case model.SupportCoverageFixAddAction:
			return "identify_missing_action_and_prepare_docs_or_product_handoff"
		case model.SupportCoverageFixDefinePolicy:
			return "write_or_update_policy_docs"
		case model.SupportCoverageFixImproveWorkflow:
			return "update_internal_workflow_docs_or_handoff_process_gap"
		case model.SupportCoverageFixNoFix:
			return "summarize_no_documentation_fix_and_request_human_decision"
		}
	}
	switch strings.TrimSpace(detail.V1GapType) {
	case model.SupportCoverageV1GapMissingArticle:
		return "write_new_doc_or_route_to_better_docs_surface"
	case model.SupportCoverageV1GapWeakArticle:
		return "improve_existing_doc_and_avoid_duplicate_docs"
	case model.SupportCoverageV1GapOutdatedOrConflictingArticle:
		return "reconcile_outdated_or_conflicting_docs"
	case model.SupportCoverageV1GapNeedsReview:
		return "investigate_and_request_clarification_before_drafting"
	default:
		return "investigate_documentation_gap"
	}
}

func skillRefsFromKeys(keys []string) model.AgentSkillRefs {
	refs := make(model.AgentSkillRefs, 0, len(keys))
	for _, key := range keys {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		refs = append(refs, model.AgentSkillRef{Key: key})
	}
	return refs.Normalize()
}

func runtimeSkillKeysForPreset(preset model.AgentPresetDefinition) []string {
	keys := make([]string, 0, len(preset.InstructionSkills)+len(preset.AvailableSkills))
	keys = append(keys, preset.InstructionSkills...)
	keys = append(keys, preset.AvailableSkills...)
	return keys
}

func supportCoverageGapAgentInstructions(detail *model.SupportCoverageGapDetail) string {
	action := supportCoverageGapAgentAction(detail)
	return strings.Join([]string{
		"Documentation Agent routing instructions:",
		"- Treat this support coverage gap as an operations inbox item, not a generic writing prompt.",
		"- First decide whether the fix belongs in public help docs, API docs, internal docs, multiple surfaces, or outside documentation.",
		"- Use recommended_action=" + action + " as the starting strategy, then verify it against evidence and related docs.",
		"- Search the current workspace documentation before deciding the disposition, even when the gap has no linked article.",
		"- Inspect a repository only when product or feature implementation is a relevant source of truth. If repositories are available, search the relevant source and read matching implementation or tests; a successful search with no relevant match is valid evidence for feature_not_found.",
		"- Repository inspection is not required for policy, process, data, or other gaps whose authoritative source is elsewhere. Record source_status=not_applicable and explain the source used.",
		"- If a relevant repository or other required source is unavailable, do not invent behavior. Use blocked/source_unavailable or create review-ready documentation that clearly records the verification gap.",
		"- If this is a data, action, policy, or workflow gap, only create docs when documentation is part of the fix; otherwise prepare a concise handoff that names the owner, missing capability, and customer impact.",
		"- Prefer improving linked docs for weak or conflicting gaps; avoid creating duplicate articles.",
		"- For missing docs, write the right document type and place it in the appropriate collection or propose where it belongs.",
		"- For needs_review gaps, summarize the ambiguity and ask for clarification or create a review checkpoint before drafting.",
		"- Finish every run by calling complete_support_coverage_gap with the disposition: review_ready for a durable draft or proposal, routed for a completed non-doc investigation, or blocked when required source access is unavailable. Use resolved only for a verified fix outside an Ask Agent delegation.",
	}, "\n")
}

func primarySupportCoverageRecommendationType(detail *model.SupportCoverageGapDetail) string {
	for _, rec := range detail.Recommendations {
		if strings.TrimSpace(rec.Priority) == model.SupportCoverageRecommendationPriorityPrimary {
			return strings.TrimSpace(rec.RecommendationType)
		}
	}
	if len(detail.Recommendations) > 0 {
		return strings.TrimSpace(detail.Recommendations[0].RecommendationType)
	}
	return ""
}

func firstNonEmptyCoverageContext(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func truncateRunContextText(value string, limit int) string {
	value = strings.TrimSpace(value)
	if limit <= 0 || len(value) <= limit {
		return value
	}
	return strings.TrimSpace(value[:limit]) + "..."
}

type startTargetRunOptions struct {
	local *localRunPreparation

	allowActiveParentRun bool
	// dockChatID marks the run as the backing run of a dock chat. Dock chat
	// runs are keyed by their chat, not their target, so the per-target
	// active-run guard does not apply to them.
	executionEnabled    bool
	dockChatID          *string
	clientMessageID     string
	repositoryID        *string
	trustedUserMessages []string
	afterPersist        func(*model.AgentRun) error
}

func (s *AgentService) startTargetRun(ctx context.Context, workspaceID, targetType, targetID string, req model.StartAgentRunRequest, actorID *string, trigger *model.AgentRunTriggerContext, event *model.AgentRunEventContext, parentRunID *string) (*model.AgentRun, error) {
	return s.startTargetRunWithOptions(ctx, workspaceID, targetType, targetID, req, actorID, trigger, event, parentRunID, startTargetRunOptions{})
}

func (s *AgentService) startTargetRunWithOptions(ctx context.Context, workspaceID, targetType, targetID string, req model.StartAgentRunRequest, actorID *string, trigger *model.AgentRunTriggerContext, event *model.AgentRunEventContext, parentRunID *string, opts startTargetRunOptions) (*model.AgentRun, error) {
	if err := validateAgentRunDeliveryMode(req.DeliveryMode); err != nil {
		return nil, err
	}
	agentID := strings.TrimSpace(req.AgentID)
	if agentID == "" {
		return nil, fmt.Errorf("agent_id is required")
	}
	if strings.TrimSpace(targetType) == "doc" {
		targetType = "document"
	}
	workspaceContext, err := s.workspaceContextForRun(ctx, workspaceID)
	if err != nil {
		return nil, err
	}

	switch targetType {
	case "task":
		task, err := s.taskRepo.GetRawByID(ctx, targetID)
		if err != nil {
			return nil, fmt.Errorf("get task: %w", err)
		}
		if task == nil || task.WorkspaceID != workspaceID {
			return nil, agentRunPreconditionError(ErrAgentRunTargetNotFound, "task not found")
		}

		agent, err := s.requireRunnableAgent(ctx, workspaceID, agentID, "task")
		if err != nil {
			return nil, err
		}
		if err := validateAgentTeamScope(agent, "task", task.TeamID); err != nil {
			return nil, err
		}
		resolved := agentcontract.ResolveAgentProfile(agent, resolveInvocationMode(agent))

		var delivery *model.TaskDeliveryTarget
		if s.gitService != nil && opts.local == nil {
			delivery, err = s.gitService.ResolveTaskDeliveryTargetForRun(ctx, workspaceID, task.ID, resolved.RequiresRepo)
			if err != nil {
				return nil, err
			}
		}

		if err := validateRunAllowedTools(req.AllowedTools, agent); err != nil {
			return nil, err
		}
		additionalContext := req.AdditionalContext
		if s.delegatesRunToAgentRuntime(agent, "task") || opts.local != nil {
			// Delegated runs receive no execution-time instruction assembly
			// (the Temporal path builds task context inside the workflow), so
			// stamp the equivalent launch context into additional_context.
			if launchContext := s.buildDelegatedTaskLaunchContext(ctx, task, delivery, req); launchContext != "" {
				additionalContext = &launchContext
			}
		}
		payload, err := buildAgentRunInputPayload("task", task.ID, trigger, event, req.Output, additionalContext, req.AllowedTools, workspaceContext)
		if err != nil {
			return nil, fmt.Errorf("build task run input: %w", err)
		}
		payload, err = withAgentRunPlanningStage(payload, planningStageForDelegatedRun(agent, task, nil))
		if err != nil {
			return nil, fmt.Errorf("build task planning stage: %w", err)
		}

		run, err := s.createRun(ctx, createRunParams{
			local:                opts.local,
			deliveryMode:         req.DeliveryMode,
			aiProfileID:          req.AIProfileID,
			modelConnectionID:    req.ModelConnectionID,
			modelName:            req.ModelName,
			workspaceID:          workspaceID,
			agent:                agent,
			targetType:           "task",
			targetID:             task.ID,
			parentRunID:          parentRunID,
			taskID:               &task.ID,
			actorID:              actorID,
			input:                payload,
			trigger:              trigger,
			delivery:             delivery,
			baseBranch:           req.BaseBranch,
			workingBranch:        req.WorkingBranch,
			invocationMode:       resolveInvocationMode(agent),
			allowActiveParentRun: opts.allowActiveParentRun,
		})
		if err != nil {
			return nil, err
		}
		if s.activitySvc != nil {
			_ = s.activitySvc.Log(ctx, workspaceID, "task", task.ID, actorID, "updated", strPtr("agent_run"), nil, strPtr("started"), agentRunActivityMetadata(agent, run, "started"))
		}
		s.publishRunEvent(run, derefString(actorID))
		return run, nil

	case "epic":
		epicWithStats, err := s.epicRepo.GetByID(ctx, targetID)
		if err != nil {
			return nil, fmt.Errorf("get epic: %w", err)
		}
		if epicWithStats == nil || epicWithStats.Epic.WorkspaceID != workspaceID {
			return nil, agentRunPreconditionError(ErrAgentRunTargetNotFound, "epic not found")
		}
		epic := &epicWithStats.Epic

		agent, err := s.requireRunnableAgent(ctx, workspaceID, agentID, "epic")
		if err != nil {
			return nil, err
		}
		if err := validateAgentTeamScope(agent, "epic", epic.TeamID); err != nil {
			return nil, err
		}
		if err := validateRunAllowedTools(req.AllowedTools, agent); err != nil {
			return nil, err
		}
		additionalContext := req.AdditionalContext
		if s.delegatesRunToAgentRuntime(agent, "epic") {
			if launchContext := s.buildDelegatedEpicLaunchContext(ctx, epic, req.AdditionalContext); launchContext != "" {
				additionalContext = &launchContext
			}
		}
		payload, err := buildAgentRunInputPayload("epic", epic.ID, trigger, event, req.Output, additionalContext, req.AllowedTools, workspaceContext)
		if err != nil {
			return nil, fmt.Errorf("build epic run input: %w", err)
		}
		payload, err = withAgentRunPlanningStage(payload, planningStageForDelegatedRun(agent, nil, epic))
		if err != nil {
			return nil, fmt.Errorf("build epic planning stage: %w", err)
		}

		run, err := s.createRun(ctx, createRunParams{
			local:                opts.local,
			deliveryMode:         req.DeliveryMode,
			aiProfileID:          req.AIProfileID,
			modelConnectionID:    req.ModelConnectionID,
			modelName:            req.ModelName,
			workspaceID:          workspaceID,
			agent:                agent,
			targetType:           "epic",
			targetID:             epic.ID,
			parentRunID:          parentRunID,
			allowActiveParentRun: opts.allowActiveParentRun,
			actorID:              actorID,
			input:                payload,
			trigger:              trigger,
			baseBranch:           req.BaseBranch,
			workingBranch:        req.WorkingBranch,
			invocationMode:       resolveInvocationMode(agent),
		})
		if err != nil {
			return nil, err
		}

		if s.activitySvc != nil {
			_ = s.activitySvc.Log(ctx, workspaceID, "epic", epic.ID, actorID, "updated", strPtr("agent_run"), nil, strPtr("started"), agentRunActivityMetadata(agent, run, "started"))
		}
		s.publishRunEvent(run, derefString(actorID))
		return run, nil

	case "sprint":
		if s.sprintService == nil {
			return nil, fmt.Errorf("sprint service is not configured")
		}
		sprint, err := s.sprintService.GetByID(ctx, targetID)
		if err != nil || sprint == nil || sprint.Sprint.WorkspaceID != workspaceID {
			return nil, fmt.Errorf("sprint not found")
		}

		agent, err := s.requireRunnableAgent(ctx, workspaceID, agentID, "sprint")
		if err != nil {
			return nil, err
		}
		if err := validateAgentTeamScope(agent, "sprint", sprint.Sprint.TeamID); err != nil {
			return nil, err
		}
		if err := validateRunAllowedTools(req.AllowedTools, agent); err != nil {
			return nil, err
		}
		payload, err := buildAgentRunInputPayload("sprint", sprint.Sprint.ID, trigger, event, req.Output, req.AdditionalContext, req.AllowedTools, workspaceContext)
		if err != nil {
			return nil, fmt.Errorf("build sprint run input: %w", err)
		}

		run, err := s.createRun(ctx, createRunParams{
			local:                opts.local,
			deliveryMode:         req.DeliveryMode,
			aiProfileID:          req.AIProfileID,
			modelConnectionID:    req.ModelConnectionID,
			modelName:            req.ModelName,
			workspaceID:          workspaceID,
			agent:                agent,
			targetType:           "sprint",
			targetID:             sprint.Sprint.ID,
			parentRunID:          parentRunID,
			allowActiveParentRun: opts.allowActiveParentRun,
			actorID:              actorID,
			input:                payload,
			trigger:              trigger,
			invocationMode:       resolveInvocationMode(agent),
		})
		if err != nil {
			return nil, err
		}

		if s.activitySvc != nil {
			if err := s.activitySvc.Log(ctx, workspaceID, "sprint", sprint.Sprint.ID, actorID, "updated", strPtr("agent_run"), nil, strPtr("started"), agentRunActivityMetadata(agent, run, "started")); err != nil {
				slog.ErrorContext(ctx, "log sprint agent run activity", "error", err, "workspace_id", workspaceID, "sprint_id", sprint.Sprint.ID, "run_id", run.ID)
			}
		}
		s.publishRunEvent(run, derefString(actorID))
		return run, nil

	case "objective":
		if s.objectiveService == nil {
			return nil, fmt.Errorf("objective service is not configured")
		}
		objective, err := s.objectiveService.GetByID(ctx, targetID, workspaceID)
		if err != nil || objective == nil {
			return nil, fmt.Errorf("objective not found")
		}
		agent, err := s.requireRunnableAgent(ctx, workspaceID, agentID, "objective")
		if err != nil {
			return nil, err
		}
		if err := validateAgentTeamScopes(agent, "objective", objective.Teams); err != nil {
			return nil, err
		}
		if err := validateRunAllowedTools(req.AllowedTools, agent); err != nil {
			return nil, err
		}
		payload, err := buildAgentRunInputPayload("objective", objective.Objective.ID, trigger, event, req.Output, req.AdditionalContext, req.AllowedTools, workspaceContext)
		if err != nil {
			return nil, fmt.Errorf("build objective run input: %w", err)
		}
		run, err := s.createRun(ctx, createRunParams{
			local:             opts.local,
			deliveryMode:      req.DeliveryMode,
			aiProfileID:       req.AIProfileID,
			modelConnectionID: req.ModelConnectionID,
			modelName:         req.ModelName,
			workspaceID:       workspaceID, agent: agent, targetType: "objective", targetID: objective.Objective.ID,
			parentRunID: parentRunID, allowActiveParentRun: opts.allowActiveParentRun, actorID: actorID,
			input: payload, trigger: trigger, invocationMode: resolveInvocationMode(agent),
		})
		if err != nil {
			return nil, err
		}
		if s.activitySvc != nil {
			if err := s.activitySvc.Log(ctx, workspaceID, "objective", objective.Objective.ID, actorID, "updated", strPtr("agent_run"), nil, strPtr("started"), agentRunActivityMetadata(agent, run, "started")); err != nil {
				slog.ErrorContext(ctx, "log objective agent run activity", "error", err, "workspace_id", workspaceID, "objective_id", objective.Objective.ID, "run_id", run.ID)
			}
		}
		s.publishRunEvent(run, derefString(actorID))
		return run, nil

	case "repository":
		if s.gitService == nil {
			return nil, fmt.Errorf("git service not configured")
		}
		repo, err := s.gitService.GetRepositoryByID(ctx, workspaceID, targetID)
		if err != nil {
			return nil, fmt.Errorf("get repository: %w", err)
		}
		if repo == nil {
			return nil, fmt.Errorf("repository not found")
		}
		if repo.Archived || !repo.Selected {
			return nil, fmt.Errorf("repository is not available for agent runs")
		}

		agent, err := s.requireRunnableAgent(ctx, workspaceID, agentID, "repository")
		if err != nil {
			return nil, err
		}
		if err := validateRunAllowedTools(req.AllowedTools, agent); err != nil {
			return nil, err
		}
		payload, err := buildAgentRunInputPayload("repository", repo.ID, trigger, event, req.Output, req.AdditionalContext, req.AllowedTools, workspaceContext)
		if err != nil {
			return nil, fmt.Errorf("build repository run input: %w", err)
		}

		repoID := repo.ID
		repoFullName := strings.TrimSpace(repo.FullName)
		baseBranch := strings.TrimSpace(derefString(req.BaseBranch))
		if baseBranch == "" {
			baseBranch = strings.TrimSpace(repo.DefaultBranch)
		}
		if baseBranch == "" {
			baseBranch = "main"
		}
		workingBranch := strings.TrimSpace(derefString(req.WorkingBranch))

		run, err := s.createRun(ctx, createRunParams{
			local:                opts.local,
			deliveryMode:         req.DeliveryMode,
			aiProfileID:          req.AIProfileID,
			modelConnectionID:    req.ModelConnectionID,
			modelName:            req.ModelName,
			workspaceID:          workspaceID,
			agent:                agent,
			targetType:           "repository",
			targetID:             repo.ID,
			parentRunID:          parentRunID,
			allowActiveParentRun: opts.allowActiveParentRun,
			actorID:              actorID,
			input:                payload,
			trigger:              trigger,
			repositoryID:         &repoID,
			repoFullName:         strPtr(repoFullName),
			baseBranch:           strPtr(baseBranch),
			workingBranch:        nilIfEmpty(workingBranch),
			invocationMode:       resolveInvocationMode(agent),
		})
		if err != nil {
			return nil, err
		}

		if s.activitySvc != nil {
			_ = s.activitySvc.Log(ctx, workspaceID, "git_repository", repo.ID, actorID, "updated", strPtr("agent_run"), nil, strPtr("started"), agentRunActivityMetadata(agent, run, "started"))
		}
		s.publishRunEvent(run, derefString(actorID))
		return run, nil

	case "support_conversation":
		conversation, err := s.conversationRepo.GetByID(ctx, workspaceID, targetID, "", model.RoleOwner)
		if err != nil {
			return nil, fmt.Errorf("get conversation: %w", err)
		}
		if conversation == nil {
			return nil, fmt.Errorf("conversation not found")
		}

		agent, err := s.requireRunnableAgent(ctx, workspaceID, agentID, "support_conversation")
		if err != nil {
			return nil, err
		}
		if err := validateRunAllowedTools(req.AllowedTools, agent); err != nil {
			return nil, err
		}
		input, err := buildAgentRunInputPayload("support_conversation", conversation.ID, trigger, event, req.Output, req.AdditionalContext, req.AllowedTools, workspaceContext)
		if err != nil {
			return nil, fmt.Errorf("build conversation run input: %w", err)
		}

		run, err := s.createRun(ctx, createRunParams{
			local:             opts.local,
			deliveryMode:      req.DeliveryMode,
			aiProfileID:       req.AIProfileID,
			modelConnectionID: req.ModelConnectionID,
			modelName:         req.ModelName,
			workspaceID:       workspaceID,
			agent:             agent,
			targetType:        "support_conversation",
			targetID:          conversation.ID,
			parentRunID:       parentRunID,
			conversationID:    &conversation.ID,
			actorID:           actorID,
			input:             input,
			trigger:           trigger,
			invocationMode:    resolveInvocationMode(agent),
		})
		if err != nil {
			return nil, err
		}

		if s.activitySvc != nil {
			_ = s.activitySvc.Log(ctx, workspaceID, "support_conversation", conversation.ID, actorID, "updated", strPtr("agent_run"), nil, strPtr("started"), agentRunActivityMetadata(agent, run, "started"))
		}
		s.publishRunEvent(run, derefString(actorID))
		return run, nil

	case "support_coverage_gap":
		if s.supportCoverageSvc == nil {
			return nil, fmt.Errorf("support coverage service not configured")
		}
		detail, err := s.supportCoverageSvc.GetGapDetail(ctx, workspaceID, targetID)
		if err != nil {
			return nil, fmt.Errorf("get support coverage gap: %w", err)
		}
		if detail == nil {
			return nil, fmt.Errorf("support coverage gap not found")
		}
		if detail.Status != model.SupportCoverageGapStatusOpen {
			return nil, fmt.Errorf("reopen the coverage gap before starting new assistant work")
		}

		agent, err := s.requireRunnableAgent(ctx, workspaceID, agentID, "support_coverage_gap")
		if err != nil {
			return nil, err
		}
		coverageAllowedTools, err := runAllowedToolsForTargetContract(agent, "support_coverage_gap", req.AllowedTools)
		if err != nil {
			return nil, err
		}
		if err := validateRunAllowedTools(coverageAllowedTools, agent); err != nil {
			return nil, err
		}

		context := supportCoverageGapRunContext(detail, req.AdditionalContext)
		input, err := buildAgentRunInputPayload("support_coverage_gap", detail.ID, trigger, event, req.Output, &context, coverageAllowedTools, workspaceContext)
		if err != nil {
			return nil, fmt.Errorf("build support coverage gap run input: %w", err)
		}

		run, err := s.createRun(ctx, createRunParams{
			local:             opts.local,
			deliveryMode:      req.DeliveryMode,
			aiProfileID:       req.AIProfileID,
			modelConnectionID: req.ModelConnectionID,
			modelName:         req.ModelName,
			workspaceID:       workspaceID,
			agent:             agent,
			targetType:        "support_coverage_gap",
			targetID:          detail.ID,
			parentRunID:       parentRunID,
			actorID:           actorID,
			input:             input,
			trigger:           trigger,
			invocationMode:    resolveInvocationMode(agent),
		})
		if err != nil {
			return nil, err
		}

		if s.activitySvc != nil {
			_ = s.activitySvc.Log(ctx, workspaceID, "support_coverage_gap", detail.ID, actorID, "updated", strPtr("agent_run"), nil, strPtr("started"), agentRunActivityMetadata(agent, run, "started"))
		}
		s.publishRunEvent(run, derefString(actorID))
		return run, nil

	case "document":
		if s.docsDocumentRepo == nil {
			return nil, fmt.Errorf("docs document repository not configured")
		}
		doc, err := s.docsDocumentRepo.GetByID(ctx, targetID)
		if err != nil {
			return nil, fmt.Errorf("get document: %w", err)
		}
		if doc == nil || doc.WorkspaceID != workspaceID {
			return nil, fmt.Errorf("document not found")
		}
		agent, err := s.requireRunnableAgent(ctx, workspaceID, agentID, "document")
		if err != nil {
			return nil, err
		}
		if err := validateRunAllowedTools(req.AllowedTools, agent); err != nil {
			return nil, err
		}
		input, err := buildAgentRunInputPayload("document", doc.ID, trigger, event, req.Output, req.AdditionalContext, req.AllowedTools, workspaceContext)
		if err != nil {
			return nil, fmt.Errorf("build document run input: %w", err)
		}
		run, err := s.createRun(ctx, createRunParams{
			local:                opts.local,
			deliveryMode:         req.DeliveryMode,
			aiProfileID:          req.AIProfileID,
			modelConnectionID:    req.ModelConnectionID,
			modelName:            req.ModelName,
			workspaceID:          workspaceID,
			agent:                agent,
			targetType:           "document",
			targetID:             doc.ID,
			parentRunID:          parentRunID,
			allowActiveParentRun: opts.allowActiveParentRun,
			actorID:              actorID,
			input:                input,
			trigger:              trigger,
			invocationMode:       resolveInvocationMode(agent),
		})
		if err != nil {
			return nil, err
		}
		s.publishRunEvent(run, derefString(actorID))
		return run, nil

	case "crm_contact":
		if s.crmContactRepo == nil {
			return nil, fmt.Errorf("crm contact repository not configured")
		}
		contact, err := s.crmContactRepo.GetByID(ctx, targetID)
		if err != nil {
			return nil, fmt.Errorf("get crm contact: %w", err)
		}
		if contact == nil || contact.WorkspaceID != workspaceID {
			return nil, fmt.Errorf("crm contact not found")
		}
		agent, err := s.requireRunnableAgent(ctx, workspaceID, agentID, "crm_contact")
		if err != nil {
			return nil, err
		}
		if err := validateRunAllowedTools(req.AllowedTools, agent); err != nil {
			return nil, err
		}
		input, err := buildAgentRunInputPayload("crm_contact", contact.ID, trigger, event, req.Output, req.AdditionalContext, req.AllowedTools, workspaceContext)
		if err != nil {
			return nil, fmt.Errorf("build crm contact run input: %w", err)
		}
		run, err := s.createRun(ctx, createRunParams{
			local:                opts.local,
			deliveryMode:         req.DeliveryMode,
			aiProfileID:          req.AIProfileID,
			modelConnectionID:    req.ModelConnectionID,
			modelName:            req.ModelName,
			workspaceID:          workspaceID,
			agent:                agent,
			targetType:           "crm_contact",
			targetID:             contact.ID,
			parentRunID:          parentRunID,
			allowActiveParentRun: opts.allowActiveParentRun,
			actorID:              actorID,
			input:                input,
			trigger:              trigger,
			invocationMode:       resolveInvocationMode(agent),
		})
		if err != nil {
			return nil, err
		}
		s.publishRunEvent(run, derefString(actorID))
		return run, nil

	case "crm_company":
		if s.crmCompanyRepo == nil {
			return nil, fmt.Errorf("crm company repository not configured")
		}
		company, err := s.crmCompanyRepo.GetByID(ctx, targetID)
		if err != nil {
			return nil, fmt.Errorf("get crm company: %w", err)
		}
		if company == nil || company.WorkspaceID != workspaceID {
			return nil, fmt.Errorf("crm company not found")
		}
		agent, err := s.requireRunnableAgent(ctx, workspaceID, agentID, "crm_company")
		if err != nil {
			return nil, err
		}
		if err := validateRunAllowedTools(req.AllowedTools, agent); err != nil {
			return nil, err
		}
		input, err := buildAgentRunInputPayload("crm_company", company.ID, trigger, event, req.Output, req.AdditionalContext, req.AllowedTools, workspaceContext)
		if err != nil {
			return nil, fmt.Errorf("build crm company run input: %w", err)
		}
		run, err := s.createRun(ctx, createRunParams{
			local:                opts.local,
			deliveryMode:         req.DeliveryMode,
			aiProfileID:          req.AIProfileID,
			modelConnectionID:    req.ModelConnectionID,
			modelName:            req.ModelName,
			workspaceID:          workspaceID,
			agent:                agent,
			targetType:           "crm_company",
			targetID:             company.ID,
			parentRunID:          parentRunID,
			allowActiveParentRun: opts.allowActiveParentRun,
			actorID:              actorID,
			input:                input,
			trigger:              trigger,
			invocationMode:       resolveInvocationMode(agent),
		})
		if err != nil {
			return nil, err
		}
		s.publishRunEvent(run, derefString(actorID))
		return run, nil

	case "crm_deal":
		if s.crmDealRepo == nil {
			return nil, fmt.Errorf("crm deal repository not configured")
		}
		deal, err := s.crmDealRepo.GetByID(ctx, targetID)
		if err != nil {
			return nil, fmt.Errorf("get crm deal: %w", err)
		}
		if deal == nil || deal.WorkspaceID != workspaceID {
			return nil, fmt.Errorf("crm deal not found")
		}
		agent, err := s.requireRunnableAgent(ctx, workspaceID, agentID, "crm_deal")
		if err != nil {
			return nil, err
		}
		if err := validateRunAllowedTools(req.AllowedTools, agent); err != nil {
			return nil, err
		}
		input, err := buildAgentRunInputPayload("crm_deal", deal.ID, trigger, event, req.Output, req.AdditionalContext, req.AllowedTools, workspaceContext)
		if err != nil {
			return nil, fmt.Errorf("build crm deal run input: %w", err)
		}
		run, err := s.createRun(ctx, createRunParams{
			local:                opts.local,
			deliveryMode:         req.DeliveryMode,
			aiProfileID:          req.AIProfileID,
			modelConnectionID:    req.ModelConnectionID,
			modelName:            req.ModelName,
			workspaceID:          workspaceID,
			agent:                agent,
			targetType:           "crm_deal",
			targetID:             deal.ID,
			parentRunID:          parentRunID,
			allowActiveParentRun: opts.allowActiveParentRun,
			actorID:              actorID,
			input:                input,
			trigger:              trigger,
			invocationMode:       resolveInvocationMode(agent),
		})
		if err != nil {
			return nil, err
		}
		s.publishRunEvent(run, derefString(actorID))
		return run, nil

	case "workspace":
		if strings.TrimSpace(targetID) != workspaceID {
			return nil, fmt.Errorf("workspace target must match workspace id")
		}

		agent, err := s.requireRunnableAgent(ctx, workspaceID, agentID, "workspace")
		if err != nil {
			return nil, err
		}
		switch {
		case agent.IsSystem && agent.EffectivePresetKey() == model.AgentPresetAskAgent && !opts.executionEnabled && isSlackDockTrigger(trigger, opts.dockChatID):
			err = validateAgentToolSubset(req.AllowedTools, slackRuntimeTools(), agent.Name)
		case opts.executionEnabled && opts.dockChatID != nil && agent.EffectivePresetKey() == model.AgentPresetAskAgent:
			err = validateRunAllowedTools(req.AllowedTools, withAskAgentDirectTools(agent))
		default:
			err = validateRunAllowedTools(req.AllowedTools, agent)
		}
		if err != nil {
			return nil, err
		}
		input, err := buildAgentRunInputPayload("workspace", workspaceID, trigger, event, req.Output, req.AdditionalContext, req.AllowedTools, workspaceContext)
		if err != nil {
			return nil, fmt.Errorf("build workspace run input: %w", err)
		}

		if opts.executionEnabled && opts.dockChatID != nil {
			var payload model.AgentRunInputPayload
			if err := json.Unmarshal(input, &payload); err != nil {
				return nil, err
			}
			payload.ExecutionEnabled = true
			payload.TrustedUserMessages = append([]string(nil), opts.trustedUserMessages...)
			input, err = json.Marshal(payload)
			if err != nil {
				return nil, err
			}
		}

		run, err := s.createRun(ctx, createRunParams{
			local:                opts.local,
			deliveryMode:         req.DeliveryMode,
			aiProfileID:          req.AIProfileID,
			modelConnectionID:    req.ModelConnectionID,
			modelName:            req.ModelName,
			workspaceID:          workspaceID,
			agent:                agent,
			targetType:           "workspace",
			targetID:             workspaceID,
			parentRunID:          parentRunID,
			allowActiveParentRun: opts.allowActiveParentRun,
			dockChatID:           opts.dockChatID,
			clientMessageID:      opts.clientMessageID,
			repositoryID:         opts.repositoryID,
			afterPersist:         opts.afterPersist,
			actorID:              actorID,
			input:                input,
			trigger:              trigger,
			invocationMode:       resolveInvocationMode(agent),
		})
		if err != nil {
			return nil, err
		}

		if s.activitySvc != nil {
			_ = s.activitySvc.Log(ctx, workspaceID, "workspace", workspaceID, actorID, "updated", strPtr("agent_run"), nil, strPtr("started"), agentRunActivityMetadata(agent, run, "started"))
		}
		s.publishRunEvent(run, derefString(actorID))
		return run, nil

	default:
		return nil, fmt.Errorf("unsupported target type %q", targetType)
	}
}

// RunConversationAgent creates a new conversation-targeted agent run and starts its Temporal workflow.
func (s *AgentService) RunConversationAgent(ctx context.Context, workspaceID, conversationID, actorID string) (*model.AgentRun, error) {
	return s.runConversationAgent(ctx, workspaceID, conversationID, &actorID)
}

// RunConversationAgentAuto starts a support conversation run without a user actor.
func (s *AgentService) RunConversationAgentAuto(ctx context.Context, workspaceID, conversationID string) (*model.AgentRun, error) {
	return s.runConversationAgent(ctx, workspaceID, conversationID, nil)
}

func (s *AgentService) runConversationAgent(ctx context.Context, workspaceID, conversationID string, actorID *string) (*model.AgentRun, error) {
	conversation, err := s.conversationRepo.GetByID(ctx, workspaceID, conversationID, "", model.RoleOwner)
	if err != nil {
		return nil, fmt.Errorf("get conversation: %w", err)
	}
	if conversation == nil {
		return nil, fmt.Errorf("conversation not found")
	}
	if strings.TrimSpace(conversation.PrimaryRecipientState) == model.SupportPrimaryRecipientStateUnconfirmed {
		return nil, fmt.Errorf("confirm the primary recipient before running AI on this conversation")
	}
	if conversation.AssignedAgentID == nil || *conversation.AssignedAgentID == "" {
		return nil, fmt.Errorf("no agent assigned to this conversation")
	}

	agent, err := s.requireRunnableAgent(ctx, workspaceID, *conversation.AssignedAgentID, "support_conversation")
	if err != nil {
		return nil, err
	}
	trigger := manualRunTriggerContext()
	if actorID == nil || strings.TrimSpace(*actorID) == "" {
		trigger = systemRunTriggerContext(supportAutoTriggerType)
	}
	workspaceContext, err := s.workspaceContextForRun(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	input, err := buildAgentRunInputPayload("support_conversation", conversationID, trigger, nil, nil, nil, nil, workspaceContext)
	if err != nil {
		return nil, fmt.Errorf("build conversation run input: %w", err)
	}

	run, err := s.createRun(ctx, createRunParams{
		workspaceID:    workspaceID,
		agent:          agent,
		targetType:     "support_conversation",
		targetID:       conversationID,
		conversationID: &conversationID,
		actorID:        actorID,
		input:          input,
		trigger:        trigger,
		invocationMode: resolveInvocationMode(agent),
	})
	if err != nil {
		return nil, err
	}

	if s.activitySvc != nil {
		_ = s.activitySvc.Log(ctx, workspaceID, "support_conversation", conversationID, actorID, "updated", strPtr("agent_run"), nil, strPtr("started"), agentRunActivityMetadata(agent, run, "started"))
	}
	s.publishRunEvent(run, derefString(actorID))

	return run, nil
}

// CancelRun cancels a queued, running, or approval-pending agent run.
func (s *AgentService) CancelRun(ctx context.Context, workspaceID, runID, actorID string) (*model.AgentRun, error) {
	// Read the persisted row directly. GetAgentRun performs stale-run
	// reconciliation, which can mark an unmapped queued row failed before we
	// get the chance to recover its runtime execution through host_run_id.
	run, err := s.runRepo.GetByID(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	if run == nil {
		return nil, fmt.Errorf("agent run not found")
	}
	if run.TargetType == supportPreviewTarget && actorID != derefString(run.TriggeredByUserID) {
		return nil, ErrSupportPreviewConversationNotFound
	}

	if !model.IsAgentRunActiveStatus(run.Status) {
		return nil, fmt.Errorf("only queued, running, or paused runs can be cancelled")
	}
	if model.IsLocalAgentRun(run) {
		return s.cancelLocalRun(ctx, run, actorID)
	}
	if s.agentRuntimeClient == nil {
		return nil, fmt.Errorf("agent runtime client is not configured")
	}
	runtimeRunID, mapped := agentRuntimeRunID(run)
	if !mapped {
		// Agent Runtime is the only executor. If Helpin did not persist the
		// returned runtime ID (for example, after a split-brain start), recover
		// through the host_run_id that was supplied when the run was started.
		runtimeRunID = strings.TrimSpace(run.ID)
	}
	runtimeRun, err := s.agentRuntimeClient.CancelRun(ctx, runtimeRunID)
	if err != nil {
		return nil, fmt.Errorf("cancel agent runtime run: %w", err)
	}
	now := time.Now()
	if event, ok := cancellationAcknowledgementEvent(runtimeRun, *run, now); ok && s.agentRuntimeProjection != nil {
		if err := s.agentRuntimeProjection.ApplyEvent(ctx, event); err == nil {
			if refreshed, err := s.runRepo.GetByID(ctx, workspaceID, run.ID); err == nil && refreshed != nil {
				run = refreshed
			}
			_ = s.markAgentIdle(ctx, workspaceID, run.AgentID)
			s.logTargetAgentRunActivity(ctx, run, actorID, "cancelled", nil)
			s.publishRunEvent(run, actorID)
			return run, nil
		} else {
			slog.ErrorContext(ctx, "failed to project synchronous agent runtime cancellation",
				"error", err,
				"workspace_id", workspaceID,
				"run_id", run.ID,
				"runtime_run_id", runtimeRunID,
			)
		}
	}
	if err := s.runRepo.UpdateStage(ctx, workspaceID, run.ID, "cancelling", &now); err != nil {
		return nil, err
	}
	if refreshed, err := s.runRepo.GetByID(ctx, workspaceID, run.ID); err == nil && refreshed != nil {
		run = refreshed
	}
	_ = s.markAgentIdle(ctx, workspaceID, run.AgentID)
	s.logTargetAgentRunActivity(ctx, run, actorID, "cancelled", nil)
	s.publishRunEvent(run, actorID)
	return run, nil
}

// ResumeRun resumes a paused interactive run using one generic intent path.
func (s *AgentService) ResumeRun(ctx context.Context, workspaceID, runID, actorID string, req model.ResumeAgentRunRequest) (*model.AgentRun, error) {
	run, _, err := s.resumeRunWithIntent(ctx, workspaceID, runID, actorID, req)
	if err != nil {
		return nil, err
	}
	if req.Intent == model.AgentRunResumeIntentApprove && s.ruleEngine != nil && run.TargetType == "task" && run.TaskID != nil {
		task, taskErr := s.taskRepo.GetRawByID(ctx, *run.TaskID)
		if taskErr == nil && task != nil {
			s.ruleEngine.EvaluateEvent(ctx, model.AutomationEvent{
				WorkspaceID: run.WorkspaceID,
				TriggerType: model.TriggerAgentRunApproved,
				TaskID:      task.ID,
				StateID:     task.WorkflowStateID,
				AgentID:     run.AgentID,
				RunID:       run.ID,
			}, nil)
		}
	}
	return run, nil
}

// SendRunMessage appends a user message to a paused interactive run and resumes the workflow.
func (s *AgentService) SendRunMessage(ctx context.Context, workspaceID, runID, actorID string, req model.SendAgentRunMessageRequest) (*model.AgentRunMessage, error) {
	_, message, err := s.resumeRunWithIntent(ctx, workspaceID, runID, actorID, model.ResumeAgentRunRequest{
		Intent:              model.AgentRunResumeIntentReply,
		Content:             req.Content,
		ClientMessageID:     req.ClientMessageID,
		TrustedUserMessages: req.TrustedUserMessages,
	})
	if err != nil {
		return nil, err
	}
	if message == nil {
		return nil, fmt.Errorf("resume did not create a run message")
	}
	return message, nil
}

// ContinueTerminalRun creates a new child run from a failed or cancelled run.
func (s *AgentService) ContinueTerminalRun(ctx context.Context, workspaceID, runID, actorID string, req model.ContinueAgentRunRequest) (*model.AgentRun, error) {
	run, err := s.GetAgentRun(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	if err := rejectUnclaimedCRMPlaybookRun(run.Input); err != nil {
		return nil, err
	}
	switch strings.TrimSpace(run.Status) {
	case model.AgentRunStatusFailed, model.AgentRunStatusCancelled:
	case model.AgentRunStatusCompleted:
		if run.TargetType != "support_coverage_gap" || strings.TrimSpace(derefString(req.Content)) == "" {
			return nil, fmt.Errorf("completed coverage work needs a follow-up message to continue")
		}
	default:
		return nil, fmt.Errorf("only failed or cancelled runs can be continued")
	}

	additionalContext := buildContinuationAdditionalContext(run, derefString(req.Content))
	var previousInput model.AgentRunInputPayload
	_ = json.Unmarshal(run.Input, &previousInput)
	startReq := model.StartAgentRunRequest{
		AgentID:           run.AgentID,
		AdditionalContext: &additionalContext,
		BaseBranch:        run.BaseBranch,
		WorkingBranch:     run.WorkingBranch,
		Output:            previousInput.Output,
		DeliveryMode:      previousInput.DeliveryMode,
		ModelConnectionID: previousInput.ModelConnectionID,
		ModelName:         previousInput.ModelName,
	}
	return s.startTargetRun(
		ctx,
		workspaceID,
		run.TargetType,
		run.TargetID,
		startReq,
		strPtr(actorID),
		manualRunTriggerContext(),
		&model.AgentRunEventContext{
			RunID:  &run.ID,
			Reason: strPtr("continued_from_terminal_run"),
		},
		&run.ID,
	)
}

func (s *AgentService) resumeRunWithIntent(ctx context.Context, workspaceID, runID, actorID string, req model.ResumeAgentRunRequest) (*model.AgentRun, *model.AgentRunMessage, error) {
	intent := normalizeResumeIntent(req.Intent)
	if intent == "" {
		return nil, nil, fmt.Errorf("intent is required")
	}

	run, err := s.GetAgentRun(ctx, workspaceID, runID)
	if err != nil {
		return nil, nil, err
	}
	if model.IsLocalAgentRun(run) {
		return nil, nil, ErrCLIConflict
	}

	if run.RuntimeKind == "codex" || run.RuntimeKind == "opencode" {
		return nil, nil, fmt.Errorf("this run used a retired coding engine and cannot continue; start a new native run and review existing changes and completed actions before retrying")
	}
	if err := rejectUnclaimedCRMPlaybookRun(run.Input); err != nil {
		return nil, nil, err
	}
	if run.Status == model.AgentRunStatusPaused && run.PauseReason == model.AgentRunPauseReasonHumanApproval && run.ApprovalState != "pending" {
		run.ApprovalState = "pending"
	}
	if !model.IsAgentRunPausedStatus(run.Status) {
		return nil, nil, fmt.Errorf("this run is not waiting for input right now — it may have already resumed or finished; refresh to see its latest status")
	}
	if run.PauseReason == model.AgentRunPauseReasonAuthentication {
		return nil, nil, fmt.Errorf("run is waiting for authentication")
	}
	model.NormalizeAgentRunPauseState(run)
	runtimeRunID, ok := agentRuntimeRunID(run)
	if !ok {
		// No runtime mapping means no executor to resume (legacy pre-drain
		// row) — the local Temporal resume path is retired.
		return nil, nil, fmt.Errorf("run is not managed by the agent runtime and cannot be resumed")
	}
	return s.resumeAgentRuntimeRunWithIntent(ctx, workspaceID, run, runtimeRunID, actorID, req, intent)
}

func (s *AgentService) resumeAgentRuntimeRunWithIntent(ctx context.Context, workspaceID string, run *model.AgentRun, runtimeRunID, actorID string, req model.ResumeAgentRunRequest, intent string) (*model.AgentRun, *model.AgentRunMessage, error) {
	if err := requireAIConnectionRunOwner(run, actorID); err != nil {
		return nil, nil, err
	}
	if err := s.recheckRunAISelection(ctx, run, actorID); err != nil {
		return nil, nil, err
	}
	if err := rejectUnclaimedCRMPlaybookRun(run.Input); err != nil {
		return nil, nil, err
	}
	if s.agentRuntimeClient == nil {
		return nil, nil, fmt.Errorf("agent runtime client is not configured")
	}

	var (
		replyText        string
		runtimeIntent    string
		stage            = "resuming"
		messageRole      = "user"
		messageType      string
		shouldAddMessage bool
		approvalState    = run.ApprovalState
	)

	switch intent {
	case model.AgentRunResumeIntentReply:
		if s.runMessageRepo == nil {
			return nil, nil, fmt.Errorf("run messages are not configured")
		}
		replyText = strings.TrimSpace(req.Content)
		if replyText == "" {
			return nil, nil, fmt.Errorf("content is required")
		}
		shouldAddMessage = true
		messageType = "user_reply"
		runtimeIntent = model.AgentRunResumeIntentReply
		if run.PauseReason == model.AgentRunPauseReasonHumanApproval {
			if isExplicitInteractiveApprovalReply(replyText) {
				approvalState = "approved"
				stage = "approved"
				runtimeIntent = model.AgentRunResumeIntentApprove
			} else {
				approvalState = "rejected"
				runtimeIntent = model.AgentRunResumeIntentRequestChanges
			}
		}
	case model.AgentRunResumeIntentApprove:
		if run.ApprovalState != "pending" {
			return nil, nil, fmt.Errorf("run does not require approval")
		}
		replyText = strings.TrimSpace(req.Content)
		if replyText == "" {
			replyText = "approve"
		}
		if req.SendMessage || strings.TrimSpace(req.Content) != "" {
			if s.runMessageRepo == nil {
				return nil, nil, fmt.Errorf("run messages are not configured")
			}
			shouldAddMessage = true
			messageType = "approval"
		}
		approvalState = "approved"
		stage = "approved"
		runtimeIntent = model.AgentRunResumeIntentApprove
	case model.AgentRunResumeIntentRequestChanges:
		if s.runMessageRepo == nil {
			return nil, nil, fmt.Errorf("run messages are not configured")
		}
		replyText = strings.TrimSpace(req.Content)
		if replyText == "" {
			return nil, nil, fmt.Errorf("content is required")
		}
		if run.PauseReason != model.AgentRunPauseReasonHumanApproval || run.ApprovalState != "pending" {
			return nil, nil, fmt.Errorf("run is not awaiting approval")
		}
		shouldAddMessage = true
		messageType = "request_changes"
		approvalState = "rejected"
		runtimeIntent = model.AgentRunResumeIntentRequestChanges
	default:
		return nil, nil, fmt.Errorf("unsupported intent %q", req.Intent)
	}

	// Dock approval and request-changes endpoints do not accept trusted history
	// from the browser. Rebuild it from host-authenticated message rows on every
	// resume so a later approval cannot erase the user's earlier authorization
	// context in the runtime's last_resume metadata.
	if run.DockChatID != nil && s.runMessageRepo != nil {
		messages, _, historyErr := s.runMessageRepo.ListByDockChat(ctx, run.WorkspaceID, *run.DockChatID, nil, 100)
		if historyErr != nil {
			slog.WarnContext(ctx, "agent run resume: trusted Dock history unavailable", "workspace_id", run.WorkspaceID, "run_id", run.ID, "error", historyErr)
		} else {
			if shouldAddMessage && messageType != "approval" {
				actor := strings.TrimSpace(actorID)
				messages = append(messages, model.AgentRunMessage{Role: "user", ActorUserID: &actor, Content: replyText, MessageType: messageType})
			}
			req.TrustedUserMessages = trustedDockUserHistoryFromMessages(messages)
		}
	}

	responsePayload := json.RawMessage(nil)
	if len(req.ResponsePayload) > 0 && strings.TrimSpace(string(req.ResponsePayload)) != "" && strings.TrimSpace(string(req.ResponsePayload)) != "null" {
		responsePayload = append(json.RawMessage(nil), req.ResponsePayload...)
	}
	if len(req.TrustedUserMessages) > 0 {
		var payload map[string]interface{}
		if len(responsePayload) > 0 {
			_ = json.Unmarshal(responsePayload, &payload)
		}
		if payload == nil {
			payload = map[string]interface{}{}
		}
		payload["trusted_user_messages"] = append([]string(nil), req.TrustedUserMessages...)
		responsePayload, _ = json.Marshal(payload)
	}
	runtimeContent := replyText
	if intent == model.AgentRunResumeIntentApprove && !shouldAddMessage {
		runtimeContent = ""
	}
	if run.DockChatID != nil && run.PauseReason == model.AgentRunPauseReasonUserMessage &&
		s.aiUsageMeter != nil && s.aiUsageMeter.usage != nil {
		if metering, ok := agentRunMeteringContext(run); ok {
			if err := s.aiUsageMeter.usage.Heartbeat(ctx, metering); err != nil {
				return nil, nil, fmt.Errorf("reserve AI usage for next chat turn: %w", err)
			}
		}
	}
	var message *model.AgentRunMessage
	if shouldAddMessage && strings.TrimSpace(req.ClientMessageID) != "" {
		if clientMessageID := strings.TrimSpace(req.ClientMessageID); clientMessageID != "" {
			existing, err := s.runMessageRepo.GetByClientMessageID(ctx, workspaceID, clientMessageID)
			if err != nil {
				return nil, nil, err
			}
			message = existing
		}
		if message == nil {
			var err error
			message, err = s.createRunMessageWithClientID(ctx, run, messageRole, messageType, replyText, actorID, req.ClientMessageID)
			if err != nil {
				return nil, nil, err
			}
		}
	}
	if _, err := s.agentRuntimeClient.ResumeRun(ctx, runtimeRunID, AgentRuntimeResumeRunRequest{
		Intent:          runtimeIntent,
		Content:         runtimeContent,
		ResponsePayload: responsePayload,
		ExternalActorID: actorID,
		ResumeID:        strings.TrimSpace(req.ClientMessageID),
		TurnPolicy:      runtimeResumeTurnPolicy(run),
	}); err != nil {
		if message != nil {
			_ = s.runMessageRepo.UpdateDeliveryStatus(ctx, workspaceID, message.ID, "failed")
		}
		return nil, nil, fmt.Errorf("resume agent runtime run failed: %w", err)
	}
	if message != nil {
		message.DeliveryStatus = "sent"
		if err := s.runMessageRepo.UpdateDeliveryStatus(ctx, workspaceID, message.ID, "sent"); err != nil {
			return nil, nil, err
		}
	}
	if shouldAddMessage && message == nil {
		var err error
		message, err = s.createRunMessage(ctx, run, messageRole, messageType, replyText, actorID)
		if err != nil {
			return nil, nil, err
		}
	}
	if intent != model.AgentRunResumeIntentRequestChanges {
		if err := s.maybePersistApprovedInteractivePreview(ctx, run, actorID, replyText); err != nil {
			slog.ErrorContext(ctx, "failed to persist approved interactive preview after agent runtime resume",
				"error", err,
				"workspace_id", run.WorkspaceID,
				"run_id", run.ID,
				"intent", runtimeIntent,
			)
		}
	}

	now := time.Now()
	originalPauseReason := run.PauseReason
	if err := s.runRepo.UpdateRuntimeResumeState(ctx, run.WorkspaceID, run.ID, approvalState, stage, &now); err != nil {
		return nil, nil, err
	}
	if refreshed, err := s.runRepo.GetByID(ctx, run.WorkspaceID, run.ID); err == nil && refreshed != nil {
		run = refreshed
	} else if err != nil {
		return nil, nil, err
	}
	if err := s.markAgentWorking(ctx, workspaceID, run.AgentID, run.TaskID); err != nil {
		slog.ErrorContext(ctx, "failed to mark agent working after agent runtime resume",
			"error", err,
			"workspace_id", workspaceID,
			"run_id", run.ID,
			"agent_id", run.AgentID,
		)
	}
	if err := s.resolveLatestPendingInteraction(ctx, run, actorID, originalPauseReason, runtimeIntent, replyText, responsePayload); err != nil {
		slog.ErrorContext(ctx, "failed to resolve run interaction",
			"error", err,
			"workspace_id", run.WorkspaceID,
			"run_id", run.ID,
			"pause_reason", originalPauseReason,
			"intent", runtimeIntent,
		)
	}
	s.logTargetAgentRunActivity(ctx, run, actorID, agentRunActivityActionForResumeIntent(intent), agentRunActivityExtraForMessage(intent, message))
	s.publishRunEvent(run, actorID)
	return run, message, nil
}

func normalizeResumeIntent(intent string) string {
	switch strings.TrimSpace(strings.ToLower(intent)) {
	case model.AgentRunResumeIntentReply:
		return model.AgentRunResumeIntentReply
	case model.AgentRunResumeIntentApprove:
		return model.AgentRunResumeIntentApprove
	case model.AgentRunResumeIntentRequestChanges:
		return model.AgentRunResumeIntentRequestChanges
	default:
		return ""
	}
}

func (s *AgentService) resolveLatestPendingInteraction(ctx context.Context, run *model.AgentRun, actorID, pauseReason, signalIntent, content string, explicitResponsePayload json.RawMessage) error {
	if s == nil || s.interactionRepo == nil || run == nil {
		return nil
	}

	interaction, err := s.interactionRepo.GetLatestPendingByRun(ctx, run.WorkspaceID, run.ID)
	if err != nil || interaction == nil {
		return err
	}

	responsePayload := append(json.RawMessage(nil), explicitResponsePayload...)
	responseSchemaVersion := strings.TrimSpace(interaction.RequestSchemaVersion)
	if len(responsePayload) == 0 || strings.TrimSpace(string(responsePayload)) == "" || strings.TrimSpace(string(responsePayload)) == "null" {
		var err error
		responsePayload, responseSchemaVersion, err = buildInteractionResponsePayload(interaction, normalizeResolvedInteractionIntent(pauseReason, signalIntent), content)
		if err != nil {
			return err
		}
	} else if responseSchemaVersion == "" {
		responseSchemaVersion = model.AgentRunInteractionSchemaVersionHelpinV1
	}

	now := time.Now().UTC()
	interaction.Status = model.AgentRunInteractionStatusResolved
	interaction.ResponsePayload = responsePayload
	interaction.ResponseSchemaVersion = stringPtrIfNotEmpty(responseSchemaVersion)
	interaction.ResolvedBy = stringPtrIfNotEmpty(actorID)
	interaction.ResolvedAt = &now
	if err := s.interactionRepo.Update(ctx, interaction); err != nil {
		return err
	}
	if err := s.persistResolvedInteractionArtifacts(ctx, run, interaction, actorID); err != nil {
		return err
	}
	s.clearAgentAttentionNotification(ctx, run)
	return nil
}

func normalizeResolvedInteractionIntent(pauseReason, signalIntent string) string {
	switch normalizeResumeIntent(signalIntent) {
	case model.AgentRunResumeIntentApprove:
		return model.AgentRunResumeIntentApprove
	case model.AgentRunResumeIntentRequestChanges:
		return model.AgentRunResumeIntentRequestChanges
	case model.AgentRunResumeIntentReply:
		if strings.TrimSpace(pauseReason) == model.AgentRunPauseReasonHumanApproval {
			return model.AgentRunResumeIntentRequestChanges
		}
		return model.AgentRunResumeIntentReply
	default:
		return strings.TrimSpace(signalIntent)
	}
}

func buildInteractionResponsePayload(interaction *model.AgentRunInteraction, resolvedIntent, content string) (json.RawMessage, string, error) {
	if interaction == nil {
		return nil, "", nil
	}

	switch strings.TrimSpace(interaction.InteractionKind) {
	case model.AgentRunInteractionKindRequestUserInput:
		payload, err := json.Marshal(map[string]any{
			"content": strings.TrimSpace(content),
		})
		return payload, model.AgentRunInteractionSchemaVersionHelpinV1, err
	case model.AgentRunInteractionKindApprovalRequest:
		payload := map[string]any{}
		switch resolvedIntent {
		case model.AgentRunResumeIntentApprove:
			payload["decision"] = "approve"
		default:
			payload["decision"] = "request_changes"
			if trimmed := strings.TrimSpace(content); trimmed != "" {
				payload["message"] = trimmed
			}
		}
		raw, err := json.Marshal(payload)
		return raw, model.AgentRunInteractionSchemaVersionHelpinV1, err
	case model.AgentRunInteractionKindReviewCheckpoint:
		payload := map[string]any{}
		switch resolvedIntent {
		case model.AgentRunResumeIntentApprove:
			payload["decision"] = "approve"
		default:
			payload["decision"] = "request_changes"
			if trimmed := strings.TrimSpace(content); trimmed != "" {
				payload["message"] = trimmed
			}
		}
		raw, err := json.Marshal(payload)
		return raw, model.AgentRunInteractionSchemaVersionHelpinV1, err
	default:
		payload, err := json.Marshal(map[string]any{
			"intent":  strings.TrimSpace(resolvedIntent),
			"content": strings.TrimSpace(content),
		})
		return payload, model.AgentRunInteractionSchemaVersionHelpinV1, err
	}
}

func (s *AgentService) persistResolvedInteractionArtifacts(ctx context.Context, run *model.AgentRun, interaction *model.AgentRunInteraction, actorID string) error {
	if s == nil || run == nil || interaction == nil {
		return nil
	}
	switch strings.TrimSpace(interaction.InteractionKind) {
	case model.AgentRunInteractionKindReviewCheckpoint:
		artifact := reviewDecisionArtifactFromInteraction(interaction, actorID)
		if artifact == nil {
			return nil
		}
		return s.saveJSONArtifact(ctx, run, model.AgentRunArtifactTypeReviewDecision, "json", artifact)
	default:
		return nil
	}
}

func reviewDecisionArtifactFromInteraction(interaction *model.AgentRunInteraction, actorID string) *model.ReviewDecisionArtifact {
	if interaction == nil || strings.TrimSpace(interaction.InteractionKind) != model.AgentRunInteractionKindReviewCheckpoint {
		return nil
	}

	var request model.ReviewCheckpointRequest
	if err := json.Unmarshal(interaction.RequestPayload, &request); err != nil {
		return nil
	}

	var response model.ReviewCheckpointResponse
	if err := json.Unmarshal(interaction.ResponsePayload, &response); err != nil {
		return nil
	}
	response.Decision = strings.TrimSpace(response.Decision)
	if response.Decision == "" {
		return nil
	}
	response.Message = strings.TrimSpace(response.Message)
	response.SelectionMode = strings.ToLower(strings.TrimSpace(response.SelectionMode))

	selectedIDs := make(map[string]struct{}, len(response.SelectedFindingIDs))
	for _, id := range response.SelectedFindingIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		selectedIDs[id] = struct{}{}
	}

	statusForSelection := "requested_changes"
	if response.Decision == "approve" {
		statusForSelection = "approved"
	} else if response.Decision == "skip" {
		statusForSelection = "skipped"
	}

	findings := make([]model.ReviewDecisionFinding, 0, len(request.Findings))
	for _, finding := range request.Findings {
		findingID := strings.TrimSpace(finding.ID)
		if findingID == "" {
			continue
		}
		if response.SelectionMode == "selected" {
			if _, ok := selectedIDs[findingID]; !ok {
				continue
			}
		}
		findings = append(findings, model.ReviewDecisionFinding{
			ID:           findingID,
			Title:        strings.TrimSpace(finding.Title),
			CodeLocation: strings.TrimSpace(finding.CodeLocation),
			Status:       statusForSelection,
		})
	}

	resolvedAt := time.Now().UTC()
	if interaction.ResolvedAt != nil && !interaction.ResolvedAt.IsZero() {
		resolvedAt = interaction.ResolvedAt.UTC()
	}

	return &model.ReviewDecisionArtifact{
		Phase:                      strings.TrimSpace(request.Phase),
		Title:                      strings.TrimSpace(request.Title),
		Summary:                    strings.TrimSpace(request.Summary),
		Decision:                   response.Decision,
		Message:                    response.Message,
		SelectionMode:              response.SelectionMode,
		Findings:                   findings,
		AssistantMessageSequenceNo: interactionAssistantSequenceNo(*interaction),
		ResolvedBy:                 strings.TrimSpace(actorID),
		ResolvedAt:                 resolvedAt,
	}
}

func (s *AgentService) maybePersistApprovedInteractivePreview(ctx context.Context, run *model.AgentRun, actorID, reply string) error {
	if s.runMessageRepo == nil || s.artifactRepo == nil || run == nil {
		return nil
	}
	if run.InvocationMode != model.InvocationModeInteractive {
		return nil
	}
	if !isExplicitInteractiveApprovalReply(reply) {
		return nil
	}

	messages, err := s.runMessageRepo.ListByRun(ctx, run.WorkspaceID, run.ID)
	if err != nil {
		return err
	}
	existingArtifacts, err := s.artifactRepo.ListByRun(ctx, run.WorkspaceID, run.ID)
	if err != nil {
		return err
	}
	sourceMessage, assistantSequenceNo, approval, preview, err := latestApprovalCheckpoint(messages, existingArtifacts)
	if err != nil {
		return err
	}
	if approval == nil {
		return nil
	}
	sourceMessageID := ""
	if sourceMessage != nil {
		sourceMessageID = strings.TrimSpace(sourceMessage.ID)
	}
	for _, artifact := range existingArtifacts {
		if strings.TrimSpace(artifact.ArtifactType) != model.AgentRunArtifactTypeApprovedPreview || artifact.InlineContent == nil {
			continue
		}
		var existing model.ApprovedRunPreview
		if err := json.Unmarshal([]byte(*artifact.InlineContent), &existing); err != nil {
			continue
		}
		if sourceMessageID != "" && strings.TrimSpace(existing.SourceMessageID) == sourceMessageID {
			return nil
		}
		if sourceMessageID == "" && assistantSequenceNo > 0 && existing.AssistantMessageSequenceNo == assistantSequenceNo {
			return nil
		}
	}
	if preview == nil {
		preview, err = latestRunPreviewArtifactForApproval(existingArtifacts, assistantSequenceNo, approval)
		if err != nil {
			return err
		}
	}
	if preview == nil {
		return nil
	}

	content := append(json.RawMessage(nil), preview.Content...)
	if strings.EqualFold(strings.TrimSpace(approval.Phase), "tasks") && strings.EqualFold(strings.TrimSpace(preview.Format), agentcontract.PreviewFormatJSON) {
		normalizedContent, err := agentcontract.NormalizeTaskPlanPreviewContent(content)
		if err != nil {
			if approvedPreviewDebugEnabled() {
				slog.ErrorContext(ctx, "approved task plan preview normalization failed during approval persistence",
					"run_id", run.ID,
					"workspace_id", run.WorkspaceID,
					"phase", strings.TrimSpace(approval.Phase),
					"panel_key", strings.TrimSpace(preview.PanelKey),
					"format", strings.TrimSpace(preview.Format),
					"content_preview", previewDebugSnippet(content, 1600),
					"error", err,
				)
			}
			return fmt.Errorf("approved task plan preview content must be valid JSON matching the canonical task-plan shape {summary, proposed_tasks}; use task fields like name, description, task_type, acceptance_criteria, and dependency_refs")
		}
		content = normalizedContent
	}
	if approvedPreviewDebugEnabled() {
		slog.InfoContext(ctx, "persisting approved interactive preview",
			"run_id", run.ID,
			"workspace_id", run.WorkspaceID,
			"phase", strings.TrimSpace(approval.Phase),
			"panel_key", strings.TrimSpace(preview.PanelKey),
			"format", strings.TrimSpace(preview.Format),
			"source_message_id", sourceMessageID,
			"assistant_message_sequence_no", assistantSequenceNo,
			"content_preview", previewDebugSnippet(content, 1600),
		)
	}

	payload := model.ApprovedRunPreview{
		Phase:                      strings.TrimSpace(approval.Phase),
		ApprovalTitle:              strings.TrimSpace(approval.Title),
		ApprovalSummary:            strings.TrimSpace(approval.Summary),
		PanelKey:                   strings.TrimSpace(preview.PanelKey),
		PreviewTitle:               strings.TrimSpace(preview.Title),
		Format:                     strings.TrimSpace(preview.Format),
		Content:                    content,
		SourceMessageID:            sourceMessageID,
		AssistantMessageSequenceNo: assistantSequenceNo,
		ApprovedBy:                 strings.TrimSpace(actorID),
		ApprovedAt:                 time.Now().UTC(),
	}
	return s.saveJSONArtifact(ctx, run, model.AgentRunArtifactTypeApprovedPreview, "json", payload)
}

func latestApprovalCheckpoint(messages []model.AgentRunMessage, artifacts []model.AgentRunArtifact) (*model.AgentRunMessage, int, *model.ApprovalRequest, *agentcontract.PublishedPreview, error) {
	return latestApprovalCheckpointFromArtifacts(messages, artifacts)
}

func latestApprovalCheckpointFromArtifacts(messages []model.AgentRunMessage, artifacts []model.AgentRunArtifact) (*model.AgentRunMessage, int, *model.ApprovalRequest, *agentcontract.PublishedPreview, error) {
	for i := len(artifacts) - 1; i >= 0; i-- {
		artifact := artifacts[i]
		if strings.TrimSpace(artifact.ArtifactType) != model.AgentRunArtifactTypeHumanApprovalRequest || artifact.InlineContent == nil {
			continue
		}

		var approval model.ApprovalRequest
		if err := json.Unmarshal([]byte(*artifact.InlineContent), &approval); err != nil {
			return nil, 0, nil, nil, fmt.Errorf("parse approval request artifact: %w", err)
		}
		approval.PreviewPanelKey = normalizeApprovalPreviewPanelKey(approval.PreviewPanelKey)
		if strings.TrimSpace(approval.Title) == "" {
			continue
		}

		assistantSequenceNo := artifactAssistantMessageSequenceNo(artifact)
		if assistantSequenceNo <= 0 {
			continue
		}
		sourceMessage := findAssistantMessageBySequence(messages, assistantSequenceNo)

		preview, err := latestRunPreviewArtifactForApproval(artifacts, assistantSequenceNo, &approval)
		if err != nil {
			return nil, 0, nil, nil, err
		}
		return sourceMessage, assistantSequenceNo, &approval, preview, nil
	}
	return nil, 0, nil, nil, nil
}

func normalizeApprovalPreviewPanelKey(value string) string {
	key := strings.ToLower(strings.TrimSpace(value))
	switch key {
	case agentcontract.ToolPublishPRDDraft:
		return "prd_draft"
	case agentcontract.ToolPublishTaskPlan:
		return "task_plan"
	case agentcontract.ToolPublishTaskPlanDoc:
		return "task_plan_doc"
	default:
		return key
	}
}

func isCanonicalApprovalPreviewPanelKey(value string) bool {
	switch normalizeApprovalPreviewPanelKey(value) {
	case "prd_draft", "task_plan", "task_plan_doc":
		return true
	default:
		return false
	}
}

func latestRunPreviewArtifactForApproval(artifacts []model.AgentRunArtifact, assistantSequenceNo int, approval *model.ApprovalRequest) (*agentcontract.PublishedPreview, error) {
	panelKey := ""
	if approval != nil {
		panelKey = normalizeApprovalPreviewPanelKey(approval.PreviewPanelKey)
	}
	preview, count, err := latestRunPreviewArtifactForAssistantSequence(artifacts, assistantSequenceNo, panelKey)
	if err != nil {
		return nil, err
	}
	if preview != nil {
		return preview, nil
	}
	if panelKey != "" {
		if !isCanonicalApprovalPreviewPanelKey(panelKey) {
			fallbackPreview, fallbackCount, err := latestRunPreviewArtifactForAssistantSequence(artifacts, assistantSequenceNo, "")
			if err != nil {
				return nil, err
			}
			if fallbackCount == 1 {
				return fallbackPreview, nil
			}
		}
		return latestRunPreviewArtifact(artifacts, panelKey)
	}
	if count > 1 {
		return nil, nil
	}
	return latestRunPreviewArtifact(artifacts, "")
}

func latestRunPreviewArtifact(artifacts []model.AgentRunArtifact, panelKey string) (*agentcontract.PublishedPreview, error) {
	targetKey := normalizeApprovalPreviewPanelKey(panelKey)
	for i := len(artifacts) - 1; i >= 0; i-- {
		artifact := artifacts[i]
		if strings.TrimSpace(artifact.ArtifactType) != agentcontract.RunPreviewArtifactType || artifact.InlineContent == nil {
			continue
		}

		var payload agentcontract.PublishedPreview
		if err := json.Unmarshal([]byte(*artifact.InlineContent), &payload); err != nil {
			return nil, fmt.Errorf("parse run preview artifact: %w", err)
		}
		if targetKey != "" && normalizeApprovalPreviewPanelKey(payload.PanelKey) != targetKey {
			continue
		}
		return &payload, nil
	}
	return nil, nil
}

func latestRunPreviewArtifactForAssistantSequence(artifacts []model.AgentRunArtifact, assistantSequenceNo int, panelKey string) (*agentcontract.PublishedPreview, int, error) {
	if assistantSequenceNo <= 0 {
		return nil, 0, nil
	}
	targetKey := normalizeApprovalPreviewPanelKey(panelKey)
	matchCount := 0
	var firstMatch *agentcontract.PublishedPreview
	for i := len(artifacts) - 1; i >= 0; i-- {
		artifact := artifacts[i]
		if strings.TrimSpace(artifact.ArtifactType) != agentcontract.RunPreviewArtifactType || artifact.InlineContent == nil {
			continue
		}
		if artifactAssistantMessageSequenceNo(artifact) != assistantSequenceNo {
			continue
		}
		var payload agentcontract.PublishedPreview
		if err := json.Unmarshal([]byte(*artifact.InlineContent), &payload); err != nil {
			return nil, 0, fmt.Errorf("parse run preview artifact: %w", err)
		}
		if targetKey != "" && normalizeApprovalPreviewPanelKey(payload.PanelKey) != targetKey {
			continue
		}
		matchCount++
		if targetKey != "" {
			return &payload, matchCount, nil
		}
		if firstMatch == nil {
			previewCopy := payload
			firstMatch = &previewCopy
		}
	}
	if targetKey == "" && matchCount == 1 {
		return firstMatch, matchCount, nil
	}
	return nil, matchCount, nil
}

func artifactAssistantMessageSequenceNo(artifact model.AgentRunArtifact) int {
	if len(artifact.Metadata) == 0 || string(artifact.Metadata) == "null" {
		return 0
	}
	var metadata struct {
		AssistantMessageSequenceNo int `json:"assistant_message_sequence_no"`
	}
	if err := json.Unmarshal(artifact.Metadata, &metadata); err != nil {
		return 0
	}
	return metadata.AssistantMessageSequenceNo
}

func findAssistantMessageBySequence(messages []model.AgentRunMessage, sequenceNo int) *model.AgentRunMessage {
	if sequenceNo <= 0 {
		return nil
	}
	for i := range messages {
		if messages[i].SequenceNo == sequenceNo && strings.TrimSpace(messages[i].Role) == "assistant" {
			return &messages[i]
		}
	}
	return nil
}

func approvedPreviewDebugEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("AGENT_PREVIEW_DEBUG"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func previewDebugSnippet(raw json.RawMessage, max int) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return ""
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err == nil {
		trimmed = compact.String()
	}
	if max > 0 && len(trimmed) > max {
		return trimmed[:max] + "...(truncated)"
	}
	return trimmed
}

func isExplicitInteractiveApprovalReply(reply string) bool {
	normalized := strings.ToLower(strings.TrimSpace(reply))
	if normalized == "" || strings.Contains(normalized, "?") {
		return false
	}

	for _, marker := range []string{
		"change", "changes", "revise", "revision", "update", "updates", "edit",
		"fix", "before approval", "before you", "before we", "add ", "but ",
		"however", "except", "can you", "could you", "would you", "question",
		"concern", "clarify", "clarification", "one more", "edge case",
	} {
		if strings.Contains(normalized, marker) {
			return false
		}
	}

	for _, marker := range []string{
		"approve", "approved", "approval", "looks good", "lgtm", "ship it",
		"good to go", "works for me", "sounds good", "go ahead",
	} {
		if strings.Contains(normalized, marker) {
			return true
		}
	}
	return false
}

// ApproveRun approves a pending outcome, publishing support drafts when requested.
func (s *AgentService) ApproveRun(ctx context.Context, workspaceID, runID, actorID string, req model.ApproveAgentRunRequest) (*model.AgentRun, error) {
	return s.ResumeRun(ctx, workspaceID, runID, actorID, model.ResumeAgentRunRequest{
		Content:     req.Content,
		Intent:      model.AgentRunResumeIntentApprove,
		SendMessage: req.SendMessage,
	})
}

func (s *AgentService) RequestRunChanges(ctx context.Context, workspaceID, runID, actorID string, req model.SendAgentRunRequestChangesRequest) (*model.AgentRun, error) {
	return s.ResumeRun(ctx, workspaceID, runID, actorID, model.ResumeAgentRunRequest{
		Intent:  model.AgentRunResumeIntentRequestChanges,
		Content: req.Content,
	})
}

// HandoffRun records an explicit handoff from a run to another agent or user.
func (s *AgentService) HandoffRun(ctx context.Context, workspaceID, runID, actorID string, req model.HandoffAgentRunRequest) (*model.AgentRun, error) {
	run, err := s.GetAgentRun(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	if err := rejectUnclaimedCRMPlaybookRun(run.Input); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Reason) == "" {
		return nil, fmt.Errorf("reason is required")
	}
	// The agent-runtime /v1 API exposes no handoff route; signaling Temporal
	// for a delegated run would be a silent no-op that still records handoff
	// state. Reject up front, before any writes.
	if _, ok := agentRuntimeRunID(run); ok {
		return nil, fmt.Errorf("handoff is not supported for delegated agent runtime runs")
	}

	contextJSON := req.Context
	if contextJSON == nil {
		contextJSON = json.RawMessage("{}")
	}

	handoffType := "agent_to_human"
	if req.ToAgentID != nil && *req.ToAgentID != "" {
		handoffType = "agent_to_agent"
	}

	handoff := &model.AgentHandoff{
		WorkspaceID:    run.WorkspaceID,
		FromAgentID:    &run.AgentID,
		ToAgentID:      req.ToAgentID,
		ToUserID:       req.ToUserID,
		TaskID:         run.TaskID,
		ConversationID: run.ConversationID,
		RunID:          &run.ID,
		HandoffType:    handoffType,
		Reason:         req.Reason,
		Context:        contextJSON,
	}
	if err := s.handoffRepo.Create(ctx, handoff); err != nil {
		return nil, err
	}

	handoffState := "handoff_requested"
	if req.HandoffState != nil && *req.HandoffState != "" {
		handoffState = *req.HandoffState
	}
	run.HandoffState = &handoffState
	if err := s.runRepo.Update(ctx, run); err != nil {
		return nil, err
	}

	payload, _ := json.MarshalIndent(map[string]any{
		"reason":       req.Reason,
		"to_agent_id":  req.ToAgentID,
		"to_user_id":   req.ToUserID,
		"handoff_type": handoffType,
	}, "", "  ")
	_ = s.saveArtifact(ctx, run, "handoff_note", "json", string(payload), 999999)

	s.publishRunEvent(run, actorID)

	return run, nil
}

type createRunParams struct {
	local *localRunPreparation

	aiProfileID          string
	modelConnectionID    string
	modelName            string
	deliveryMode         string
	runID                string // Reserved by durable product work before launching.
	workspaceID          string
	agent                *model.Agent
	targetType           string
	targetID             string
	parentRunID          *string
	allowActiveParentRun bool
	dockChatID           *string
	clientMessageID      string
	taskID               *string
	conversationID       *string
	actorID              *string
	input                []byte
	trigger              *model.AgentRunTriggerContext
	delivery             *model.TaskDeliveryTarget
	repositoryID         *string
	repoFullName         *string
	baseBranch           *string
	workingBranch        *string
	invocationMode       string
	afterPersist         func(*model.AgentRun) error
}

func (s *AgentService) createRun(ctx context.Context, params createRunParams) (*model.AgentRun, error) {
	var err error
	if params.aiProfileID != "" && (params.modelConnectionID != "" || params.modelName != "") {
		return nil, fmt.Errorf("select a profile or legacy connection, not both")
	}

	if err := validateAgentRunDeliveryMode(params.deliveryMode); err != nil {
		return nil, err
	}
	if params.parentRunID != nil {
		parent, err := s.runRepo.GetByID(ctx, params.workspaceID, *params.parentRunID)
		if err != nil {
			return nil, err
		}
		if parent != nil && parent.TargetType == supportPreviewTarget {
			return nil, fmt.Errorf("support previews cannot launch child runs")
		}
		if agentRunIsPreview(parent) {
			params.deliveryMode = "preview"
		}
	}
	if params.deliveryMode != "" {
		var input map[string]interface{}
		if err := json.Unmarshal(params.input, &input); err != nil {
			return nil, fmt.Errorf("read run input: %w", err)
		}
		if input == nil {
			input = map[string]interface{}{}
		}
		input["delivery_mode"] = params.deliveryMode
		params.input, err = json.Marshal(input)
		if err != nil {
			return nil, err
		}
	}

	if err := rejectUnclaimedCRMPlaybookRun(params.input); err != nil {
		return nil, err
	}
	var activeRun *model.AgentRun
	if params.dockChatID == nil {
		// Dock chat runs are keyed by chat, not target: many chats share the
		// workspace target and the same ask_agent, so the per-target guard
		// would wrongly reuse another chat's paused run. DockChatService
		// guarantees a single active backing run per chat. For the same
		// reason, a run started outside a chat must never reuse a chat's run.
		activeRun, err = s.runRepo.FindActiveNonDockByTarget(ctx, params.workspaceID, params.targetType, params.targetID)
		if err != nil {
			return nil, err
		}
	}
	if activeRun != nil && (params.local != nil || model.IsLocalAgentRun(activeRun)) {
		return nil, ErrCLIConflict
	}
	// Scheduled support assessments are independent of visitor chat runs.
	// A visitor must never be resumed into a restricted assessment run.
	if activeRun != nil && runInputTriggerType(activeRun) == supportFollowUpTriggerType {
		if params.trigger == nil || params.trigger.TriggerType != supportFollowUpTriggerType {
			activeRun = nil
			candidates, err := s.runRepo.ListActiveByTarget(ctx, params.workspaceID, params.targetType, params.targetID)
			if err != nil {
				return nil, err
			}
			for i := range candidates {
				if runInputTriggerType(&candidates[i]) != supportFollowUpTriggerType {
					activeRun = &candidates[i]
					break
				}
			}
		} else if activeRun.ID != params.runID {
			return nil, fmt.Errorf("another support follow-up assessment is active")
		}
	}
	if activeRun != nil && params.trigger != nil && params.trigger.TriggerType == supportFollowUpTriggerType && runInputTriggerType(activeRun) != supportFollowUpTriggerType {
		if !model.IsAgentRunPausedStatus(activeRun.Status) || activeRun.PauseReason != model.AgentRunPauseReasonUserMessage {
			return nil, fmt.Errorf("support conversation is busy")
		}
		activeRun = nil
	}
	if activeRun != nil {
		matches, err := crmPlaybookRunScopesMatch(activeRun.Input, params.input)
		if err != nil {
			return nil, err
		}
		if !matches {
			return nil, ErrCRMPlaybookRunScopeConflict
		}
		if updated := s.reconcileStuckRun(ctx, activeRun); updated != nil {
			activeRun = updated
		}
	}
	if activeRun != nil && model.IsAgentRunActiveStatus(activeRun.Status) {
		if params.allowActiveParentRun && params.parentRunID != nil && activeRun.ID == strings.TrimSpace(*params.parentRunID) {
			activeRun = nil
		}
	}
	// A run for a different pull request is separate work. Reusing the active
	// run would silently drop a PR merged while an earlier one is still being
	// handled. A redelivery of the same PR still reuses that PR's active run.
	if number := runInputPullRequestNumber(params.input); number > 0 && activeRun != nil && activeRun.AgentID == params.agent.ID &&
		params.targetType == "repository" && number != runInputPullRequestNumber(activeRun.Input) {
		activeRun = nil
		candidates, err := s.runRepo.ListActiveByTarget(ctx, params.workspaceID, params.targetType, params.targetID)
		if err != nil {
			return nil, err
		}
		for i := range candidates {
			if candidates[i].AgentID == params.agent.ID && runInputPullRequestNumber(candidates[i].Input) == number {
				activeRun = &candidates[i]
				break
			}
		}
	}
	if activeRun != nil && model.IsAgentRunActiveStatus(activeRun.Status) {
		if activeRun.AgentID == params.agent.ID {
			if err := requireAIConnectionRunOwner(activeRun, derefString(params.actorID)); err != nil {
				return nil, err
			}
			var activeInput model.AgentRunInputPayload
			if err := decodeAIConnectionRunInput(activeRun.Input, &activeInput); err != nil {
				return nil, err
			}
			if (params.aiProfileID != "" && (activeInput.AISelection == nil || activeInput.AISelection.ProfileID != params.aiProfileID)) || (params.modelConnectionID != "" && activeInput.ModelConnectionID != params.modelConnectionID) || (params.modelName != "" && activeInput.ModelName != params.modelName) {
				return nil, fmt.Errorf("an active run uses a different AI connection or model; finish or cancel it before starting another run")
			}
			if err := s.recheckRunAISelection(ctx, activeRun, derefString(params.actorID)); err != nil {
				return nil, err
			}
			if agentRunIsPreview(activeRun) != (params.deliveryMode == "preview") {
				return nil, fmt.Errorf("an active run has a different delivery mode; finish or cancel it before starting another run")
			}

			model.NormalizeAgentRunPauseState(activeRun)
			s.recordTriggerExecution(ctx, params.workspaceID, params.agent.ID, params.trigger, params.targetType, params.targetID, activeRun, nil)
			return activeRun, nil
		}
		// Workspace and repository targets allow concurrent runs by different
		// agents: every runtime run clones into its own isolated workspace, so
		// repo exclusivity is a legacy of shared checkouts (task-target runs on
		// the same repository already run in parallel). Same-agent relaunches
		// still reuse the active run above.
		if params.targetType == "workspace" || params.targetType == "repository" {
			activeRun = nil
		}
	}
	if activeRun != nil && model.IsAgentRunActiveStatus(activeRun.Status) {
		err := agentRunPreconditionError(ErrAgentRunTargetBusy, "an agent run is already active for this %s", params.targetType)
		s.recordTriggerExecution(ctx, params.workspaceID, params.agent.ID, params.trigger, params.targetType, params.targetID, nil, err)
		return nil, err
	}

	// External (a2a) agents run no model: skip AI profile/connection selection
	// and AI usage metering, which would otherwise reserve model spend.
	externalA2A := isExternalA2AAgent(params.agent)
	var (
		selectedModel *sdk.RunModel
		credential    *sdk.ModelCredential
		billingAgent  = params.agent
	)
	if externalA2A {
		if params.aiProfileID != "" || params.modelConnectionID != "" || params.modelName != "" {
			return nil, fmt.Errorf("external agents do not use an AI profile or model")
		}
	} else {
		selectedModel, credential, billingAgent, err = s.prepareAIConnectionRun(ctx, &params)
		if err != nil {
			return nil, err
		}
	}

	resolved := agentcontract.ResolveAgentProfile(params.agent, params.invocationMode)
	approvalState := agentcontract.ResolveApprovalState(resolved)

	runID := params.runID
	if params.local != nil {
		runID = params.local.runID
	}
	if runID == "" {
		runID = uuid.NewString()
	}
	run := &model.AgentRun{
		ID:                runID,
		WorkspaceID:       params.workspaceID,
		AgentID:           params.agent.ID,
		TaskID:            params.taskID,
		ConversationID:    params.conversationID,
		TargetType:        params.targetType,
		TargetID:          params.targetID,
		ParentRunID:       params.parentRunID,
		DockChatID:        params.dockChatID,
		RuntimeKind:       params.agent.RuntimeKind,
		ModelTier:         billingAgent.ModelTier,
		InvocationMode:    defaultString(params.invocationMode, model.InvocationModeAutonomous),
		ApprovalState:     approvalState,
		PauseReason:       model.AgentRunPauseReasonNone,
		TriggeredByUserID: params.actorID,
		Status:            "queued",
		AgentVersionID:    params.agent.ActiveVersionID,
		Input:             json.RawMessage(params.input),
		OutputSummary:     json.RawMessage("{}"),
	}
	if params.delivery != nil {
		run.DeliveryTargetID = &params.delivery.ID
		run.RepositoryID = params.delivery.RepositoryID
		run.RepoFullName = params.delivery.RepoFullName
		run.BaseBranch = params.delivery.BaseBranch
		run.WorkingBranch = params.delivery.WorkingBranch
	}
	if params.repositoryID != nil && strings.TrimSpace(*params.repositoryID) != "" {
		run.RepositoryID = params.repositoryID
	}
	if params.repoFullName != nil && strings.TrimSpace(*params.repoFullName) != "" {
		run.RepoFullName = params.repoFullName
	}
	if params.baseBranch != nil && strings.TrimSpace(*params.baseBranch) != "" {
		run.BaseBranch = params.baseBranch
	}
	if params.workingBranch != nil && strings.TrimSpace(*params.workingBranch) != "" {
		run.WorkingBranch = params.workingBranch
	}
	if params.local != nil {
		if err := prepareLocalRun(run, params); err != nil {
			return nil, err
		}
		if params.local.validate != nil {
			if err := params.local.validate(ctx, run); err != nil {
				return nil, err
			}
		}
	}
	if externalA2A {
		// No AI usage reservation is made for external agents.
	} else if err := PreflightAgentRunAIUsage(ctx, s.aiUsageMeter, run, billingAgent); err != nil {
		s.recordTriggerExecution(ctx, params.workspaceID, params.agent.ID, params.trigger, params.targetType, params.targetID, nil, err)
		return nil, err
	}
	if err := s.runRepo.Create(ctx, run); err != nil {
		s.recordTriggerExecution(ctx, params.workspaceID, params.agent.ID, params.trigger, params.targetType, params.targetID, nil, err)
		return nil, err
	}
	// Some embedders construct AgentService without transcript persistence. Keep
	// that legacy setup working while making the launch prompt durable whenever
	// the run-message repository is available (as it is in production).
	if initialContext := initialAgentRunContext(run); initialContext != "" && s.runMessageRepo != nil {
		if _, err := s.createRunMessageWithClientID(ctx, run, "user", "prompt", initialContext, derefString(run.TriggeredByUserID), params.clientMessageID); err != nil {
			s.failRunStart(ctx, run, params.agent, params.workspaceID, err)
			s.recordTriggerExecution(ctx, params.workspaceID, params.agent.ID, params.trigger, params.targetType, params.targetID, run, err)
			return nil, err
		}
	}
	s.recordTriggerExecution(ctx, params.workspaceID, params.agent.ID, params.trigger, params.targetType, params.targetID, run, nil)
	if params.afterPersist != nil {
		if err := params.afterPersist(run); err != nil {
			s.failRunStart(ctx, run, params.agent, params.workspaceID, err)
			return nil, err
		}
	}

	if params.local != nil {
		return run, nil
	}

	// Agent Runtime is the only execution path — a run that cannot delegate
	// fails loudly instead of falling back to a local executor.
	if !s.delegatesRunToAgentRuntime(params.agent, params.targetType) {
		err := fmt.Errorf("agent runtime launch is disabled; no execution path available for this run")
		s.failRunStart(ctx, run, params.agent, params.workspaceID, err)
		return nil, err
	}
	runtimeLauncher, ok := s.agentRuntimeClient.(agentRuntimeLaunchClient)
	if !ok || runtimeLauncher == nil {
		err := fmt.Errorf("agent runtime launch is enabled but client is not configured")
		s.failRunStart(ctx, run, params.agent, params.workspaceID, err)
		return nil, err
	}
	runtimeAgent, err := runtimeAgentForScheduledSupportFollowUp(run, runtimeAgentFromHelpinAgent(params.agent, runtimeLauncher.AppID()))
	if err != nil {
		s.failRunStart(ctx, run, params.agent, params.workspaceID, err)
		return nil, err
	}

	runtimeAgent = runtimeAgentForDockExecution(run, runtimeAgent)
	liveSupport := run.TargetType == "support_conversation" && runInputTriggerType(run) == supportChatTriggerType
	if params.targetType != supportPreviewTarget && !isSupportInvestigationRun(run) && !isSlackDockRun(run) {
		runtimeAgent, err = s.projectEnabledExternalMCPTools(ctx, params.workspaceID, runtimeAgent, liveSupport)
		if err != nil {
			s.failRunStart(ctx, run, params.agent, params.workspaceID, err)
			return nil, err
		}
	}

	params.agent.Status = "working"
	if params.taskID != nil {
		params.agent.ActiveTaskID = params.taskID
	} else {
		params.agent.ActiveTaskID = nil
	}
	_ = s.agentRepo.Update(ctx, params.agent)

	registeredRuntimeAgent, err := runtimeLauncher.UpsertAgent(ctx, runtimeAgent)
	if err != nil {
		s.failRunStart(ctx, run, params.agent, params.workspaceID, err)
		return nil, err
	}
	if registeredRuntimeAgent == nil {
		err := fmt.Errorf("agent runtime returned an empty agent after registration")
		s.failRunStart(ctx, run, params.agent, params.workspaceID, err)
		return nil, err
	}
	// Agent Runtime owns the executable tool registry. Build the run contract
	// from the agent it accepted, rather than the local projection we sent, so
	// allowed_tools cannot race or drift from the runtime's stored definition.
	startReq, err := runtimeStartRunRequest(run, params.agent, *registeredRuntimeAgent)
	if err != nil {
		s.failRunStart(ctx, run, params.agent, params.workspaceID, err)
		return nil, err
	}
	// A command-bar plan step joins its plan's run group (top-level field;
	// metadata.parent_run_id keeps its existing meaning).
	if groupID := commandBarRunGroupFromContext(ctx); groupID != "" {
		startReq.GroupID = groupID
	}
	if auditActorID := s.auditActorIDForRun(ctx, run); auditActorID != "" {
		startReq.Metadata["audit_actor_id"] = auditActorID
	}
	resolvedMCP := &ExternalMCPResolvedRun{}
	selectedExternalTools := make([]string, 0)
	for _, tool := range registeredRuntimeAgent.AllowedTools {
		tool = strings.TrimSpace(tool)
		if isExternalMCPAlias(tool) && (len(startReq.AllowedTools) == 0 || slices.Contains(startReq.AllowedTools, tool)) {
			selectedExternalTools = append(selectedExternalTools, tool)
		}
	}
	if params.targetType == supportPreviewTarget || isSupportInvestigationRun(run) {
		selectedExternalTools = nil
	}
	if len(selectedExternalTools) > 0 {
		if s.externalMCPService == nil {
			err := fmt.Errorf("agent has external MCP tools but external MCP is not configured")
			s.failRunStart(ctx, run, params.agent, params.workspaceID, err)
			return nil, err
		}
		optional := optionalAskConnections(run, params.agent)
		resolvedMCP, err = s.externalMCPService.resolveRunAttachments(ctx, params.workspaceID, selectedExternalTools, optional)
		if err == nil && liveSupport {
			// A catalog refresh during registration may have changed a tool's access.
			err = validateSupportMCPAttachments(resolvedMCP)
		}
		if err != nil {
			s.failRunStart(ctx, run, params.agent, params.workspaceID, err)
			return nil, err
		}
		startReq.MCPServers = resolvedMCP.Servers
		if optional {
			if err := s.configureAskConnections(ctx, run, &startReq, resolvedMCP); err != nil {
				s.failRunStart(ctx, run, params.agent, params.workspaceID, err)
				return nil, err
			}
		}
	}
	// Registration and external tool resolution may involve network waits.
	// Recheck revocation before submission; the post-bind check closes the
	// remaining race while StartRun is in flight.
	if credential != nil {
		if err := s.recheckRunAISelection(ctx, run, derefString(params.actorID)); err != nil {
			s.failRunStart(ctx, run, params.agent, params.workspaceID, err)
			return nil, err
		}
	}
	if err := s.requireRunLaunchable(ctx, run); err != nil {
		_ = s.markAgentIdle(ctx, params.workspaceID, params.agent.ID)
		return nil, err
	}
	bindRuntimeRunModel(&startReq, *registeredRuntimeAgent, selectedModel, credential)
	runtimeRun, err := runtimeLauncher.StartRun(ctx, startReq)
	if err != nil && shouldRetryAgentRuntimeStart(err) {
		slog.WarnContext(ctx, "retrying agent runtime start after transient failure", "error", err, "run_id", run.ID, "agent_id", params.agent.ID)
		runtimeRun, err = runtimeLauncher.StartRun(ctx, startReq)
	}
	if err != nil {
		s.failRunStart(ctx, run, params.agent, params.workspaceID, err)
		return nil, err
	}
	if runtimeRun == nil || strings.TrimSpace(runtimeRun.ID) == "" {
		err := fmt.Errorf("agent runtime returned empty run id")
		s.failRunStart(ctx, run, params.agent, params.workspaceID, err)
		return nil, err
	}
	run.ExternalRuntime = strPtr(agentRuntimeName)
	run.ExternalRuntimeID = strPtr(strings.TrimSpace(runtimeRun.ID))
	bound, err := s.runRepo.BindExternalRuntimeIfActive(ctx, run.WorkspaceID, run.ID, agentRuntimeName, strings.TrimSpace(runtimeRun.ID))
	if err != nil {
		_, _ = s.agentRuntimeClient.CancelRun(ctx, strings.TrimSpace(runtimeRun.ID))
		s.failRunStart(ctx, run, params.agent, params.workspaceID, err)
		return nil, err
	}
	if !bound {
		_, _ = s.agentRuntimeClient.CancelRun(ctx, strings.TrimSpace(runtimeRun.ID))
		_ = s.markAgentIdle(ctx, params.workspaceID, params.agent.ID)
		return nil, fmt.Errorf("agent run %s was cancelled during runtime admission", run.ID)
	}
	if len(resolvedMCP.Bindings) > 0 {
		if err := s.externalMCPService.PersistRunBindings(ctx, run.ID, strings.TrimSpace(runtimeRun.ID), resolvedMCP.Bindings); err != nil {
			if s.agentRuntimeClient != nil {
				_, _ = s.agentRuntimeClient.CancelRun(ctx, strings.TrimSpace(runtimeRun.ID))
			}
			s.failRunStart(ctx, run, params.agent, params.workspaceID, err)
			return nil, err
		}
	}
	if s.runMessageRepo != nil && run.DockChatID != nil {
		if err := s.runMessageRepo.UpdatePendingDeliveryByRun(ctx, run.WorkspaceID, run.ID, "sent"); err != nil {
			_, _ = s.agentRuntimeClient.CancelRun(ctx, strings.TrimSpace(runtimeRun.ID))
			s.failRunStart(ctx, run, params.agent, params.workspaceID, err)
			return nil, err
		}
	}
	// Bind first, then recheck: a disconnect racing admission must revoke this run.
	if credential != nil {
		if err := s.recheckRunAISelection(ctx, run, derefString(params.actorID)); err != nil {
			revokeErr := s.aiConnections.runtime.RevokeRunModelCredential(ctx, runtimeRun.ID)
			_, cancelErr := s.agentRuntimeClient.CancelRun(ctx, runtimeRun.ID)
			if revokeErr != nil || cancelErr != nil {
				slog.ErrorContext(ctx, "failed to stop run after AI connection revocation", "run_id", run.ID)
			}
			s.failRunStart(ctx, run, params.agent, params.workspaceID, ErrAIConnection)
			return nil, ErrAIConnection
		}
	}
	source := "automation"
	if run.TriggeredByUserID != nil {
		source = "api"
	}
	s.trackProductEvent(ctx, ProductAnalyticsEvent{
		SemanticKey: "agent_run_started:" + run.ID, UserID: derefString(run.TriggeredByUserID),
		WorkspaceID: run.WorkspaceID, Name: "agent_run_started", Source: source, OccurredAt: run.CreatedAt,
		Attributes: map[string]any{"entity_id": run.ID, "agent_id": run.AgentID, "target_type": run.TargetType, "target_id": run.TargetID, "runtime_kind": run.RuntimeKind, "invocation_mode": run.InvocationMode, "module": "automation"},
	})
	return run, nil
}

func (s *AgentService) requireRunLaunchable(ctx context.Context, run *model.AgentRun) error {
	if run == nil {
		return fmt.Errorf("agent run is unavailable before runtime admission")
	}
	current, err := s.runRepo.GetByID(ctx, run.WorkspaceID, run.ID)
	if err != nil {
		return fmt.Errorf("recheck agent run before runtime admission: %w", err)
	}
	if current == nil || !model.IsAgentRunActiveStatus(current.Status) {
		return fmt.Errorf("agent run %s is no longer active; runtime admission cancelled", run.ID)
	}
	return nil
}

func (s *AgentService) auditActorIDForRun(ctx context.Context, run *model.AgentRun) string {
	if run == nil {
		return ""
	}
	if actorID := strings.TrimSpace(derefString(run.TriggeredByUserID)); actorID != "" {
		return actorID
	}
	if actorID := s.agentVersionCreatorForRun(ctx, run); actorID != "" {
		return actorID
	}
	// An event or schedule fires a flow with no user, and a template-installed
	// agent has no authored version. Attribute the run's writes to the person
	// who set up the flow so tools that record an author do not fail.
	if actorID := s.ruleCreatorForRun(ctx, run); actorID != "" {
		return actorID
	}
	// Built-in triggers start system agents with no user, version author, or
	// rule; fall back to the workspace owner so author columns stay valid.
	return s.workspaceOwnerID(ctx, run.WorkspaceID)
}

func (s *AgentService) ruleCreatorForRun(ctx context.Context, run *model.AgentRun) string {
	ruleID := runInputRuleID(run.Input)
	if s == nil || s.ruleEngine == nil || ruleID == "" {
		return ""
	}
	rule, err := s.ruleEngine.GetRule(ctx, run.WorkspaceID, ruleID)
	if err != nil || rule == nil {
		return ""
	}
	return strings.TrimSpace(derefString(rule.CreatedBy))
}

// workspaceOwnerID returns the workspace owner's user ID, or "" when unknown.
func (s *AgentService) workspaceOwnerID(ctx context.Context, workspaceID string) string {
	if s == nil || s.workspaceRepo == nil || strings.TrimSpace(workspaceID) == "" {
		return ""
	}
	workspace, err := s.workspaceRepo.GetByID(ctx, strings.TrimSpace(workspaceID))
	if err != nil {
		slog.WarnContext(ctx, "resolve workspace owner", "error", err, "workspace_id", workspaceID)
		return ""
	}
	if workspace == nil {
		return ""
	}
	return strings.TrimSpace(workspace.OwnerID)
}

// runInputRuleID returns the automation rule that started a run, if any.
func runInputRuleID(raw []byte) string {
	var input model.AgentRunInputPayload
	if err := json.Unmarshal(raw, &input); err != nil || input.Trigger == nil {
		return ""
	}
	return strings.TrimSpace(derefString(input.Trigger.RuleID))
}

func (s *AgentService) agentVersionCreatorForRun(ctx context.Context, run *model.AgentRun) string {
	if s == nil || s.agentRepo == nil || run.AgentVersionID == nil || strings.TrimSpace(*run.AgentVersionID) == "" {
		return ""
	}
	versionRepo := agentVersionRepoFromAgentRepo(s.agentRepo)
	if versionRepo == nil {
		return ""
	}
	version, err := versionRepo.GetByID(ctx, run.WorkspaceID, run.AgentID, strings.TrimSpace(*run.AgentVersionID))
	if err != nil {
		slog.WarnContext(ctx, "resolve agent run audit actor", "error", err, "workspace_id", run.WorkspaceID, "run_id", run.ID, "agent_id", run.AgentID)
		return ""
	}
	if version == nil {
		return ""
	}
	return strings.TrimSpace(derefString(version.CreatedBy))
}

func (s *AgentService) failRunStart(ctx context.Context, run *model.AgentRun, agent *model.Agent, workspaceID string, startErr error) {
	if run == nil {
		return
	}
	errMsg := "failed to start"
	if startErr != nil {
		errMsg = startErr.Error()
	}
	now := time.Now()
	run.Status = model.AgentRunStatusFailed
	run.PauseReason = model.AgentRunPauseReasonNone
	run.CompletedAt = &now
	run.ErrorMessage = &errMsg
	run.ExecutionStage = strPtr("failed_to_start")
	if metering, ok := agentRunMeteringContext(run); ok && s.aiUsageMeter != nil && s.aiUsageMeter.usage != nil && metering.ReservationID != "" {
		if err := s.aiUsageMeter.usage.Fail(ctx, metering.ReservationID); err != nil {
			slog.ErrorContext(ctx, "release AI usage reservation after agent start failure", "run_id", run.ID, "error", err)
		}
	}
	_ = s.runRepo.Update(ctx, run)
	if s.runMessageRepo != nil && run.DockChatID != nil {
		_ = s.runMessageRepo.UpdatePendingDeliveryByRun(ctx, run.WorkspaceID, run.ID, "failed")
	}
	if agent != nil && s.agentRepo != nil {
		_ = s.markAgentIdle(ctx, workspaceID, agent.ID)
	}
}

func (s *AgentService) requireRunnableAgent(ctx context.Context, workspaceID, agentID, targetType string) (*model.Agent, error) {
	agent, err := s.agentRepo.GetByID(ctx, workspaceID, agentID)
	if err != nil || agent == nil {
		return nil, ErrAssignedAgentNotFound
	}
	normalizeAgentRecord(agent)
	if err := s.validateAndMaterializeAgentSkills(ctx, agent); err != nil {
		return nil, err
	}
	if err := validateAgentTarget(agent, targetType); err != nil {
		return nil, err
	}
	if err := s.requireActiveExternalA2AConnection(ctx, workspaceID, agent); err != nil {
		return nil, err
	}
	if !agent.IsSystem && s.entitlementSvc != nil {
		if err := s.entitlementSvc.RequireFeature(ctx, workspaceID, EntitlementFeatureCustomAgents); err != nil {
			return nil, err
		}
	}
	return agent, nil
}

func (s *AgentService) ValidateTemplateAgent(ctx context.Context, agent *model.Agent) error {
	if agent == nil {
		return fmt.Errorf("agent is required")
	}
	normalizeAgentRecord(agent)
	if err := s.validateAndMaterializeAgentSkills(ctx, agent); err != nil {
		return err
	}
	if err := validateRuntimeForAgent(agent); err != nil {
		return err
	}
	if err := validateTriggerModeForAgent(agent.TriggerMode, agent); err != nil {
		return err
	}
	return nil
}

// ValidateRunnableTargetAgent validates that an agent can run for the target type and team.
func (s *AgentService) ValidateRunnableTargetAgent(ctx context.Context, workspaceID, agentID, targetType string, targetTeamID *string) error {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return fmt.Errorf("agent_id is required")
	}
	agent, err := s.requireRunnableAgent(ctx, workspaceID, agentID, targetType)
	if err != nil {
		return err
	}
	return validateAgentTeamScope(agent, targetType, targetTeamID)
}

func (s *AgentService) markAgentIdle(ctx context.Context, workspaceID, agentID string) error {
	agent, err := s.agentRepo.GetByID(ctx, workspaceID, agentID)
	if err != nil || agent == nil {
		return err
	}
	agent.Status = "idle"
	agent.ActiveTaskID = nil
	return s.agentRepo.Update(ctx, agent)
}

func (s *AgentService) markAgentWorking(ctx context.Context, workspaceID, agentID string, taskID *string) error {
	agent, err := s.agentRepo.GetByID(ctx, workspaceID, agentID)
	if err != nil || agent == nil {
		return err
	}
	agent.Status = "working"
	agent.ActiveTaskID = taskID
	return s.agentRepo.Update(ctx, agent)
}

func (s *AgentService) publishSimpleEvent(action, entity, entityID, workspaceID, actorID string) {
	if s.wsPublisher == nil {
		return
	}
	s.wsPublisher.Publish(websocket.Event{
		Action:      action,
		Entity:      entity,
		EntityID:    entityID,
		WorkspaceID: workspaceID,
		ActorID:     actorID,
	})
}

func (s *AgentService) publishRunEvent(run *model.AgentRun, actorID string) {
	if s.wsPublisher == nil {
		return
	}
	status, pauseReason := model.NormalizeAgentRunStatus(run.Status, run.PauseReason, run.ApprovalState, run.ExecutionStage)
	data, _ := json.Marshal(map[string]string{
		"agent_id":     run.AgentID,
		"status":       status,
		"pause_reason": pauseReason,
	})
	event := websocket.Event{
		Action:      "updated",
		Entity:      "agent_run",
		EntityID:    run.ID,
		WorkspaceID: run.WorkspaceID,
		ActorID:     actorID,
		ParentType:  run.TargetType,
		ParentID:    run.TargetID,
		Data:        data,
	}
	s.wsPublisher.Publish(event)
	s.publishCodingSessionUpdated(run, actorID)
}

func (s *AgentService) publishRunMessageEvent(run *model.AgentRun, message *model.AgentRunMessage, actorID string) {
	if run != nil && run.TargetType == supportPreviewTarget {
		return
	}

	if s.wsPublisher == nil || run == nil || message == nil {
		return
	}
	data, _ := json.Marshal(message)
	s.wsPublisher.Publish(websocket.Event{
		Action:      "created",
		Entity:      "agent_run_message",
		EntityID:    message.ID,
		WorkspaceID: run.WorkspaceID,
		ActorID:     actorID,
		ParentType:  "agent_run",
		ParentID:    run.ID,
		Data:        data,
	})
	s.publishCodingSessionMessageEvent(run, message, actorID)
}

func (s *AgentService) logTargetAgentRunActivity(ctx context.Context, run *model.AgentRun, actorID, action string, extra map[string]interface{}) {
	if s == nil || s.activitySvc == nil || run == nil {
		return
	}
	entityType := strings.TrimSpace(run.TargetType)
	if entityType != "task" && entityType != "epic" {
		return
	}
	entityID := strings.TrimSpace(run.TargetID)
	if entityID == "" {
		return
	}

	var agent *model.Agent
	if s.agentRepo != nil {
		loaded, err := s.agentRepo.GetByID(ctx, run.WorkspaceID, run.AgentID)
		if err == nil {
			agent = loaded
		}
	}
	metadata := agentRunActivityMetadata(agent, run, action)
	for key, value := range extra {
		metadata[key] = value
	}

	_ = s.activitySvc.Log(ctx, run.WorkspaceID, entityType, entityID, strPtr(actorID), "updated", strPtr("agent_run"), nil, strPtr(action), metadata)
}

func initialAgentRunContext(run *model.AgentRun) string {
	if run == nil || len(run.Input) == 0 {
		return ""
	}
	var input model.AgentRunInputPayload
	if err := json.Unmarshal(run.Input, &input); err != nil {
		return ""
	}
	return strings.TrimSpace(input.AdditionalContext)
}

func (s *AgentService) createRunMessage(ctx context.Context, run *model.AgentRun, role, messageType, content, actorUserID string) (*model.AgentRunMessage, error) {
	return s.createRunMessageWithClientID(ctx, run, role, messageType, content, actorUserID, "")
}

func (s *AgentService) createRunMessageWithClientID(ctx context.Context, run *model.AgentRun, role, messageType, content, actorUserID, clientMessageID string) (*model.AgentRunMessage, error) {
	if s.runMessageRepo == nil {
		return nil, fmt.Errorf("run messages are not configured")
	}
	sequenceNo, err := s.runMessageRepo.NextSequence(ctx, run.WorkspaceID, run.ID)
	if err != nil {
		return nil, err
	}
	deliveryStatus := "sent"
	if strings.TrimSpace(clientMessageID) != "" {
		deliveryStatus = "pending"
	}
	message := &model.AgentRunMessage{
		WorkspaceID:     run.WorkspaceID,
		RunID:           run.ID,
		DockChatID:      run.DockChatID,
		ClientMessageID: stringPtrIfNotEmpty(clientMessageID),
		DeliveryStatus:  deliveryStatus,
		ActorUserID:     stringPtrIfNotEmpty(actorUserID),
		Role:            role,
		Content:         content,
		MessageType:     messageType,
		SequenceNo:      sequenceNo,
	}
	if err := s.runMessageRepo.Create(ctx, message); err != nil {
		return nil, err
	}
	s.publishRunMessageEvent(run, message, run.AgentID)
	return message, nil
}

func resolveInvocationMode(agent *model.Agent) string {
	if agent == nil {
		return model.InvocationModeAutonomous
	}
	normalizeAgentRecord(agent)
	return agent.DefaultInvocationMode
}

func (s *AgentService) saveArtifact(ctx context.Context, run *model.AgentRun, artifactType, format, content string, seqNo int) error {
	artifact := &model.AgentRunArtifact{
		WorkspaceID:   run.WorkspaceID,
		RunID:         run.ID,
		ArtifactType:  artifactType,
		Format:        format,
		StorageMode:   "inline",
		InlineContent: &content,
		Metadata:      json.RawMessage("{}"),
		SequenceNo:    seqNo,
	}
	return s.artifactRepo.Create(ctx, artifact)
}

func (s *AgentService) saveJSONArtifact(ctx context.Context, run *model.AgentRun, artifactType, format string, payload any) error {
	if s.artifactRepo == nil || run == nil {
		return nil
	}
	content, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal artifact %s: %w", artifactType, err)
	}
	seqNo, err := s.artifactRepo.NextSequence(ctx, run.WorkspaceID, run.ID)
	if err != nil {
		return err
	}
	artifact := &model.AgentRunArtifact{
		WorkspaceID:   run.WorkspaceID,
		RunID:         run.ID,
		ArtifactType:  artifactType,
		Format:        format,
		StorageMode:   "inline",
		InlineContent: strPtr(string(content)),
		Metadata:      json.RawMessage("{}"),
		SequenceNo:    seqNo,
	}
	return s.artifactRepo.Create(ctx, artifact)
}

func (s *AgentService) pushVisitorConversationRefresh(ctx context.Context, workspaceID string, conversation *model.SupportConversation) {
	if conversation == nil || conversation.AnonymousID == nil || strings.TrimSpace(*conversation.AnonymousID) == "" {
		return
	}
	conversations, err := s.conversationRepo.ListByAnonymousID(ctx, workspaceID, *conversation.AnonymousID)
	if err != nil {
		slog.ErrorContext(ctx, "failed to refresh visitor conversations after support reply", "workspace_id", workspaceID, "conversation_id", conversation.ID, "error", err)
		return
	}
	if conversations == nil {
		conversations = []model.SupportConversation{}
	}
	listJSON, _ := json.Marshal(map[string]any{"conversations": model.PublicWidgetConversations(conversations)})
	s.wsPublisher.Publish(websocket.Event{
		Action:      "updated",
		Entity:      "support_visitor_conversations",
		EntityID:    *conversation.AnonymousID,
		WorkspaceID: workspaceID,
		Data:        listJSON,
	})
}

func stringOrDefault(value *string, fallback string) string {
	if value == nil || strings.TrimSpace(*value) == "" {
		return fallback
	}
	return *value
}

func mustJSONStringSlice(values []string) json.RawMessage {
	trimmed := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		trimmed = append(trimmed, value)
	}
	if len(trimmed) == 0 {
		return json.RawMessage("[]")
	}
	payload, err := json.Marshal(trimmed)
	if err != nil {
		return json.RawMessage("[]")
	}
	return payload
}

func ensureWorkspacePresetAllowedTargets(raw json.RawMessage, fallback []string) json.RawMessage {
	if targets := parseJSONStringSlice(raw); len(targets) > 0 {
		return mustJSONStringSlice(targets)
	}
	if len(fallback) > 0 {
		return mustJSONStringSlice(fallback)
	}
	return mustJSONStringSlice([]string{"task"})
}

func sliceOrPresetJSON(raw json.RawMessage, fallback []string) json.RawMessage {
	if len(raw) > 0 && string(raw) != "null" {
		return normalizeJSONSlice(raw)
	}
	return mustJSONStringSlice(fallback)
}

func (s *AgentService) reconcileStuckRuns(ctx context.Context, runs []model.AgentRun) []model.AgentRun {
	if len(runs) == 0 {
		return runs
	}
	for idx := range runs {
		run := runs[idx]
		if updated := s.reconcileStuckRun(ctx, &run); updated != nil {
			runs[idx] = *updated
		}
	}
	return runs
}

func (s *AgentService) reconcileStuckRun(ctx context.Context, run *model.AgentRun) *model.AgentRun {
	if model.IsLocalAgentRun(run) {
		return run
	}

	// Delegated agent-runtime runs never record a Temporal workflow, so the
	// stale-queued heuristic below (which fails queued runs without a
	// WorkflowID) does not apply; their lifecycle is owned by the runtime
	// projection and its reconciliation sweep.
	if run != nil {
		if _, ok := agentRuntimeRunID(run); ok {
			return run
		}
	}
	if updated := s.reconcileStaleQueuedRun(ctx, run, time.Now()); updated != nil {
		run = updated
	}
	if !shouldFailStuckPostRun(run, time.Now()) {
		return run
	}

	now := time.Now()
	errMsg := "run was marked failed after OpenCode finished but finalization did not reach a terminal state"
	run.Status = "failed"
	run.PauseReason = model.AgentRunPauseReasonNone
	run.CompletedAt = &now
	run.ErrorMessage = &errMsg
	run.ExecutionStage = strPtr("failed")
	run.LastHeartbeatAt = &now
	if err := s.runRepo.UpdateReconciledFailure(ctx, run); err != nil {
		return run
	}
	_ = s.markAgentIdle(ctx, run.WorkspaceID, run.AgentID)
	s.runRepo.Notify(ctx, run)
	model.NormalizeAgentRunPauseState(run)
	return run
}

func (s *AgentService) reconcileStaleQueuedRun(ctx context.Context, run *model.AgentRun, now time.Time) *model.AgentRun {
	if !shouldInspectQueuedRun(run, now) {
		return run
	}
	// Only non-delegated rows reach here (reconcileStuckRun exits early for
	// runtime-mapped runs). With the local executor retired there is nothing
	// that could ever pick this run up.
	return s.failStaleRun(ctx, run, now, "run remained queued but no execution path exists for it")
}

func (s *AgentService) failStaleRun(ctx context.Context, run *model.AgentRun, now time.Time, errMsg string) *model.AgentRun {
	if run == nil || s.runRepo == nil {
		return run
	}
	run.Status = "failed"
	run.PauseReason = model.AgentRunPauseReasonNone
	run.CompletedAt = &now
	run.ErrorMessage = &errMsg
	run.ExecutionStage = strPtr("failed_to_start")
	run.LastHeartbeatAt = &now
	if err := s.runRepo.UpdateReconciledFailure(ctx, run); err != nil {
		slog.WarnContext(ctx, "failed to persist stale run reconciliation", "run_id", run.ID, "error", err)
		return run
	}
	_ = s.markAgentIdle(ctx, run.WorkspaceID, run.AgentID)
	s.runRepo.Notify(ctx, run)
	return run
}

func shouldFailStuckPostRun(run *model.AgentRun, now time.Time) bool {
	if run == nil || run.Status != "running" || !requiresPostRunReconciliation(run.RuntimeKind) {
		return false
	}
	if !isStuckPostRunStage(run.ExecutionStage) {
		return false
	}
	if run.LastHeartbeatAt == nil {
		return true
	}
	return now.Sub(*run.LastHeartbeatAt) > stuckPostRunThreshold
}

func shouldInspectQueuedRun(run *model.AgentRun, now time.Time) bool {
	if run == nil || run.Status != "queued" {
		return false
	}
	return now.Sub(run.CreatedAt) > staleQueuedRunThreshold
}

func isStuckPostRunStage(stage *string) bool {
	switch derefString(stage) {
	case "opencode_finished", "codex_finished", "persisting_changes", "pushing_changes", "finalizing":
		return true
	default:
		return false
	}
}

func requiresPostRunReconciliation(runtimeKind string) bool {
	switch strings.TrimSpace(runtimeKind) {
	case "opencode", "codex":
		return true
	default:
		return false
	}
}

func (s *AgentService) normalizeRunCollection(runs []model.AgentRun) []model.AgentRun {
	for idx := range runs {
		if runs[idx].TargetType == supportPreviewTarget {
			runs[idx].Input = nil
			runs[idx].OutputSummary = nil
			runs[idx].ErrorMessage = nil
		}

		model.NormalizeAgentRunPauseState(&runs[idx])
	}
	return runs
}

// enrichRunTargets populates AgentRun.TargetInfo with a human-readable title
// and (for pm_task) a task_key so UI can surface real identifiers instead of
// raw UUIDs. Unknown target types leave TargetInfo empty; the frontend keeps
// its existing fallback logic.
func (s *AgentService) enrichRunTargets(ctx context.Context, workspaceID string, runs []model.AgentRun) {
	if len(runs) == 0 || workspaceID == "" {
		return
	}
	s.enrichMCPRunAttributions(ctx, workspaceID, runs)

	taskIDs := make([]string, 0, len(runs))
	epicIDs := make([]string, 0, len(runs))
	sprintIDs := make([]string, 0, len(runs))
	objectiveIDs := make([]string, 0, len(runs))
	documentIDs := make([]string, 0, len(runs))
	conversationIDs := make([]string, 0, len(runs))
	contactIDs := make([]string, 0, len(runs))
	companyIDs := make([]string, 0, len(runs))
	dealIDs := make([]string, 0, len(runs))
	seen := make(map[string]struct{}, len(runs))
	for _, run := range runs {
		targetID := strings.TrimSpace(run.TargetID)
		if targetID == "" {
			continue
		}
		targetType := normalizeRunTargetType(run.TargetType)
		seenKey := targetType + ":" + targetID
		if _, ok := seen[seenKey]; ok {
			continue
		}
		seen[seenKey] = struct{}{}
		switch targetType {
		case "task":
			taskIDs = append(taskIDs, targetID)
		case "epic":
			epicIDs = append(epicIDs, targetID)
		case "sprint":
			sprintIDs = append(sprintIDs, targetID)
		case "objective":
			objectiveIDs = append(objectiveIDs, targetID)
		case "document":
			documentIDs = append(documentIDs, targetID)
		case "support_conversation":
			conversationIDs = append(conversationIDs, targetID)
		case "crm_contact":
			contactIDs = append(contactIDs, targetID)
		case "crm_company":
			companyIDs = append(companyIDs, targetID)
		case "crm_deal":
			dealIDs = append(dealIDs, targetID)
		}
	}

	sprintsByID := map[string]model.PMSprint{}
	if len(sprintIDs) > 0 && s.sprintService != nil {
		sprints, err := s.sprintService.ListByIDs(ctx, workspaceID, sprintIDs)
		if err != nil {
			slog.WarnContext(ctx, "enrich run targets: list sprints failed", "error", err, "workspace_id", workspaceID)
		} else {
			sprintsByID = make(map[string]model.PMSprint, len(sprints))
			for _, sprint := range sprints {
				sprintsByID[sprint.ID] = sprint
			}
		}
	}
	objectivesByID := map[string]model.PMObjective{}
	if len(objectiveIDs) > 0 && s.objectiveService != nil {
		objectives, err := s.objectiveService.ListByIDs(ctx, workspaceID, objectiveIDs)
		if err != nil {
			slog.WarnContext(ctx, "enrich run targets: list objectives failed", "error", err, "workspace_id", workspaceID)
		} else {
			objectivesByID = make(map[string]model.PMObjective, len(objectives))
			for _, objective := range objectives {
				objectivesByID[objective.ID] = objective
			}
		}
	}

	tasksByID := map[string]model.PMTask{}
	var workspaceKey string
	if len(taskIDs) > 0 && s.taskRepo != nil {
		tasks, err := s.taskRepo.ListByIDs(ctx, workspaceID, taskIDs)
		if err != nil {
			slog.WarnContext(ctx, "enrich run targets: list tasks failed", "error", err, "workspace_id", workspaceID)
		} else {
			tasksByID = make(map[string]model.PMTask, len(tasks))
			for _, task := range tasks {
				tasksByID[task.ID] = task
			}
			if s.taskService != nil && len(tasksByID) > 0 {
				workspaceKey = s.taskService.GetWorkspaceKey(ctx, workspaceID)
			}
		}
	}

	epicsByID := map[string]model.PMEpic{}
	if len(epicIDs) > 0 && s.epicRepo != nil {
		epics, err := s.epicRepo.ListByIDs(ctx, workspaceID, epicIDs)
		if err != nil {
			slog.WarnContext(ctx, "enrich run targets: list epics failed", "error", err, "workspace_id", workspaceID)
		} else {
			epicsByID = make(map[string]model.PMEpic, len(epics))
			for _, epic := range epics {
				epicsByID[epic.ID] = epic
			}
		}
	}

	documentsByID := map[string]model.DocsDocument{}
	if len(documentIDs) > 0 && s.docsDocumentRepo != nil {
		docs, err := s.docsDocumentRepo.ListByIDs(ctx, workspaceID, documentIDs)
		if err != nil {
			slog.WarnContext(ctx, "enrich run targets: list documents failed", "error", err, "workspace_id", workspaceID)
		} else {
			documentsByID = make(map[string]model.DocsDocument, len(docs))
			for _, doc := range docs {
				documentsByID[doc.ID] = doc
			}
		}
	}

	conversationsByID := map[string]model.SupportConversation{}
	if len(conversationIDs) > 0 && s.conversationRepo != nil {
		conversations, err := s.conversationRepo.ListByIDs(ctx, workspaceID, conversationIDs, "", model.RoleOwner)
		if err != nil {
			slog.WarnContext(ctx, "enrich run targets: list support conversations failed", "error", err, "workspace_id", workspaceID)
		} else {
			conversationsByID = make(map[string]model.SupportConversation, len(conversations))
			for _, conversation := range conversations {
				conversationsByID[conversation.ID] = conversation
			}
		}
	}

	contactsByID := map[string]model.CRMContact{}
	if len(contactIDs) > 0 && s.crmContactRepo != nil {
		contacts, err := s.crmContactRepo.ListByIDs(ctx, workspaceID, contactIDs)
		if err != nil {
			slog.WarnContext(ctx, "enrich run targets: list crm contacts failed", "error", err, "workspace_id", workspaceID)
		} else {
			contactsByID = make(map[string]model.CRMContact, len(contacts))
			for _, contact := range contacts {
				contactsByID[contact.ID] = contact
			}
		}
	}

	companiesByID := map[string]model.CRMCompany{}
	if len(companyIDs) > 0 && s.crmCompanyRepo != nil {
		companies, err := s.crmCompanyRepo.ListByIDs(ctx, workspaceID, companyIDs)
		if err != nil {
			slog.WarnContext(ctx, "enrich run targets: list crm companies failed", "error", err, "workspace_id", workspaceID)
		} else {
			for _, company := range companies {
				companiesByID[company.ID] = company
			}
		}
	}

	dealsByID := map[string]model.CRMDeal{}
	if len(dealIDs) > 0 && s.crmDealRepo != nil {
		deals, err := s.crmDealRepo.ListByIDs(ctx, workspaceID, dealIDs)
		if err != nil {
			slog.WarnContext(ctx, "enrich run targets: list crm deals failed", "error", err, "workspace_id", workspaceID)
		} else {
			dealsByID = make(map[string]model.CRMDeal, len(deals))
			for _, deal := range deals {
				dealsByID[deal.ID] = deal
			}
		}
	}

	for idx := range runs {
		run := &runs[idx]
		targetType := normalizeRunTargetType(run.TargetType)
		targetID := strings.TrimSpace(run.TargetID)
		if targetID == "" {
			continue
		}
		info := &model.AgentRunTarget{
			TargetType: run.TargetType,
			TargetID:   run.TargetID,
		}
		switch targetType {
		case "task":
			task, ok := tasksByID[targetID]
			if !ok {
				continue
			}
			info.Title = task.Name
			if workspaceKey != "" {
				info.TaskKey = model.FormatTaskKey(workspaceKey, task.DisplayID)
			}
		case "epic":
			epic, ok := epicsByID[targetID]
			if !ok {
				continue
			}
			info.Title = epic.Name
		case "sprint":
			sprint, ok := sprintsByID[targetID]
			if !ok {
				continue
			}
			info.Title = sprint.Name
		case "objective":
			objective, ok := objectivesByID[targetID]
			if !ok {
				continue
			}
			info.Title = objective.Name
		case "document":
			doc, ok := documentsByID[targetID]
			if !ok {
				continue
			}
			info.Title = doc.Title
		case "support_conversation":
			conversation, ok := conversationsByID[targetID]
			if !ok {
				continue
			}
			info.Title = conversation.Subject
		case "crm_contact":
			contact, ok := contactsByID[targetID]
			if !ok {
				continue
			}
			info.Title = crmContactDisplayName(&contact)
		case "crm_company":
			company, ok := companiesByID[targetID]
			if !ok {
				continue
			}
			info.Title = company.Name
		case "crm_deal":
			deal, ok := dealsByID[targetID]
			if !ok {
				continue
			}
			info.Title = deal.Name
		default:
			continue
		}
		run.TargetInfo = info
	}
}

func (s *AgentService) enrichMCPRunAttributions(ctx context.Context, workspaceID string, runs []model.AgentRun) {
	if s.mcpRepo == nil || len(runs) == 0 {
		return
	}
	runIDs := make([]string, 0, len(runs))
	for idx := range runs {
		runIDs = append(runIDs, runs[idx].ID)
	}
	attributions, err := s.mcpRepo.ListRunAttributions(ctx, workspaceID, runIDs)
	if err != nil {
		slog.WarnContext(ctx, "load MCP run attributions", "workspace_id", workspaceID, "error", err)
		return
	}
	byRunID := make(map[string]*model.MCPAgentRunAttribution, len(attributions))
	for idx := range attributions {
		attribution := attributions[idx]
		byRunID[attribution.RunID] = &attribution
	}
	for idx := range runs {
		runs[idx].MCPAttribution = byRunID[runs[idx].ID]
	}
}

func normalizeRunTargetType(targetType string) string {
	switch strings.TrimSpace(targetType) {
	case "task", "pm_task":
		return "task"
	case "doc":
		return "document"
	default:
		return strings.TrimSpace(targetType)
	}
}

func validateRuntimeKind(runtimeKind string) error {
	switch runtimeKind {
	case "native_sdk":
		return nil
	default:
		return fmt.Errorf("runtime_kind must be native_sdk")
	}
}

func validateSupportedModes(runtimeKind string, modes []string) ([]string, error) {
	allowed := supportedModesForRuntime(runtimeKind)
	if len(modes) == 0 {
		return allowed, nil
	}
	seen := make(map[string]struct{}, len(modes))
	normalized := make([]string, 0, len(modes))
	for _, mode := range modes {
		trimmed := strings.TrimSpace(mode)
		if trimmed == "" {
			continue
		}
		if !slices.Contains(allowed, trimmed) {
			return nil, fmt.Errorf("supported_mode %q is not valid for runtime_kind %q", trimmed, runtimeKind)
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		normalized = append(normalized, trimmed)
	}
	if len(normalized) == 0 {
		return nil, fmt.Errorf("supported_modes must include at least one mode")
	}
	return normalized, nil
}

func validateTriggerMode(triggerMode string) error {
	switch triggerMode {
	case "manual", "auto_on_assignment", "auto_on_event":
		return nil
	default:
		return fmt.Errorf("trigger_mode must be one of manual, auto_on_assignment, auto_on_event")
	}
}

func strPtr(s string) *string {
	return &s
}

func validateAgentTeamScope(agent *model.Agent, targetType string, targetTeamID *string) error {
	teamIDs := agentTeamIDsForScope(agent)
	if len(teamIDs) == 0 {
		return nil
	}
	actualTargetTeamID := strings.TrimSpace(derefString(targetTeamID))
	if actualTargetTeamID == "" {
		return agentRunPreconditionError(ErrAgentRunTargetNotAllowed, "agent is restricted to team %s and cannot run on workspace-scoped %s targets", strings.Join(teamIDs, ","), targetType)
	}
	if !slices.Contains(teamIDs, actualTargetTeamID) {
		return agentRunPreconditionError(ErrAgentRunTargetNotAllowed, "agent is restricted to team %s and cannot run on %s targets for team %s", strings.Join(teamIDs, ","), targetType, actualTargetTeamID)
	}
	return nil
}

func validateAgentTeamScopes(agent *model.Agent, targetType string, targetTeamIDs []string) error {
	teamIDs := agentTeamIDsForScope(agent)
	if len(teamIDs) == 0 {
		return nil
	}
	for _, targetTeamID := range normalizeServiceTeamIDs(targetTeamIDs) {
		if slices.Contains(teamIDs, targetTeamID) {
			return nil
		}
	}
	if len(targetTeamIDs) == 0 {
		return agentRunPreconditionError(ErrAgentRunTargetNotAllowed, "agent is restricted to team %s and cannot run on workspace-scoped %s targets", strings.Join(teamIDs, ","), targetType)
	}
	return agentRunPreconditionError(ErrAgentRunTargetNotAllowed, "agent is restricted to team %s and cannot run on %s targets for teams %s", strings.Join(teamIDs, ","), targetType, strings.Join(normalizeServiceTeamIDs(targetTeamIDs), ","))
}

func resolveCreateAgentTeamIDs(req model.CreateAgentRequest) []string {
	if len(req.TeamIDs) > 0 {
		return normalizeServiceTeamIDs(req.TeamIDs)
	}
	return resolveLegacyAgentTeamIDs(req.TeamID)
}

func resolveLegacyAgentTeamIDs(teamID *string) []string {
	trimmed := strings.TrimSpace(derefString(teamID))
	if trimmed == "" {
		return nil
	}
	return []string{trimmed}
}

func normalizeServiceTeamIDs(teamIDs []string) []string {
	seen := make(map[string]struct{}, len(teamIDs))
	normalized := make([]string, 0, len(teamIDs))
	for _, teamID := range teamIDs {
		teamID = strings.TrimSpace(teamID)
		if teamID == "" {
			continue
		}
		if _, ok := seen[teamID]; ok {
			continue
		}
		seen[teamID] = struct{}{}
		normalized = append(normalized, teamID)
	}
	return normalized
}

func firstTeamIDPtr(teamIDs []string) *string {
	teamIDs = normalizeServiceTeamIDs(teamIDs)
	if len(teamIDs) == 0 {
		return nil
	}
	return strPtr(teamIDs[0])
}

func agentTeamIDsForScope(agent *model.Agent) []string {
	if agent == nil {
		return nil
	}
	teamIDs := normalizeServiceTeamIDs(agent.TeamIDs)
	if len(teamIDs) > 0 {
		return teamIDs
	}
	return resolveLegacyAgentTeamIDs(agent.TeamID)
}

func agentVisibleToActorTeams(agent model.Agent, actorTeamIDs map[string]struct{}) bool {
	teamIDs := agentTeamIDsForScope(&agent)
	if len(teamIDs) == 0 {
		return true
	}
	for _, teamID := range teamIDs {
		if _, ok := actorTeamIDs[teamID]; ok {
			return true
		}
	}
	return false
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (s *AgentService) validateModelRouting(agent *model.Agent) error {
	if agent == nil {
		return nil
	}
	if err := s.validateRuntimeProviderCompatibility(agent); err != nil {
		return err
	}
	config, err := parseAndValidateExecutionConfig(agent)
	if err != nil {
		return err
	}
	agent.ExecutionConfig = model.MarshalAgentExecutionConfig(config)
	if isExternalA2AAgent(agent) {
		return nil
	}
	if agent.Provider == nil {
		if agent.Model == nil || strings.TrimSpace(*agent.Model) == "" {
			return nil
		}
		return fmt.Errorf("provider is required when model is set")
	}

	provider := normalizeModelProvider(*agent.Provider)
	if err := validateModelProvider(provider); err != nil {
		return err
	}
	if s.aiProfiles == nil && !s.isModelProviderConfigured(provider) {
		switch provider {
		case model.AgentModelProviderAnthropic:
			return fmt.Errorf("provider anthropic is not configured (missing ANTHROPIC_API_KEY)")
		case model.AgentModelProviderOpenAI:
			return fmt.Errorf("provider openai is not configured (missing OPENAI_API_KEY)")
		case model.AgentModelProviderOpenRouter:
			return fmt.Errorf("provider openrouter is not configured (missing OPENROUTER_API_KEY)")
		default:
			return fmt.Errorf("provider %s is not configured", provider)
		}
	}
	return nil
}

func (s *AgentService) validateRuntimeProviderCompatibility(agent *model.Agent) error {
	if agent == nil {
		return nil
	}
	if isExternalA2AAgent(agent) {
		if strings.TrimSpace(derefString(agent.Provider)) != "" || strings.TrimSpace(derefString(agent.Model)) != "" || derefString(agent.AIProfileID) != "" {
			return fmt.Errorf("external agents do not use a model, provider, or AI profile")
		}
		return nil
	}
	if agent.RuntimeKind != "" && agent.RuntimeKind != "native_sdk" {
		return fmt.Errorf("runtime_kind must be native_sdk")
	}
	return nil
}

func (s *AgentService) isModelProviderConfigured(provider string) bool {
	switch normalizeModelProvider(provider) {
	case model.AgentModelProviderAnthropic:
		return strings.TrimSpace(s.anthropicAPIKey) != ""
	case model.AgentModelProviderOpenAI:
		return strings.TrimSpace(s.openAIAPIKey) != ""
	case model.AgentModelProviderOpenRouter:
		return strings.TrimSpace(s.openRouterAPIKey) != ""
	default:
		return false
	}
}
