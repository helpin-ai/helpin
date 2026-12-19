package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	agentruntime "github.com/helpin-ai/agent-runtime-go"

	"github.com/helpin-ai/helpin/server/internal/agentcontract"
	"github.com/helpin-ai/helpin/server/internal/commandtools"
	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestAgentRuntimeProviderCatalogIncludesAllCommandTools(t *testing.T) {
	host := NewAgentRuntimeHostService("helpin", nil, nil, nil, nil, nil, nil, nil, nil, nil, NewInternalCommandService(nil, nil, nil, nil, nil, nil, nil, nil), nil)
	catalog, err := host.ListProviderTools()
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]agentruntime.Tool{}
	for _, tool := range catalog.Tools {
		byName[tool.Name] = tool
		if len(tool.SupportedTargetTypes) != 0 {
			t.Fatalf("provider must not publish non-authoritative target metadata: %#v", tool)
		}
	}
	if _, ok := byName["create_collection"]; !ok {
		t.Fatal("create_collection is missing from the provider catalog")
	}
	if _, ok := byName["list_crm_signals"]; !ok {
		t.Fatal("list_crm_signals is missing from the provider catalog")
	}
	if _, ok := byName["list_buyer_signals"]; ok {
		t.Fatal("legacy aliases must not be published")
	}
	for _, tc := range []struct{ name, field, legacy string }{
		{"get_task", "task_id", "task_key"},
		{"get_document_blocks", "format", "include_content"},
		{"list_conversation_messages", "include_attachment_analysis", "attachment_analysis"},
	} {
		var schema struct{ Properties map[string]json.RawMessage }
		if err := json.Unmarshal(byName[tc.name].InputSchema, &schema); err != nil || schema.Properties[tc.field] == nil || schema.Properties[tc.legacy] != nil {
			t.Errorf("%s input schema: %s", tc.name, byName[tc.name].InputSchema)
		}
	}
}

func TestProviderReadErrorsDistinguishInvalidArguments(t *testing.T) {
	env := newPMCommandTestEnv(t)
	host := NewAgentRuntimeHostService("helpin", nil, nil, nil, nil, nil, nil, nil, nil, nil, env.service, nil)
	for _, tc := range []struct{ name, tool, input, correction string }{
		{"bad task reference", "get_task", `{"task_id":"not-a-task"}`, `{"task_id":"USE-488"}`},
		{"conflicting references", "get_task", `{"task_id":"USE-488","task_key":"USE-489"}`, `{"task_id":"USE-488"}`},
		{"bad format", "get_document_blocks", `{"document_id":"d","format":"raw"}`, `{"format":"markdown"}`},
		{"unknown task", "get_task", `{"task_id":"00000000-0000-4000-8000-000000000209"}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := host.CallProviderTool(context.Background(), agentruntime.ProviderToolCallRequest{
				Meta:     agentruntime.CommandExecutionContext{AppID: "helpin", WorkspaceID: env.workspaceID, TargetType: "workspace", TargetID: env.workspaceID},
				ToolName: tc.tool, Input: json.RawMessage(tc.input),
			})
			if err != nil || !result.IsError || len(result.Content) != 1 {
				t.Fatalf("provider error = %#v, %v", result, err)
			}
			if tc.correction == "" {
				if len(result.StructuredContent) != 0 || !strings.Contains(result.Content[0].Text, "not found") {
					t.Fatalf("unexpected lookup error: %+v", result)
				}
			} else if string(result.StructuredContent) != `{"error_code":"invalid_tool_arguments"}` || !strings.Contains(result.Content[0].Text, tc.correction) {
				t.Fatalf("missing argument correction: %+v", result)
			}
		})
	}
}

func TestAgentRuntimeProviderCallRejectsLegacyAlias(t *testing.T) {
	host := NewAgentRuntimeHostService("helpin", nil, nil, nil, nil, nil, nil, nil, nil, nil, NewInternalCommandService(nil, nil, nil, nil, nil, nil, nil, nil), nil)
	result, err := host.CallProviderTool(context.Background(), agentruntime.ProviderToolCallRequest{ToolName: "list_buyer_signals"})
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsError {
		t.Fatalf("legacy alias unexpectedly executed: %#v", result)
	}
}

func TestAgentRuntimeProviderCallReturnsStructuredCommandOutput(t *testing.T) {
	commands := NewInternalCommandService(nil, nil, nil, nil, nil, nil, nil, nil)
	commands.register(InternalCommandDefinition{
		Name: "test.provider_echo",
		Tool: &commandtools.RuntimeToolMetadata{
			CommandName: "test.provider_echo", Alias: "provider_echo", Category: "Test",
			Description: "Echo input.", InputSchema: map[string]any{"type": "object"},
		},
		Execute: func(_ context.Context, _ model.InternalCommandContext, input json.RawMessage) (json.RawMessage, error) {
			return input, nil
		},
	})
	host := NewAgentRuntimeHostService("helpin", nil, nil, nil, nil, nil, nil, nil, nil, nil, commands, nil)
	result, err := host.CallProviderTool(context.Background(), agentruntime.ProviderToolCallRequest{
		ToolName: "provider_echo",
		Input:    json.RawMessage(`{"ok":true}`),
		Meta:     agentruntime.CommandExecutionContext{AppID: "helpin", WorkspaceID: "workspace-1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError || string(result.StructuredContent) != `{"ok":true}` {
		t.Fatalf("unexpected provider result: %#v", result)
	}
}

func TestProviderCatalogValidationChecksUnfilteredToolBlocks(t *testing.T) {
	commands := NewInternalCommandService(nil, nil, nil, nil, nil, nil, nil, nil)
	commands.register(InternalCommandDefinition{
		Name: "test.invalid_tool", Tool: &commandtools.RuntimeToolMetadata{CommandName: "test.invalid_tool"},
		Execute: func(context.Context, model.InternalCommandContext, json.RawMessage) (json.RawMessage, error) {
			return nil, nil
		},
	})
	if err := validateProviderCommandDefinitions(commands); err == nil {
		t.Fatal("expected an empty alias in a non-exposed tool block to fail validation")
	}
}

func TestProviderCatalogValidationRejectsInvalidModelContracts(t *testing.T) {
	executor := func(context.Context, model.InternalCommandContext, json.RawMessage) (json.RawMessage, error) {
		return nil, nil
	}
	tests := map[string]*commandtools.RuntimeToolMetadata{
		"missing schema": {CommandName: "test.invalid_tool", Alias: "invalid_tool"},
		"invalid schema": {CommandName: "test.invalid_tool", Alias: "invalid_tool", InputSchema: map[string]any{"type": "object", "invalid": make(chan int)}},
		"prefixed alias": {CommandName: "test.invalid_tool", Alias: "mcp__helpin__invalid_tool", InputSchema: map[string]any{"type": "object"}},
	}
	for name, metadata := range tests {
		t.Run(name, func(t *testing.T) {
			commands := NewInternalCommandService(nil, nil, nil, nil, nil, nil, nil, nil)
			commands.register(InternalCommandDefinition{Name: "test.invalid_tool", Tool: metadata, Execute: executor})
			if err := validateProviderCommandDefinitions(commands); err == nil {
				t.Fatal("expected invalid model contract to fail validation")
			}
		})
	}
}

func TestBuiltInPresetHelpinToolsResolveAgainstProviderCatalog(t *testing.T) {
	commands := NewInternalCommandService(nil, nil, nil, nil, nil, nil, nil, nil)
	host := NewAgentRuntimeHostService("helpin", nil, nil, nil, nil, nil, nil, nil, nil, nil, commands, nil)
	catalog, err := host.ListProviderTools()
	if err != nil {
		t.Fatal(err)
	}
	providerNames := make(map[string]bool, len(catalog.Tools))
	for _, tool := range catalog.Tools {
		providerNames[tool.Name] = true
	}
	helpinOwned := map[string]bool{}
	for _, metadata := range commandtools.AllRuntimeToolMetadata() {
		helpinOwned[agentcontract.CanonicalToolName(metadata.Alias)] = true
	}
	for _, preset := range agentPresetDefinitions() {
		for _, allowed := range preset.AllowedTools {
			canonical := agentcontract.CanonicalToolName(allowed)
			if helpinOwned[canonical] && !providerNames[canonical] {
				t.Errorf("preset %q allows Helpin tool %q, but the provider catalog does not expose it", preset.Key, canonical)
			}
		}
	}
}

func TestAgentRuntimeProviderSkillEditingContract(t *testing.T) {
	host := NewAgentRuntimeHostService("helpin", nil, nil, nil, nil, nil, nil, nil, nil, nil, NewInternalCommandService(nil, nil, nil, nil, nil, nil, nil, nil), nil)
	catalog, err := host.ListProviderTools()
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]agentruntime.Tool{}
	for _, tool := range catalog.Tools {
		byName[tool.Name] = tool
	}
	for _, name := range []string{"list_workspace_skills", "validate_skill_update", "update_skill"} {
		if _, ok := byName[name]; !ok {
			t.Fatalf("missing live provider tool %s", name)
		}
	}
	var schema struct {
		Properties map[string]any `json:"properties"`
		Required   []string       `json:"required"`
	}
	if err := json.Unmarshal(byName["update_skill"].InputSchema, &schema); err != nil {
		t.Fatal(err)
	}
	if schema.Properties["proposal_id"] == nil || schema.Properties["instructions"] != nil {
		t.Fatal("runtime still advertises unprepared edits")
	}
	if !byName["update_skill"].Mutating || byName["validate_skill_update"].Mutating {
		t.Fatal("approval classification changed")
	}
	if err := json.Unmarshal(byName["list_workspace_skills"].InputSchema, &schema); err != nil {
		t.Fatal(err)
	}
	if schema.Properties["section_heading"] == nil {
		t.Fatal("runtime missing section read schema")
	}
}
