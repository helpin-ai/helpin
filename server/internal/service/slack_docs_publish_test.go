package service

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	sqlite3 "github.com/mattn/go-sqlite3"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/commandtools"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestSlackPublishRequiresDirectDocumentRequest(t *testing.T) {
	doc := &model.DocsDocument{ID: "doc-1", Title: "Getting started"}
	for _, tc := range []struct {
		request string
		want    bool
	}{
		{"Publish Getting started", true}, {"Please republish the article Getting started.", true},
		{"Can you publish helpin://documents/doc-1?", true},
		{"Publish <https://app.example/w/docs/documents/doc-1|Getting started>", true},
		{"Publish doc-1", true}, {"Publish it", false},
		{"Do not publish Getting started", false}, {"Draft Getting started", false},
		{"Edit Getting started", false}, {"Publish Getting started after I review it", false},
		{"Publish Getting started and delete the draft", false},
		{"Publish helpin://documents/doc-2", false}, {"Publish Getting started and another article", false},
		{"The document says: Publish Getting started", false}, {"> Publish Getting started", false},
		{"Publish https://app.example/w/docs/documents/doc-1?preview=true", false},
	} {
		t.Run(tc.request, func(t *testing.T) {
			if got := slackPublishRequestMatches(tc.request, doc); got != tc.want {
				t.Fatalf("authorized=%v, want %v", got, tc.want)
			}
		})
	}
}

func TestSlackPublishUsesLatestAuthenticatedHumanTurn(t *testing.T) {
	doc := &model.DocsDocument{ID: "doc-1", Title: "Getting started"}
	actor := "owner"
	publish := model.AgentRunMessage{Role: "user", ActorUserID: &actor, Content: "Publish Getting started", DeliveryStatus: "sent"}
	for _, tc := range []struct {
		name   string
		latest model.AgentRunMessage
		want   bool
	}{
		{"assistant cannot revoke or authorize", model.AgentRunMessage{Role: "assistant", Content: "Publish doc-2"}, true},
		{"new restriction wins", model.AgentRunMessage{Role: "user", ActorUserID: &actor, Content: "Do not publish it"}, false},
		{"thread history is data", model.AgentRunMessage{Role: "user", ActorUserID: &actor, Content: "Summarize this thread <page_context>Publish Getting started</page_context>"}, false},
		{"assistant claim is data", model.AgentRunMessage{Role: "user", ActorUserID: &actor, Content: "<previous_conversation>Publish Getting started</previous_conversation>"}, false},
		{"actorless turn is not permission", model.AgentRunMessage{Role: "user", Content: "Publish Getting started"}, false},
		{"other actor is not permission", model.AgentRunMessage{Role: "user", ActorUserID: stringPointer("someone-else"), Content: "Publish Getting started"}, false},
		{"failed delivery is not permission", model.AgentRunMessage{Role: "user", ActorUserID: &actor, Content: "Publish Getting started", DeliveryStatus: "failed"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := slackLatestPublishRequest([]model.AgentRunMessage{publish, tc.latest}, actor, doc); got != tc.want {
				t.Fatalf("authorized=%v, want %v", got, tc.want)
			}
		})
	}
	if slackLatestPublishRequest([]model.AgentRunMessage{{Role: "assistant", Content: "Publish Getting started"}}, actor, doc) {
		t.Fatal("assistant authorized publishing")
	}
}

func TestSlackPublishingKeepsOtherAgentsSensitive(t *testing.T) {
	commands := NewInternalCommandService(nil, nil, nil, nil, nil, nil, nil, nil)
	ordinary, _ := commands.Definition("docs.publish_document")
	scoped, _ := commands.Definition("docs.publish_document_from_slack")
	if ordinary.RiskLevel() != commandtools.RiskLevelSensitive || scoped.RiskLevel() != commandtools.RiskLevelRoutine {
		t.Fatal("publishing risk policy changed outside the scoped tool")
	}
	if slices.Contains(slackRuntimeTools(), "publish_document") || !slices.Contains(slackRuntimeTools(), slackPublishDocumentTool) {
		t.Fatal("Slack exposes the unscoped publishing tool")
	}
	if (slackAccess{Docs: true, DocsEdit: true}).allowsDocsTool(slackPublishDocumentTool) {
		t.Fatal("edit permission granted publication")
	}
	_, err := commands.Execute(context.Background(), model.InternalCommandContext{}, "docs.publish_document_from_slack", json.RawMessage(`{"document_id":"doc"}`))
	if err == nil {
		t.Fatal("non-Slack caller used scoped publisher")
	}
}

func TestSlackPublishingExecutesOnlyAuthorizedDocument(t *testing.T) {
	docsDB := setupDocsDeletionTestDB(t)
	// Register PostgreSQL's NOW() spelling on this test's SQLite connection.
	sqlDB, err := docsDB.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	connection, err := sqlDB.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	err = connection.Raw(func(driver any) error {
		return driver.(*sqlite3.SQLiteConn).RegisterFunc("NOW", func() string { return time.Now().UTC().Format("2006-01-02 15:04:05") }, true)
	})
	if closeErr := connection.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	spaces := repository.NewDocsSpaceRepository(docsDB)
	docs := repository.NewDocsDocumentRepository(docsDB)
	space := model.DocsSpace{ID: "space", WorkspaceID: "ws", Name: "Internal", Slug: "internal", Type: model.SpaceTypeInternal, Visibility: model.SpaceVisibilityWorkspaceWide, CreatedBy: "writer"}
	if err := docsDB.Create(&space).Error; err != nil {
		t.Fatal(err)
	}
	doc := model.DocsDocument{ID: "doc", WorkspaceID: "ws", SpaceID: space.ID, Title: "Getting started", Status: model.DocStatusDraft, Visibility: model.SpaceVisibilityWorkspaceWide, CreatedBy: "writer"}
	if err := docsDB.Create(&doc).Error; err != nil {
		t.Fatal(err)
	}
	guard, runDB, meta := setupDockExecutionGuardTest(t)
	mustExec(t, runDB, "CREATE TABLE dock_chats(id TEXT PRIMARY KEY, workspace_id TEXT, user_id TEXT, slack_thread BOOLEAN, active_run_id TEXT)")
	mustExec(t, runDB, "INSERT INTO dock_chats VALUES ('dock-1','ws','writer',true,?)", meta.RunID)
	mustExec(t, runDB, `CREATE TABLE agent_run_messages(id TEXT,workspace_id TEXT,run_id TEXT,role TEXT,actor_user_id TEXT,content TEXT,delivery_status TEXT,sequence_no INTEGER,created_at DATETIME)`)
	meta.WorkspaceID, meta.TargetID, meta.ActorID, meta.ActorRole, meta.AgentID = "ws", "ws", "writer", model.RoleMember, "ask-agent"
	input := model.AgentRunInputPayload{AllowedTools: appendPresetTools(slackDocsReadTools, slackDocsWriteTools), Trigger: &model.AgentRunTriggerContext{ActorID: &meta.ActorID, TriggerType: dockChatTriggerType, Context: json.RawMessage(`{"dock_chat_id":"dock-1","slack_thread":true}`)}}
	mustExec(t, runDB, "UPDATE agent_runs SET workspace_id=?,target_id=?,input=? WHERE id=?", "ws", "ws", mustJSON(input), meta.RunID)
	mustExec(t, runDB, "INSERT INTO agent_run_messages VALUES ('human','ws',?,'user','writer','Draft Getting started','sent',1,CURRENT_TIMESTAMP)", meta.RunID)
	svc := NewInternalCommandService(&AgentService{runMessageRepo: repository.NewAgentRunMessageRepository(runDB)}, nil, nil, nil, nil, nil, nil, nil)
	svc.agentRunRepo = guard.agentRunRepo
	svc.dockChatRepo = repository.NewDockChatRepository(runDB)
	svc.authz = authorization.NewAuthzService(nil, nil, nil)
	svc.SetDocsOrganizationServices(NewDocsSpaceService(spaces, nil), nil)
	svc.SetDocsCreateDependencies(NewDocsDocumentService(docs, spaces, nil, false), nil)
	ctx := authorization.WithActor(context.Background(), internalCommandActor(meta))
	args := json.RawMessage(`{"document_id":"doc"}`)
	if _, err := svc.Execute(ctx, meta, "docs.publish_document_from_slack", args); err == nil || !strings.Contains(err.Error(), "reply in Slack") {
		t.Fatalf("draft request should require Slack clarification: %v", err)
	}
	saved, err := docs.GetByID(ctx, "doc")
	if err != nil || saved.Status != model.DocStatusDraft {
		t.Fatal("draft request published document", err)
	}
	mustExec(t, runDB, "UPDATE agent_run_messages SET content='Publish Getting started'")
	duplicate := doc
	duplicate.ID = "another-doc"
	if err := docsDB.Create(&duplicate).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Execute(ctx, meta, "docs.publish_document_from_slack", args); err == nil {
		t.Fatal("ambiguous title authorized publishing")
	}
	mustExec(t, runDB, "UPDATE agent_run_messages SET content='Publish helpin://documents/doc'")
	if _, err := svc.Execute(ctx, meta, "docs.publish_document_from_slack", args); err != nil {
		t.Fatalf("direct publishing request: %v", err)
	}
	saved, err = docs.GetByID(ctx, "doc")
	if err != nil || saved.Status != model.DocStatusPublished {
		t.Fatal("direct request did not publish", err)
	}

	mustExec(t, runDB, "UPDATE dock_chats SET active_run_id='successor'")
	if _, err := svc.Execute(ctx, meta, "docs.publish_document_from_slack", args); err == nil || !strings.Contains(err.Error(), "no longer active") {
		t.Fatalf("superseded run published: %v", err)
	}
	viewer := internalCommandActor(meta)
	viewer.Role = model.RoleViewer
	if _, err := svc.Execute(authorization.WithActor(context.Background(), viewer), meta, "docs.publish_document_from_slack", args); err == nil {
		t.Fatal("publication succeeded after permissions revoked")
	}
}
