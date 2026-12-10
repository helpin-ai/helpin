package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestAutomationActivityRecordedWork(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	exec := func(sql string, args ...any) {
		t.Helper()
		if err := db.Exec(sql, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE TABLE agent_runs (id TEXT PRIMARY KEY, workspace_id TEXT, target_type TEXT, target_id TEXT, created_at DATETIME)")
	exec("CREATE TABLE agent_run_work_results (run_id TEXT,entity_type TEXT,entity_id TEXT,action TEXT,detail_type TEXT,detail_id TEXT,recorded_at DATETIME DEFAULT CURRENT_TIMESTAMP,PRIMARY KEY(run_id,entity_type,entity_id,detail_type,detail_id))")
	exec("CREATE TABLE docs_change_proposals (id TEXT,workspace_id TEXT,agent_run_id TEXT,document_id TEXT,created_at DATETIME)")
	exec("CREATE TABLE docs_ai_section_candidates (block_id TEXT,workspace_id TEXT,agent_run_id TEXT,document_id TEXT,created_at DATETIME)")
	exec("CREATE TABLE pm_comments (id TEXT,agent_run_id TEXT,entity_type TEXT,entity_id TEXT,parent_id TEXT,created_at DATETIME)")
	exec("CREATE TABLE docs_documents (id TEXT,workspace_id TEXT,title TEXT,space_id TEXT,status TEXT,deleted_at DATETIME)")
	exec("CREATE TABLE pm_tasks (id TEXT,workspace_id TEXT,name TEXT,team_id TEXT,display_id INTEGER)")
	const doc = "10000000-0000-4000-8000-000000000001"
	const task = "20000000-0000-4000-8000-000000000002"
	const proposal = "30000000-0000-4000-8000-000000000003"
	const other = "40000000-0000-4000-8000-000000000004"
	exec("INSERT INTO agent_runs (id,workspace_id,target_type,target_id) VALUES ('run','ws','workspace','ws'),('other-run','other','workspace','other')")
	exec("INSERT INTO docs_documents VALUES (?, 'ws', 'Release notes','space','published',NULL), (?, 'other','Foreign','space','published',NULL)", doc, other)
	exec("INSERT INTO pm_tasks VALUES (?, 'ws','Review change','engineering',42)", task)
	exec("INSERT INTO docs_change_proposals VALUES (?, 'ws','run',?,CURRENT_TIMESTAMP),('bad', 'other','run',?,CURRENT_TIMESTAMP)", proposal, doc, doc)
	repo := repository.NewAgentRunRepository(db)
	recorder := &InternalCommandService{agentRunRepo: repo}
	ctx := authorization.WithActor(context.Background(), &authorization.Actor{UserID: "viewer", WorkspaceID: "ws", Role: model.RoleOwner})
	run := &model.AgentRun{ID: "run", WorkspaceID: "ws"}
	// Real task tool results with a long description exceed the runtime transcript summary limit.
	output := mustJSON(map[string]string{"task_id": task, "description": strings.Repeat("x", 700)})
	recorder.recordActivityWork(ctx, run, "create_task", output)
	recorder.recordActivityWork(ctx, run, "create_task", output)
	recorder.recordActivityWork(ctx, run, "create_document", mustJSON(map[string]string{"id": doc}))
	recorder.recordActivityWork(ctx, run, "create_document", mustJSON(map[string]string{"id": other}))
	recorder.recordActivityWork(ctx, run, "read_document", mustJSON(map[string]string{"document_id": doc}))
	var count int64
	if err := db.Table("agent_run_work_results").Count(&count).Error; err != nil || count != 3 {
		t.Fatalf("persisted destinations = %d, %v", count, err)
	}
	svc := &AutomationInventoryService{runRepo: repo, docsDocumentRepo: repository.NewDocsDocumentRepository(db), taskRepo: repository.NewPMTaskRepository(db), activityAuthz: authorization.NewAuthzService(nil, nil, nil)}
	list := func(ctx context.Context) []model.AutomationWorkResult {
		t.Helper()
		rows := []model.AutomationTriggerExecutionListItem{{RunID: strPtr("run")}}
		if err := svc.enrichActivityRuns(ctx, "ws", rows, nil, nil); err != nil {
			t.Fatal(err)
		}
		if err := svc.enrichActivityTargets(ctx, "ws", rows); err != nil {
			t.Fatal(err)
		}
		return rows[0].Results
	}
	results := list(ctx)
	if len(results) != 3 {
		t.Fatalf("expected visible document, proposal and task, got %+v", results)
	}
	found := map[string]bool{}
	for _, result := range results {
		found[result.Action+" "+result.Title] = true
		if result.Action == "Proposed changes to" && result.DetailID != proposal {
			t.Fatalf("wrong proposal: %+v", result)
		}
	}
	for _, expected := range []string{"Created Release notes", "Created 42 · Review change", "Proposed changes to Release notes"} {
		if !found[expected] {
			t.Errorf("missing %s: %+v", expected, results)
		}
	}
	member := authorization.WithActor(context.Background(), &authorization.Actor{UserID: "member", WorkspaceID: "ws", Role: model.RoleMember})
	if results := list(member); len(results) != 0 {
		t.Fatalf("restricted results visible: %+v", results)
	}
}

func TestAutomationActivityLegacyResultEvidence(t *testing.T) {
	const id = "20000000-0000-4000-8000-000000000002"
	for _, tc := range []struct {
		name, output, status string
		want                 bool
	}{
		{"send_support_reply", `{"status":"sent","message_id":"` + id + `"}`, "completed", true},
		{"send_support_reply", `{"status":"draft","message_id":"` + id + `"}`, "completed", false},
		{"update_task", `{"task_id":"` + id + `"}`, "failed", false},
		{"update_task", `{"task_id":"` + id + `"}`, "running", false},
		{"get_task", `{"task_id":"` + id + `"}`, "completed", false},
		{"update_task", `{"task_id":"` + id + `",`, "completed", false},
		{"publish_document_change_proposal", `{"status":"already_pending","document_id":"` + id + `","proposal_id":"` + id + `"}`, "completed", false},
	} {
		raw, _ := json.Marshal([]runtimeToolInvocation{{ToolName: tc.name, OutputSummary: tc.output, Status: tc.status}})
		got := summarizeActivityTools(raw, activityToolSummary{})
		if (len(got.results) > 0) != tc.want {
			t.Errorf("%s %s got %+v", tc.name, tc.status, got.results)
		}
	}
}
