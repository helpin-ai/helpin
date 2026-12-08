package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestArchiveAndRestoreTask(t *testing.T) {
	for _, tt := range []struct {
		tool string
		want bool
	}{{tool: "archive_task", want: true}, {tool: "restore_task", want: false}} {
		t.Run(tt.tool, func(t *testing.T) {
			service, principal, actor, tasks, _ := setupMCPPMToolTest()
			if _, err := service.executeSpecialMCPTool(context.Background(), principal, actor, tt.tool,
				json.RawMessage(`{"task_id":"task-1"}`)); err != nil {
				t.Fatalf("%s error = %v", tt.tool, err)
			}
			if tasks.updateID != "task-1" || tasks.updateRequest.Archived == nil || *tasks.updateRequest.Archived != tt.want {
				t.Fatalf("update = %s %#v", tasks.updateID, tasks.updateRequest)
			}
		})
	}
}

func TestArchiveTaskHidesOtherWorkspaces(t *testing.T) {
	service, principal, actor, tasks, _ := setupMCPPMToolTest()
	tasks.tasks["task-1"].Task.WorkspaceID = "workspace-other"
	_, err := service.executeSpecialMCPTool(context.Background(), principal, actor, "archive_task",
		json.RawMessage(`{"task_id":"task-1"}`))
	if !errors.Is(err, ErrMCPNotFound) || tasks.updateID != "" {
		t.Fatalf("error = %v, update = %q", err, tasks.updateID)
	}
}

func TestListTaskCommentsExposesOnlyPublicFields(t *testing.T) {
	service, principal, actor, _, _ := setupMCPPMToolTest()
	service.pmComments = fakeMCPPMCommentLister{
		{
			Comment: model.PMComment{ID: "c-1", AuthorID: "user-2", Body: "Looks good"},
			Author:  model.User{ID: "user-2", FullName: "Sam Lee", Email: "sam@example.com"},
			Replies: []model.CommentWithAuthor{{
				Comment: model.PMComment{ID: "c-2", AuthorID: "user-1", Body: "Thanks"},
				Author:  model.User{ID: "user-1", FullName: "Ava"},
			}},
		},
	}
	result, err := service.executeSpecialMCPTool(context.Background(), principal, actor, "list_task_comments",
		json.RawMessage(`{"task_id":"task-1"}`))
	if err != nil {
		t.Fatalf("list_task_comments error = %v", err)
	}
	encoded, err := json.Marshal(result.Data)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !jsonContains(encoded, `"author_name":"Sam Lee"`) || !jsonContains(encoded, `"body":"Thanks"`) {
		t.Fatalf("comments = %s", encoded)
	}
	if jsonContains(encoded, "sam@example.com") {
		t.Fatalf("comments leaked author email: %s", encoded)
	}
}

type fakeMCPPMCommentLister []model.CommentWithAuthor

func (f fakeMCPPMCommentLister) List(context.Context, string, string) ([]model.CommentWithAuthor, error) {
	return f, nil
}

func jsonContains(encoded []byte, fragment string) bool {
	return strings.Contains(string(encoded), fragment)
}

func TestMCPGetTaskReferenceCompatibility(t *testing.T) {
	env := newPMCommandTestEnv(t)
	mustExec(t, env.db, "UPDATE workspaces SET workspace_key = 'TST' WHERE id = ?", env.workspaceID)
	const taskID = "00000000-0000-4000-8000-000000000123"
	seedPMCommandTask(t, env.db, taskID, env.workspaceID, "team-b", "wf-b", "state-b", "", "", 123)
	mustExec(t, env.db, "CREATE TABLE mcp_workspace_policies (workspace_id text primary key)")
	mustExec(t, env.db, `CREATE TABLE mcp_audit_events (id text primary key, workspace_id text, user_id text, service_principal_id text, client_name text, access_route text, request_client text, event_type text, tool_name text, outcome text, connection_id text, reason_code text, request_hash text, result_hash text, duration_ms integer, created_at datetime)`)
	authz := authorization.NewAuthzService(env.db, authorization.NewGORMMemberRepository(env.db), repository.NewWorkspaceModuleGrantRepository(env.db))
	env.service.SetAuthorizationService(authz)
	svc := NewMCPService(repository.NewMCPRepository(env.db), nil, nil, authz, nil, env.service, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, MCPServiceConfig{ServerEnabled: true})
	principal := model.MCPPrincipal{UserID: env.actorID, WorkspaceID: env.workspaceID, Scopes: []string{MCPScopePMRead}, Toolsets: []string{MCPToolsetPM}}
	schema := svc.tools["get_task"].InputSchema
	properties := schema["properties"].(map[string]any)
	if len(properties) != 1 || properties["task_id"] == nil {
		t.Fatalf("unexpected public fields: %v", schema)
	}
	for _, tc := range []struct{ name, args string }{
		{"canonical UUID", `{"task_id":"` + taskID + `"}`},
		{"canonical key", `{"task_id":"TST-123"}`},
		{"legacy key", `{"task_key":"tst-123"}`},
		{"matching keys", `{"task_id":"TST-123","task_key":" tst-123 "}`},
		{"matching UUIDs", `{"task_id":"` + taskID + `","task_key":"` + taskID + `"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := svc.ExecuteTool(context.Background(), &principal, "get_task", json.RawMessage(tc.args))
			if err != nil {
				t.Fatal(err)
			}
			if got.Data.(*agentTaskDetail).Task.ID != taskID {
				t.Fatalf("unexpected task: %+v", got.Data)
			}
		})
	}
	for _, tc := range []struct{ name, args string }{
		{"missing reference", `{}`}, {"wrong alias type", `{"task_key":123}`},
		{"unknown field", `{"task_id":"TST-123","extra":true}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.ExecuteTool(context.Background(), &principal, "get_task", json.RawMessage(tc.args))
			if !errors.Is(err, ErrMCPInvalidArguments) {
				t.Fatalf("expected a schema error, got %v", err)
			}
		})
	}
	_, err := svc.ExecuteTool(context.Background(), &principal, "get_task", json.RawMessage(`{"task_id":"TST-123","task_key":"TST-456"}`))
	var toolErr *MCPToolError
	if !errors.As(err, &toolErr) || toolErr.Code != MCPErrorCodeInvalidInput || !strings.Contains(toolErr.Message, `{"task_id":"USE-488"}`) {
		t.Fatalf("expected a correction for conflicting references, got %v", err)
	}
	principal.UserID = "user-2" // Member of team-a only.
	_, err = svc.ExecuteTool(context.Background(), &principal, "get_task", json.RawMessage(`{"task_id":"TST-123","task_key":"TST-123"}`))
	if !errors.As(err, &toolErr) || toolErr.Code != MCPErrorCodeNotFound {
		t.Fatalf("expected inaccessible task to be hidden, got %v", err)
	}
}

func TestResolveMCPTaskKeyArgument(t *testing.T) {
	commands := NewInternalCommandService(nil, nil, nil, nil, nil, nil, nil, nil)
	service := &MCPService{commands: commands}
	principal := &model.MCPPrincipal{WorkspaceID: "workspace-1", UserID: "user-1"}
	actor := &authorization.Actor{WorkspaceID: "workspace-1", UserID: "user-1", Role: "admin"}
	for _, arguments := range []string{
		`{"task_id":"4c7bf8bc-5be1-7abd-8eed-b26ab273d21e"}`,
		`{"document_id":"HEL-120"}`,
		`{"task_id":"not-a-key"}`,
	} {
		got, err := service.resolveMCPTaskKeyArgument(context.Background(), principal, actor, json.RawMessage(arguments))
		if err != nil || string(got) != arguments {
			t.Fatalf("resolve(%s) = %s, %v; want unchanged", arguments, got, err)
		}
	}
	_, err := service.resolveMCPTaskKeyArgument(context.Background(), principal, actor, json.RawMessage(`{"task_id":"hel-120"}`))
	if !errors.Is(err, ErrMCPNotFound) {
		t.Fatalf("unresolvable key error = %v, want ErrMCPNotFound", err)
	}
}
