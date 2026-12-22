package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestAutomationActivityQueueAndDisplayEvidence(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	exec := func(statement string, args ...any) {
		t.Helper()
		if err := db.Exec(statement, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE TABLE agent_runs (id TEXT PRIMARY KEY, workspace_id TEXT, agent_id TEXT, target_type TEXT, target_id TEXT, status TEXT, pause_reason TEXT, approval_state TEXT, input BLOB, created_at DATETIME, triggered_by_user_id TEXT, paused_at DATETIME)")
	exec("CREATE TABLE agent_trigger_executions (id TEXT PRIMARY KEY, workspace_id TEXT, run_id TEXT, fired_at DATETIME, status TEXT, actor_id TEXT, trigger_type TEXT)")
	exec("CREATE TABLE agent_run_messages (id TEXT PRIMARY KEY, workspace_id TEXT, run_id TEXT, role TEXT, sequence_no INTEGER, created_at DATETIME, tool_invocations BLOB)")
	exec("CREATE TABLE dock_chats (id TEXT, workspace_id TEXT, title TEXT, flow_builder TEXT, user_id TEXT, visibility TEXT, module_id TEXT, coverage_gap_id TEXT, active_run_id TEXT)")
	now := time.Now().UTC().Add(-2 * time.Hour)
	addRun := func(id, target, status, reason, actor, input string) {
		exec("INSERT INTO agent_runs VALUES (?, 'workspace', 'agent', ?, 'target', ?, ?, '', ?, ?, ?, NULL)", id, target, status, reason, []byte(input), now, actor)
	}
	addRun("approval", "task", "paused", "human_approval", "alex", "{}")
	addRun("idle", "workspace", "paused", "awaiting_user_message", "sam", "{}")
	addRun("support", "support_conversation", "cancelled", "", "", `{"trigger":{"trigger_type":"support_chat"}}`)
	addRun("question", model.HelpAssistantTurnTarget, "completed", "", "", `{"additional_context":"Previous turns\nNew question:\nWhere can I see my tasks?"}`)
	pausedAt := now.Add(5 * time.Minute)
	exec("UPDATE agent_runs SET paused_at=? WHERE id='approval'", pausedAt)
	exec("INSERT INTO agent_trigger_executions (id,workspace_id,run_id,fired_at,status,actor_id) VALUES ('event-a', 'workspace', 'approval', ?, 'completed', NULL), ('event-b', 'workspace', 'approval', ?, 'completed', NULL)", now, now)
	exec("INSERT INTO agent_run_messages VALUES ('one','workspace','support','assistant',1,?,?),('two','workspace','support','assistant',2,?,?),('other','other-workspace','support','assistant',3,?,?)",
		now, []byte(`[{"tool_name":"send_support_reply","output_summary":"{\"status\":\"sent\",\"message_id\":\"example\"}"}]`),
		now, []byte(`[{"tool_name":"lookup_article"}]`), now, []byte(`[{"tool_name":"other_workspace_tool"}]`))
	s := &AutomationInventoryService{runRepo: repository.NewAgentRunRepository(db), triggerExecRepo: repository.NewAgentTriggerExecutionRepository(db), activityMessages: repository.NewAgentRunMessageRepository(db)}
	ctx := context.Background()
	list := func(filters model.TriggerExecutionListFilters, page, size int) *model.AutomationTriggerExecutionListResponse {
		t.Helper()
		got, err := s.ListTriggerExecutions(ctx, "workspace", filters, model.PMPagination{Page: page, PerPage: size})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	queue := list(model.TriggerExecutionListFilters{NeedsAttention: true}, 1, 25)
	if queue.Total != 1 || len(queue.Data) != 1 || queue.Data[0].ExecutionID != "event-b" || queue.Data[0].RunStatus != "paused" || queue.Data[0].PauseReason != "human_approval" {
		t.Fatalf("unexpected queue: %+v", queue)
	}
	if since := queue.Data[0].WaitingSince; since == nil || !since.Equal(pausedAt) {
		t.Fatalf("waiting clock = %v, want current pause at %v", since, pausedAt)
	}
	started := list(model.TriggerExecutionListFilters{ActorID: strPtr("alex,sam"), Status: strPtr("paused")}, 1, 25)
	if started.Total != 3 {
		t.Fatalf("expected two executions and idle chat, got %d", started.Total)
	}
	for _, row := range started.Data {
		if row.ActorID == nil {
			t.Fatal("missing starter on filtered row")
		}
	}
	support := list(model.TriggerExecutionListFilters{TriggerType: strPtr("support_chat")}, 1, 25)
	if len(support.Data) != 1 || support.Data[0].Outcome != "reply_sent" || support.Data[0].ActivityTitle != "Sent a support reply" || support.Data[0].LastStep != "lookup_article" || support.Data[0].Status != "cancelled" {
		t.Fatalf("support activity: %+v", support)
	}
	question := list(model.TriggerExecutionListFilters{ExecutionID: strPtr("run:question")}, 1, 25)
	if len(question.Data) != 1 || question.Data[0].ActivityTitle != "Where can I see my tasks?" {
		t.Fatalf("question: %+v", question)
	}
	seen := map[string]bool{}
	for page := 1; page <= 3; page++ {
		for _, row := range list(model.TriggerExecutionListFilters{}, page, 2).Data {
			if seen[row.ExecutionID] {
				t.Fatalf("duplicated execution %s", row.ExecutionID)
			}
			seen[row.ExecutionID] = true
		}
	}
	if len(seen) != 5 {
		t.Fatalf("expected all five executions, got %d", len(seen))
	}
	for i := 0; i < 101; i++ {
		exec("INSERT INTO agent_runs (id, workspace_id, status, created_at) VALUES (?, 'workspace', 'completed', ?)", fmt.Sprintf("recent-%d", i), now.Add(time.Hour))
	}
	if got := list(model.TriggerExecutionListFilters{NeedsAttention: true}, 1, 25); len(got.Data) != 1 || got.Data[0].ExecutionID != "event-b" {
		t.Fatal("older pending approval fell outside the attention queue")
	}
	exec("UPDATE agent_runs SET status='running' WHERE id='approval'")
	if got := list(model.TriggerExecutionListFilters{NeedsAttention: true}, 1, 25); got.Total != 0 {
		t.Fatal("resumed approval remained in queue")
	}

	// A workspace owner can inspect automation activity, but a private Dock chat
	// still belongs to its creator. Coverage-gap chats require support access.
	exec("INSERT INTO dock_chats VALUES ('private','workspace','Private',NULL,'sam','private',NULL,NULL,NULL), ('own','workspace','Mine',NULL,'alex','private',NULL,NULL,'active'), ('module','workspace','Docs','{\"template_key\":\"draft\"}','sam','module','docs',NULL,NULL), ('gap','workspace','Gap',NULL,'alex','workspace',NULL,'gap-1',NULL), ('foreign','elsewhere','Elsewhere',NULL,'alex','workspace',NULL,NULL,NULL)")
	chats, err := repository.NewDockChatRepository(db).ActivityChatTitles(ctx, "workspace", "alex", []model.ModuleID{model.ModuleDocs}, []string{"private", "own", "module", "gap", "foreign"})
	if err != nil {
		t.Fatal(err)
	}
	visible := map[string]repository.ActivityChatTitle{}
	for _, chat := range chats {
		visible[chat.ID] = chat
	}
	if len(visible) != 2 || visible["own"].Title != "Mine" || derefString(visible["own"].ActiveRunID) != "active" || visible["module"].TemplateKey != "draft" {
		t.Fatalf("chat scope: %+v", visible)
	}
	exec("ALTER TABLE agent_run_messages ADD COLUMN actor_user_id TEXT")
	exec("ALTER TABLE agent_run_messages ADD COLUMN content TEXT")
	exec("INSERT INTO agent_run_messages (id, workspace_id, run_id, role, sequence_no, actor_user_id, content) VALUES ('setup','workspace','chat','user',1,NULL,'Generated setup'), ('q1','workspace','chat','user',2,'alex','Find my tasks'), ('q2','workspace','chat','user',3,'alex','Later question')")
	requests, err := s.activityMessages.FirstActivityRequests(ctx, "workspace", []string{"chat"})
	if err != nil || len(requests) != 1 || requests[0].Content != "Find my tasks" {
		t.Fatalf("first authored request: %+v, %v", requests, err)
	}
	retry := "<previous_conversation>" + strings.Repeat("Earlier content. ", 50) +
		"</previous_conversation>\n\nTry again\n\n<page_context>private page</page_context>\n<references>details</references>"
	exec("UPDATE agent_run_messages SET content = ? WHERE id = 'q1'", retry)
	requests, err = s.activityMessages.FirstActivityRequests(ctx, "workspace", []string{"chat"})
	if err != nil || len(requests) != 1 || activityRequestTitle(requests[0]) != "Try again" {
		t.Fatalf("retry title should contain only the current request: %+v, %v", requests, err)
	}
	if got := activityRequestTitle(model.AgentRunMessage{Role: "user", Content: "<previous_conversation>partial"}); got != "" {
		t.Fatalf("partial context escaped into title: %q", got)
	}
}

func TestAutomationActivityUnconfirmedReply(t *testing.T) {
	for _, raw := range []string{
		`[{"tool_name":"send_support_reply","output_summary":"{\"status\":\"sent\"}"}]`,
		`[{"tool_name":"send_support_reply","error":"timeout","output_summary":"{\"status\":\"sent\",\"message_id\":\"one\"}"}]`,
		`[{"tool_name":"draft_reply","output_summary":"{\"status\":\"sent\",\"message_id\":\"one\"}"}]`,
	} {
		if got := summarizeActivityTools(json.RawMessage(raw), activityToolSummary{}); got.outcome != "" {
			t.Fatalf("unconfirmed reply labeled %q", got.outcome)
		}
	}
}

func TestAutomationActivityManualResume(t *testing.T) {
	s := &AutomationInventoryService{activityAuthz: authorization.NewAuthzService(nil, nil, nil)}
	actor := &authorization.Actor{WorkspaceID: "workspace", Role: "owner", UserID: "alex"}
	chats := map[string]repository.ActivityChatTitle{"chat": {ID: "chat", ActiveRunID: strPtr("active")}}
	for _, tc := range []struct {
		name, runID, user, chat, stage, want string
	}{
		{"own run", "one", "alex", "", "", "available"},
		{"someone else's run", "two", "sam", "", "", ""},
		{"hidden chat", "active", "alex", "private", "", ""},
		{"older chat run", "old", "alex", "chat", "", ""},
		{"active chat", "active", "alex", "chat", "", "available"},
		{"in progress", "active", "alex", "chat", "resuming", "pending"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := &model.AgentRun{
				ID: tc.runID, WorkspaceID: "workspace", TriggeredByUserID: strPtr(tc.user),
				DockChatID: nilIfEmpty(tc.chat), ExecutionStage: nilIfEmpty(tc.stage),
				ExternalRuntime: strPtr(agentRuntimeName), ExternalRuntimeID: strPtr("runtime"),
			}
			if got := s.activityManualResume(actor, run, chats); got != tc.want {
				t.Fatalf("resume = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAutomationActivityBlockedDockOutcome(t *testing.T) {
	run := &model.AgentRun{
		DockChatID: strPtr("chat"), Status: model.AgentRunStatusPaused,
		PauseReason: model.AgentRunPauseReasonUserMessage,
	}
	chats := map[string]repository.ActivityChatTitle{"chat": {ID: "chat", Title: "Retry"}}
	tools := summarizeActivityTools(json.RawMessage(
		`[{"tool_name":"finish_turn","status":"completed","input":{"outcome":"blocked"}}]`,
	), activityToolSummary{})
	var visible, hidden, pending model.AutomationTriggerExecutionListItem
	describeActivityRun(&visible, run, chats, "", tools, nil)
	if visible.Outcome != "blocked" || visible.RunStatus != "paused" || visible.WaitingSince != nil {
		t.Fatalf("unexpected blocked activity: %+v", visible)
	}
	describeActivityRun(&hidden, run, nil, "", tools, nil)
	if hidden.Outcome != "" {
		t.Fatalf("unavailable chat exposed its outcome: %+v", hidden)
	}
	run.PauseReason = model.AgentRunPauseReasonHumanInput
	describeActivityRun(&pending, run, chats, "", tools, nil)
	if pending.Outcome != "" || pending.WaitingSince != nil {
		t.Fatalf("pending input was hidden or given a fictitious wait: %+v", pending)
	}
}
