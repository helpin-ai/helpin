package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/alicebob/miniredis/v2"
	"github.com/helpin-ai/helpin/server/internal/ratelimit"
	"github.com/redis/go-redis/v9"
	"strings"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/service"
)

func TestProtocolToolAnnotationsAreHintsFromDefinition(t *testing.T) {
	tool := protocolTool(service.MCPToolDefinition{
		Name: "create_task", Title: "Create task", Description: "Create a task.",
		InputSchema: map[string]any{"type": "object"}, Mutating: true, IdempotentHint: true,
	})
	if tool.Annotations == nil || tool.Annotations.ReadOnlyHint || !tool.Annotations.IdempotentHint {
		t.Fatalf("protocolTool() annotations = %#v", tool.Annotations)
	}
	if tool.OutputSchema == nil {
		t.Fatal("protocolTool() omitted the structured output schema")
	}
}

func TestRequestLimiterSharesActorBudgetAcrossTokens(t *testing.T) {
	mini := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mini.Addr()})
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	})
	limiter := &requestLimiter{shared: ratelimit.New(client, ratelimit.Config{RequestsPerMinute: 2, ExpensivePerMinute: 1})}
	ctx := context.Background()
	principal := &model.MCPPrincipal{ConnectionID: "first-token", WorkspaceID: "ws1", UserID: "alice"}
	if !limiter.Allow(ctx, principal) {
		t.Fatal("first request blocked")
	}
	principal.ConnectionID = "second-token"
	if !limiter.Allow(ctx, principal) || limiter.Allow(ctx, principal) {
		t.Fatal("token rotation bypassed budget")
	}
	search := service.MCPToolDefinition{Name: "search_workspace"}
	if !limiter.AllowTool(ctx, principal, search, nil) || limiter.AllowTool(ctx, principal, search, nil) {
		t.Fatal("expensive ceiling not applied")
	}
	if !limiter.AllowTool(ctx, principal, service.MCPToolDefinition{Name: "get_task"}, nil) {
		t.Fatal("read used expensive ceiling")
	}
	principal.WorkspaceID = "ws2"
	if !limiter.Allow(ctx, principal) || !limiter.AllowTool(ctx, principal, search, nil) {
		t.Fatal("another workspace blocked")
	}
	principal.WorkspaceID = "ws1"
	principal.UserID = ""
	principal.ServicePrincipalID = "service1"
	if !limiter.Allow(ctx, principal) || !limiter.AllowTool(ctx, principal, search, nil) {
		t.Fatal("service principal blocked")
	}
	principal.ServicePrincipalID = "service2"
	if !limiter.AllowTool(ctx, principal, search, nil) {
		t.Fatal("service principals share budget")
	}
}

func TestPublicToolErrorSurfacesTypedCodes(t *testing.T) {
	tests := []struct {
		name string
		tool string
		err  error
		want string
	}{
		{
			name: "typed tool error keeps its code",
			err:  fmt.Errorf("wrapped: %w", &service.MCPToolError{Code: service.MCPErrorCodeDocumentPublished, Message: "Unpublish first."}),
			want: "DOC_IS_PUBLISHED: Unpublish first.",
		},
		{
			name: "sentinel errors keep their public message",
			tool: "get_task",
			err:  service.ErrMCPNotFound,
			want: "The requested Helpin record was not found in the connected workspace.",
		},
		{
			name: "task schema failure shows a corrected call", tool: "get_task",
			err:  service.ErrMCPInvalidArguments,
			want: `Pass the task UUID or key in task_id, for example {"task_id":"USE-488"}.`,
		},
		{
			name: "document schema failure shows a corrected call", tool: "get_document_blocks",
			err:  service.ErrMCPInvalidArguments,
			want: `Start with {"document_id":"<document UUID>","format":"markdown"}. Valid formats are markdown, json, and summary.`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := publicToolError(tt.tool, tt.err); got != tt.want {
				t.Fatalf("publicToolError() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPrincipalForPathForcesReadOnlyEndpoint(t *testing.T) {
	principal := &model.MCPPrincipal{UserID: "user-1", ReadOnly: false}
	for _, path := range []string{"/mcp/readonly", "/mcp/readonly/"} {
		got := principalForPath(principal, path)
		if !got.ReadOnly {
			t.Fatalf("principalForPath(%q).ReadOnly = false, want true", path)
		}
	}
	if principal.ReadOnly {
		t.Fatal("principalForPath mutated the authenticated principal")
	}
	if got := principalForPath(principal, "/mcp"); got != principal || got.ReadOnly {
		t.Fatalf("principalForPath(/mcp) = %#v, want the original writable principal", got)
	}
}

func TestRequestLimiterWeighsBulkUpsertsBySize(t *testing.T) {
	mini := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mini.Addr(), MaxRetries: -1})
	t.Cleanup(func() { _ = client.Close() })
	limiter := &requestLimiter{shared: ratelimit.New(client, ratelimit.Config{RequestsPerMinute: 100, ExpensivePerMinute: 10})}
	principal := &model.MCPPrincipal{UserID: "u1", WorkspaceID: "ws1"}
	upsert := service.MCPToolDefinition{Name: "upsert_crm_records", Mutating: true}
	batch := json.RawMessage(`{"object_type":"company","records":[` + strings.TrimSuffix(strings.Repeat(`{"fields":{"name":"x"}},`, 100), ",") + `]}`)
	ctx := context.Background()
	if !limiter.AllowTool(ctx, principal, upsert, batch) {
		t.Fatal("a 100-record batch should fit a 10-unit budget")
	}
	if limiter.AllowTool(ctx, principal, service.MCPToolDefinition{Name: "update_crm_company", Mutating: true}, nil) {
		t.Fatal("a 100-record batch should spend the whole write budget")
	}
}
