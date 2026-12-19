package service

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// Connections omitted before admission stay absent for the lifetime of the run.
// Runtime discovery runs again each turn, so those warnings clear on resume.
const (
	askOmittedConnections     = "agent_runtime_omitted_mcp_servers"
	askUnavailableConnections = "agent_runtime_unavailable_mcp_servers"
)

func optionalAskConnections(run *model.AgentRun, agent *model.Agent) bool {
	return run != nil && run.DockChatID != nil && *run.DockChatID != "" &&
		run.TargetType == "workspace" && run.TargetID == run.WorkspaceID &&
		agent != nil && normalizePresetKey(agent.PresetKey) == model.AgentPresetAskAgent &&
		!isSlackDockRun(run) && !isFlowBuilderRun(run)
}

func (r *ExternalMCPResolvedRun) omitServer(name string, tools []model.ExternalMCPTool) {
	r.skipped = append(r.skipped, name)
	if r.omittedAliases == nil {
		r.omittedAliases = make(map[string]bool)
	}
	for _, tool := range tools {
		r.omittedAliases[tool.RuntimeAlias] = true
	}
}

func (s *AgentService) configureAskConnections(ctx context.Context, run *model.AgentRun, req *AgentRuntimeStartRunRequest, resolved *ExternalMCPResolvedRun) error {
	if len(resolved.Servers) > 0 {
		ids := make([]string, 0, len(resolved.Servers))
		for _, server := range resolved.Servers {
			ids = append(ids, server.ServerID)
		}
		req.Metadata["optional_mcp_server_ids"] = ids
	}
	if len(resolved.skipped) == 0 {
		return nil
	}
	// Never turn a narrow request into an empty (unrestricted) tool selection.
	req.AllowedTools = slices.DeleteFunc(req.AllowedTools, func(alias string) bool {
		return resolved.omittedAliases[alias]
	})
	if len(req.AllowedTools) == 0 {
		return fmt.Errorf("no available tools for this chat")
	}
	return s.runRepo.UpdateRuntimeSummaryMarker(ctx, run.WorkspaceID, run.ID,
		askOmittedConnections, marshalStringList(resolved.skipped))
}

// A paused run keeps its original connections and credentials. Start a
// successor after a repair, or when an expired token needs refreshing.
func (s *AgentService) askConnectionRestored(ctx context.Context, run *model.AgentRun) (bool, error) {
	// Never replace a run that is waiting for an approval or a specific reply.
	if run.PauseReason != model.AgentRunPauseReasonUserMessage || s.externalMCPService == nil {
		return false, nil
	}
	if !strings.Contains(string(run.OutputSummary), askOmittedConnections) && !strings.Contains(string(run.OutputSummary), askUnavailableConnections) {
		return false, nil
	}
	var summary struct {
		Omitted     []string `json:"agent_runtime_omitted_mcp_servers"`
		Unavailable []string `json:"agent_runtime_unavailable_mcp_servers"`
	}
	if json.Unmarshal(run.OutputSummary, &summary) != nil {
		return false, nil
	}
	return s.externalMCPService.repo.NeedsRunRebind(ctx, run.WorkspaceID, summary.Omitted, summary.Unavailable, run.CreatedAt)
}

// Only pass validated connection names to the chat. Older unavailable-tool
// events describe individual missing tools on an otherwise working server.
func projectUnavailableAskConnections(run *model.AgentRun, event AgentRuntimeEventEnvelope) bool {
	if run.DockChatID == nil {
		return false
	}
	var servers []struct {
		Name   string `json:"server_name"`
		Reason string `json:"reason"`
	}
	if json.Unmarshal(agentRuntimeProjectionMustJSON(event.Data["servers"]), &servers) != nil {
		return false
	}
	var names []string
	for _, server := range servers {
		if server.Reason == "server_unavailable" && server.Name != "" &&
			server.Name == externalMCPServerName(server.Name) && !slices.Contains(names, server.Name) {
			names = append(names, server.Name)
		}
	}
	return len(names) > 0 && setUnavailableAskConnections(run, names)
}

func setUnavailableAskConnections(run *model.AgentRun, names []string) bool {
	if run.DockChatID == nil || (len(names) == 0 && !strings.Contains(string(run.OutputSummary), askUnavailableConnections)) {
		return false
	}
	body := map[string]json.RawMessage{}
	if len(run.OutputSummary) > 0 && json.Unmarshal(run.OutputSummary, &body) != nil {
		return false
	}
	if body == nil {
		body = map[string]json.RawMessage{}
	}
	if len(names) == 0 {
		delete(body, askUnavailableConnections)
	} else {
		body[askUnavailableConnections] = marshalStringList(names)
	}
	payload, err := json.Marshal(body)
	if err != nil || agentRuntimeProjectionJSONRawEqual(run.OutputSummary, payload) {
		return false
	}
	run.OutputSummary = payload
	return true
}
