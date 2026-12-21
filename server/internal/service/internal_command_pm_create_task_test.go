package service

import (
	"encoding/json"
	"strings"
	"testing"

	agentruntime "github.com/helpin-ai/agent-runtime-go"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func createTaskThroughProvider(t *testing.T, env *pmCommandTestEnv, arguments map[string]any) *agentruntime.ToolCallResult {
	t.Helper()
	host := NewAgentRuntimeHostService("helpin", nil, nil, nil, nil, nil, nil, nil, nil, nil, env.service, nil)
	input, err := json.Marshal(arguments)
	if err != nil {
		t.Fatal(err)
	}
	result, err := host.CallProviderTool(t.Context(), agentruntime.ProviderToolCallRequest{
		ToolName: "create_task", Input: input,
		Meta: agentruntime.CommandExecutionContext{
			AppID: "helpin", WorkspaceID: env.workspaceID, ExternalActorID: env.actorID,
			TargetType: "workspace", TargetID: env.workspaceID,
		},
	})
	if err != nil || result == nil {
		t.Fatalf("provider call: %#v, %v", result, err)
	}
	return result
}

func TestProviderCreateTaskRejectsInvalidIDsBeforeLookup(t *testing.T) {
	env := newPMCommandTestEnvWithTeams(t, createTeamA, createTeamB)
	// No Support services are wired. Reaching the link check would return a
	// configuration error instead of the field-specific correction.
	for _, tc := range []struct {
		field string
		value any
		want  string
	}{
		{"team_id", "missing", "team_id"},
		{"support_conversation_id", "none", "support_conversation_id"},
		{"sprint_id", "none", "sprint_id"},
		{"epic_id", "not-a-uuid", "epic_id"},
		{"workflow_id", "null", "workflow_id"},
		{"state_id", "00000000-0000-0000-0000-000000000000", "state_id"},
		{"owner_member_ids", []string{"none"}, "owner_member_ids[0]"},
		{"label_ids", []string{"none"}, "label_ids[0]"},
		{"checklist_items", []map[string]string{{"text": "Review", "assignee_id": "none"}}, "checklist_items[0].assignee_id"},
	} {
		t.Run(tc.field, func(t *testing.T) {
			args := map[string]any{"name": "Export reports", "team_id": createTeamA}
			args[tc.field] = tc.value
			got := createTaskThroughProvider(t, env, args)
			if !got.IsError || string(got.StructuredContent) != `{"error_code":"invalid_tool_arguments"}` ||
				len(got.Content) != 1 || !strings.Contains(got.Content[0].Text, tc.want) || strings.Contains(got.Content[0].Text, "SQL") {
				t.Fatalf("missing safe correction for %s: %+v", tc.field, got)
			}
		})
	}
	var count int64
	if err := env.db.Model(&model.PMTask{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("rejected calls wrote %d tasks: %v", count, err)
	}
}

func TestProviderCreateTaskCorrectedIDs(t *testing.T) {
	const epic = "00000000-0000-4000-8000-000000000301"
	const member = "00000000-0000-4000-8000-000000000302"
	for _, mode := range []string{"omit", "null"} {
		t.Run(mode, func(t *testing.T) {
			env := newPMCommandTestEnvWithTeams(t, createTeamA, createTeamB)
			mustExec(t, env.db, "UPDATE pm_epics SET id = ? WHERE id = 'epic-a'", epic)
			mustExec(t, env.db, "UPDATE workspace_members SET id = ? WHERE id = 'member-2'", member)
			mustExec(t, env.db, "UPDATE team_workspace_memberships SET workspace_member_id = ? WHERE id = 'tm-2'", member)
			args := map[string]any{
				"name": "Export reports", "team_id": createTeamA, "epic_id": epic,
				"owner_member_ids": []string{member}, "priority": "none", "severity": "none",
				"sprint_id": "none", "support_conversation_id": "none",
			}
			rejected := createTaskThroughProvider(t, env, args)
			if !rejected.IsError || len(rejected.Content) != 1 || !strings.Contains(rejected.Content[0].Text, "sprint_id") ||
				!strings.Contains(rejected.Content[0].Text, "support_conversation_id") {
				t.Fatalf("expected a single correction for both fields: %+v", rejected)
			}
			for _, name := range []string{"sprint_id", "support_conversation_id"} {
				if mode == "omit" {
					delete(args, name)
				} else {
					args[name] = nil
				}
			}
			if got := createTaskThroughProvider(t, env, args); got.IsError {
				t.Fatalf("corrected: %+v", got)
			}
			var tasks []model.PMTask
			if err := env.db.Find(&tasks).Error; err != nil || len(tasks) != 1 {
				t.Fatalf("want exactly one task, got %d: %v", len(tasks), err)
			}
			task := tasks[0]
			if derefString(task.TeamID) != createTeamA || derefString(task.EpicID) != epic || task.SprintID != nil || task.Priority != "none" || task.Severity != "none" {
				t.Fatalf("unexpected associations or enums: %+v", task)
			}
			var owners []model.PMTaskOwner
			if err := env.db.Where("task_id = ?", task.ID).Find(&owners).Error; err != nil || len(owners) != 1 || owners[0].UserID != "user-2" {
				t.Fatalf("owners: %+v, %v", owners, err)
			}
		})
	}
}

func TestProviderCreateTaskMissingConversation(t *testing.T) {
	env := newPMCommandTestEnvWithTeams(t, createTeamA, createTeamB)
	env.service.SetSupportOperationalServices(&SupportInboxService{conversationRepo: repository.NewSupportConversationRepository(env.db)}, nil)
	got := createTaskThroughProvider(t, env, map[string]any{
		"name": "Export reports", "team_id": createTeamA, "support_conversation_id": "00000000-0000-4000-8000-000000000301",
	})
	if !got.IsError || len(got.StructuredContent) != 0 || len(got.Content) != 1 || !strings.Contains(got.Content[0].Text, "support conversation not found") {
		t.Fatalf("expected a lookup error without a retry marker: %+v", got)
	}
	var count int64
	if err := env.db.Model(&model.PMTask{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("missing link created %d tasks: %v", count, err)
	}
}
