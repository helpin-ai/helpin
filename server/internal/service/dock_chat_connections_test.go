package service

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestOptionalAskConnections(t *testing.T) {
	agent := &model.Agent{PresetKey: model.AgentPresetAskAgent}
	run := &model.AgentRun{ID: "run", WorkspaceID: "ws", TargetType: "workspace", TargetID: "ws", DockChatID: strPtr("chat")}
	standalone := &model.AgentRun{WorkspaceID: "ws", TargetType: "workspace", TargetID: "ws"}
	if !optionalAskConnections(run, agent) || optionalAskConnections(run, &model.Agent{}) || optionalAskConnections(standalone, agent) {
		t.Fatal("only a workspace Ask chat can opt into optional startup")
	}
	run.Input, _ = json.Marshal(model.AgentRunInputPayload{AllowedTools: flowBuilderTools()})
	if optionalAskConnections(run, agent) {
		t.Fatal("flow builder tools must be required")
	}
}

func TestOptionalAskConnectionsAdmissionAndRecovery(t *testing.T) {
	run := &model.AgentRun{ID: "run", WorkspaceID: "ws", DockChatID: strPtr("chat"), PauseReason: model.AgentRunPauseReasonUserMessage}
	db, err := gorm.Open(sqlite.Open("file:"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`CREATE TABLE external_mcp_servers (id TEXT PRIMARY KEY, workspace_id TEXT, server_name TEXT, status TEXT, enabled BOOLEAN, auth_type TEXT, updated_at DATETIME, access_token_expires_at DATETIME)`,
		`CREATE TABLE external_mcp_tools (id TEXT PRIMARY KEY, workspace_id TEXT, server_id TEXT, runtime_alias TEXT, remote_name TEXT, enabled BOOLEAN)`,
		`CREATE TABLE external_mcp_credentials (server_id TEXT PRIMARY KEY, workspace_id TEXT)`,
		`CREATE TABLE agent_runs (id TEXT PRIMARY KEY, workspace_id TEXT, output_summary BLOB, updated_at DATETIME)`,
		`INSERT INTO agent_runs VALUES ('run','ws','{}',CURRENT_TIMESTAMP)`,
		`INSERT INTO external_mcp_servers VALUES ('1','ws','logs','pending_oauth',true,'oauth',CURRENT_TIMESTAMP,NULL), ('2','ws','repo','connected',true,'none',CURRENT_TIMESTAMP,NULL)`,
		`INSERT INTO external_mcp_tools VALUES ('a','ws','1','mcp__logs__read','read',true), ('b','ws','2','mcp__repo__read','read',true)`,
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	external := &ExternalMCPService{repo: repository.NewExternalMCPRepository(db), cfg: ExternalMCPServiceConfig{Enabled: true}}
	aliases := []string{"mcp__logs__read", "mcp__repo__read"}
	if _, err := external.ResolveRunAttachments(ctx, "ws", aliases); !errors.Is(err, ErrExternalMCPReauthorize) {
		t.Fatalf("required connection: %v", err)
	}
	if _, err := external.resolveRunAttachments(ctx, "ws", []string{"mcp__unknown__read"}, true); err == nil {
		t.Fatal("accepted unknown tool")
	}
	resolved, err := external.resolveRunAttachments(ctx, "ws", aliases, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(resolved.Servers) != 1 || len(resolved.Bindings) != 1 || resolved.Bindings[0].ServerID != "2" {
		t.Fatalf("unexpected bindings: %+v", resolved.Bindings)
	}
	service := &AgentService{runRepo: repository.NewAgentRunRepository(db), externalMCPService: external}
	req := AgentRuntimeStartRunRequest{Metadata: map[string]any{}, AllowedTools: append([]string{"list_tasks"}, aliases...)}
	if err := service.configureAskConnections(ctx, run, &req, resolved); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(req.Metadata["optional_mcp_server_ids"].([]string), []string{"2"}) || !slices.Equal(req.AllowedTools, []string{"list_tasks", "mcp__repo__read"}) {
		t.Fatalf("unexpected selection: %v %v", req.Metadata, req.AllowedTools)
	}
	var summary string
	if err := db.Raw("SELECT output_summary FROM agent_runs WHERE id = 'run'").Row().Scan(&summary); err != nil || !strings.Contains(summary, `"agent_runtime_omitted_mcp_servers":["logs"]`) {
		t.Fatalf("missing warning: %s, %v", summary, err)
	}
	run.OutputSummary = json.RawMessage(summary)
	if restored, err := service.askConnectionRestored(ctx, run); err != nil || restored {
		t.Fatalf("unexpected rotation for unchanged connection: %v, %v", restored, err)
	}
	if err := db.Exec("UPDATE external_mcp_servers SET status = 'connected' WHERE id = '1'").Error; err != nil {
		t.Fatal(err)
	}
	if restored, err := service.askConnectionRestored(ctx, run); err != nil || !restored {
		t.Fatalf("missing rotation after reconnection: %v, %v", restored, err)
	}
	run.OutputSummary = json.RawMessage(`{"agent_runtime_unavailable_mcp_servers":["repo"]}`)
	run.CreatedAt = time.Now().UTC().Add(time.Hour)
	if restored, err := service.askConnectionRestored(ctx, run); err != nil || restored {
		t.Fatalf("unexpected rotation for transient failure: %v, %v", restored, err)
	}
	run.CreatedAt = time.Now().UTC().Add(-time.Hour)
	if restored, err := service.askConnectionRestored(ctx, run); err != nil || !restored {
		t.Fatalf("missing rotation after credential change: %v, %v", restored, err)
	}
	run.PauseReason = model.AgentRunPauseReasonHumanApproval
	if restored, err := service.askConnectionRestored(ctx, run); err != nil || restored {
		t.Fatalf("must preserve a pending approval: %v, %v", restored, err)
	}
	req.AllowedTools = []string{"mcp__logs__read"}
	if err := service.configureAskConnections(ctx, run, &req, resolved); err == nil {
		t.Fatal("empty selection would expose all registered tools")
	}
}

func TestAgentRuntimeProjectionAskConnectionWarning(t *testing.T) {
	run := &model.AgentRun{ID: "host", DockChatID: strPtr("chat"), Status: model.AgentRunStatusRunning, OutputSummary: json.RawMessage(`{"agent_runtime_omitted_mcp_servers":["calendar"]}`)}
	repo := &fakeAgentRuntimeProjectionRunRepo{byID: map[string]*model.AgentRun{run.ID: run}}
	svc := &AgentRuntimeProjectionService{runRepo: repo, now: time.Now}
	event := AgentRuntimeEventEnvelope{HostRunID: run.ID, RunID: "runtime", Type: "mcp.tools_unavailable", Data: map[string]any{"servers": []map[string]any{
		{"server_name": "logs", "reason": "server_unavailable", "tools": []string{"private"}},
		{"server_name": "logs", "reason": "server_unavailable"},
		{"server_name": "other", "tools": []string{"old"}},
		{"server_name": "https://example.com", "reason": "server_unavailable"},
	}}}
	for range 2 {
		if err := svc.ApplyEvent(context.Background(), event); err != nil {
			t.Fatal(err)
		}
	}
	if repo.updates != 1 || !agentRuntimeProjectionJSONRawEqual(run.OutputSummary, json.RawMessage(`{"agent_runtime_omitted_mcp_servers":["calendar"],"agent_runtime_unavailable_mcp_servers":["logs"]}`)) {
		t.Fatalf("updates %d, warning %s", repo.updates, run.OutputSummary)
	}
	run.Status = model.AgentRunStatusPaused
	event.Type = "run.resumed"
	event.Data = nil
	if err := svc.ApplyEvent(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	if !agentRuntimeProjectionJSONRawEqual(run.OutputSummary, json.RawMessage(`{"agent_runtime_omitted_mcp_servers":["calendar"]}`)) {
		t.Fatalf("stale warning %s", run.OutputSummary)
	}
}
