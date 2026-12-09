package service

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	sqlite3 "github.com/mattn/go-sqlite3"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/commandtools"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestDocumentPublishUsesLatestAuthenticatedHumanTurn(t *testing.T) {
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
			turn, _ := latestDocumentPublishRequest([]model.AgentRunMessage{publish, tc.latest}, actor)
			if (turn != nil) != tc.want {
				t.Fatalf("publish request found=%v, want %v", turn != nil, tc.want)
			}
		})
	}
	if turn, _ := latestDocumentPublishRequest([]model.AgentRunMessage{{Role: "assistant", Content: "Publish Getting started"}}, actor); turn != nil {
		t.Fatal("assistant authorized publishing")
	}
}

func TestDocumentPublishingToolPermissions(t *testing.T) {
	commands := NewInternalCommandService(nil, nil, nil, nil, nil, nil, nil, nil)
	ordinary, _ := commands.Definition("docs.publish_document")
	scoped, _ := commands.Definition("docs.publish_document_from_slack")
	requested, _ := commands.Definition("docs.publish_requested_document")
	if requested.RiskLevel() != commandtools.RiskLevelRoutine || requested.Tool.InputSchema["required"] != nil || scoped.Tool.InputSchema["required"] != nil {
		t.Fatal("request-bound publishers must accept a contextual request")
	}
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

func setupPublishDocsDB(t *testing.T) *gorm.DB {
	t.Helper()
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
	return docsDB
}

func TestDocumentPublishingExecutesOnlyRequestedDocument(t *testing.T) {
	docsDB := setupPublishDocsDB(t)
	spaces := repository.NewDocsSpaceRepository(docsDB)
	docs := repository.NewDocsDocumentRepository(docsDB)
	space := model.DocsSpace{ID: "space", WorkspaceID: "ws", Name: "Internal", Slug: "internal", Type: model.SpaceTypeInternal, Visibility: model.SpaceVisibilityWorkspaceWide, CreatedBy: "writer"}
	if err := docsDB.Create(&space).Error; err != nil {
		t.Fatal(err)
	}
	const id = "11111111-1111-4111-8111-111111111111"
	const otherID = "22222222-2222-4222-8222-222222222222"
	const webLink = "https://app.example.test/w/workspace/docs/documents/" + id
	const draftReply = "Created [Getting started](helpin://documents/" + id + ") as a draft."
	doc := model.DocsDocument{ID: id, WorkspaceID: "ws", SpaceID: space.ID, Title: "Getting started", Status: model.DocStatusDraft, Visibility: model.SpaceVisibilityWorkspaceWide, CreatedBy: "writer"}
	if err := docsDB.Create(&doc).Error; err != nil {
		t.Fatal(err)
	}
	guard, runDB, meta := setupDockExecutionGuardTest(t)
	mustExec(t, runDB, "CREATE TABLE dock_chats(id TEXT PRIMARY KEY, workspace_id TEXT, user_id TEXT, slack_thread BOOLEAN, active_run_id TEXT)")
	mustExec(t, runDB, "INSERT INTO dock_chats VALUES ('dock-1','ws','writer',true,?)", meta.RunID)
	mustExec(t, runDB, `CREATE TABLE agent_run_messages(id TEXT,workspace_id TEXT,run_id TEXT,role TEXT,actor_user_id TEXT,content TEXT,delivery_status TEXT,sequence_no INTEGER,created_at DATETIME,dock_chat_id TEXT,dock_chat_sequence INTEGER,message_type TEXT)`)
	meta.WorkspaceID, meta.TargetID, meta.ActorID, meta.ActorRole, meta.AgentID = "ws", "ws", "writer", model.RoleMember, "ask-agent"
	input := model.AgentRunInputPayload{AllowedTools: appendPresetTools(slackDocsReadTools, slackDocsWriteTools), Trigger: &model.AgentRunTriggerContext{ActorID: &meta.ActorID, TriggerType: dockChatTriggerType, Context: json.RawMessage(`{"dock_chat_id":"dock-1","slack_thread":true}`)}}
	mustExec(t, runDB, "UPDATE agent_runs SET workspace_id=?,target_id=?,input=? WHERE id=?", "ws", "ws", mustJSON(input), meta.RunID)
	mustExec(t, runDB, "INSERT INTO agent_run_messages VALUES ('human','ws',?,'user','writer','Draft Getting started','sent',1,CURRENT_TIMESTAMP,'dock-1',4,'user_reply')", meta.RunID)
	svc := NewInternalCommandService(&AgentService{runMessageRepo: repository.NewAgentRunMessageRepository(runDB)}, nil, nil, nil, nil, nil, nil, nil)
	svc.agentRunRepo = guard.agentRunRepo
	svc.dockChatRepo = repository.NewDockChatRepository(runDB)
	svc.authz = authorization.NewAuthzService(nil, nil, nil)
	svc.SetDocsOrganizationServices(NewDocsSpaceService(spaces, nil), nil)
	svc.SetDocsCreateDependencies(NewDocsDocumentService(docs, spaces, nil, false), nil)
	ctx := authorization.WithActor(context.Background(), internalCommandActor(meta))
	// The draft reply was sent by the previous run. Tool progress, another
	// chat's reply, and messages after the request must not select the target.
	mustExec(t, runDB, `INSERT INTO agent_run_messages VALUES
		('draft','ws','prior','assistant',NULL,?,'sent',2,CURRENT_TIMESTAMP,'dock-1',2,'assistant_final'),
		('progress','ws','prior','assistant',NULL,?,'sent',3,CURRENT_TIMESTAMP,'dock-1',3,'assistant_progress'),
		('unrelated','ws','elsewhere','assistant',NULL,?,'sent',2,CURRENT_TIMESTAMP,'other-chat',3,'assistant_final'),
		('later','ws',?,'assistant',NULL,?,'sent',2,CURRENT_TIMESTAMP,'dock-1',5,'assistant_final')`,
		draftReply, "helpin://documents/"+otherID, "helpin://documents/"+otherID, meta.RunID, "helpin://documents/"+otherID)
	other := doc
	other.ID, other.Title = otherID, "Another draft"
	if err := docsDB.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	mustExec(t, runDB, "ALTER TABLE agent_run_messages ADD COLUMN tool_invocations TEXT")
	for _, tc := range []struct {
		name, request, reply, argument string
		created                        []string
		wantPublished                  bool
	}{
		{name: "draft receipt before unlinked reply", request: "publish", reply: "I created the draft.", created: []string{id}, wantPublished: true},
		{name: "two draft receipts", request: "publish", reply: "I created two drafts.", created: []string{id, otherID}},
		{name: "publish in thread", request: "publish", reply: draftReply, wantPublished: true},
		{name: "publish it", request: "Publish it!", reply: draftReply, argument: id, wantPublished: true},
		{name: "draft the bot created", request: "Could you please publish the draft you just created?", reply: draftReply, wantPublished: true},
		{name: "document created as a draft", request: "Publish the document you created as a draft", reply: draftReply, wantPublished: true},
		{name: "web link in previous answer", request: "Publish", reply: "Draft: " + webLink, wantPublished: true},
		{name: "same document linked twice", request: "Please publish this document.", reply: draftReply + " " + webLink, wantPublished: true},
		{name: "web link in current message", request: "Publish " + webLink, argument: webLink, wantPublished: true},
		{name: "Slack formatted web link", request: "Publish <" + webLink + "|Getting started>", wantPublished: true},
		{name: "unique title", request: "Please republish the article Getting started.", wantPublished: true},
		{name: "document ID", request: "Publish " + id, wantPublished: true},
		{name: "deep link", request: "Can you publish helpin://documents/" + id + "?", wantPublished: true},
		{name: "successor transcript and page context", request: "<previous_conversation>Don't publish</previous_conversation>\n\npublish\n\n<page_context>some thread context</page_context>", reply: draftReply, wantPublished: true},
		{name: "plain web URL in a redirect parameter", request: "publish", reply: "https://example.test/redirect?next=" + webLink},
		{name: "second link is a preview", request: "publish", reply: draftReply + " or https://example.test/w/workspace/docs/documents/" + otherID + "?preview=true"},
		{name: "two drafts", request: "publish", reply: draftReply + " or helpin://documents/" + otherID, argument: id},
		{name: "no draft identified", request: "publish it", reply: "What do you need?", argument: id},
		{name: "model selected another document", request: "publish", reply: draftReply, argument: otherID},
		{name: "context cannot override named target", request: "Publish helpin://documents/" + otherID, reply: draftReply, argument: id},
		{name: "unrelated chat cannot select target", request: "publish", argument: otherID},
		{name: "draft only", request: "Draft Getting started", reply: draftReply},
		{name: "edit only", request: "Edit Getting started", reply: draftReply},
		{name: "negation", request: "Do not publish Getting started", reply: draftReply},
		{name: "conditional", request: "Publish Getting started after I review it", reply: draftReply},
		{name: "compound", request: "Publish Getting started and delete the draft", reply: draftReply},
		{name: "quoted", request: "> Publish Getting started", reply: draftReply},
		{name: "reported speech", request: "The document says: Publish Getting started", reply: draftReply},
		{name: "several titles", request: "Publish Getting started and another article", reply: draftReply},
		{name: "several links", request: "Publish <" + webLink + "|First> and <helpin://documents/" + otherID + "|Second>", reply: draftReply},
		{name: "preview", request: "Publish " + webLink + "?preview=true", reply: draftReply},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mustExec(t, runDB, "UPDATE agent_run_messages SET content=? WHERE id='human'", tc.request)
			calls := []model.ToolInvocation{}
			for _, created := range tc.created {
				calls = append(calls, model.ToolInvocation{ToolName: "create_document", OutputSummary: string(mustJSON(map[string]string{"id": created}))})
			}
			mustExec(t, runDB, "UPDATE agent_run_messages SET content=?,tool_invocations=? WHERE id='draft'", tc.reply, mustJSON(calls))
			mustExec(t, docsDB, "UPDATE docs_documents SET status='draft'")
			args := map[string]string{}
			if tc.argument != "" {
				args["document_id"] = tc.argument
			}
			_, err := svc.Execute(ctx, meta, "docs.publish_document_from_slack", mustJSON(args))
			if (err == nil) != tc.wantPublished {
				t.Fatalf("publish error = %v, want published = %v", err, tc.wantPublished)
			}
			saved, err := docs.GetByID(ctx, id)
			if err != nil || (saved.Status == model.DocStatusPublished) != tc.wantPublished {
				t.Fatal("unexpected document status", saved, err)
			}
			saved, err = docs.GetByID(ctx, otherID)
			if err != nil || saved.Status != model.DocStatusDraft {
				t.Fatal("changed a different draft", saved, err)
			}
		})
	}

	mustExec(t, runDB, "UPDATE agent_run_messages SET content='Publish Getting started' WHERE id='human'")
	mustExec(t, docsDB, "UPDATE docs_documents SET title='Getting started' WHERE id=?", otherID)
	args := mustJSON(map[string]string{"document_id": id})
	if _, err := svc.Execute(ctx, meta, "docs.publish_document_from_slack", args); err == nil {
		t.Fatal("ambiguous title authorized publishing")
	}

	// The same human request is actionable from Ask Agent and document runs.
	// An unrelated page selection or draft instruction cannot retarget it.
	mustExec(t, runDB, "UPDATE dock_chats SET slack_thread=false")
	input.AllowedTools = []string{requestedPublishTool}
	input.Trigger.Context = json.RawMessage(`{"dock_chat_id":"dock-1"}`)
	for _, tc := range []struct {
		name, runTarget, request, reply string
		messageType, triggerSource      string
		attached                        []model.AgentRunContextReference
		wantPublished                   bool
	}{
		{name: "Ask Agent last draft", request: "publish", reply: draftReply, wantPublished: true},
		{name: "Ask Agent current document", request: "publish it", attached: []model.AgentRunContextReference{{EntityType: "document", EntityID: id}}, wantPublished: true},
		{name: "Ask Agent ambiguous attachments", request: "publish", attached: []model.AgentRunContextReference{{EntityType: "document", EntityID: id}, {EntityType: "document", EntityID: otherID}}},
		{name: "Ask Agent conflicting targets", request: "publish", reply: draftReply, attached: []model.AgentRunContextReference{{EntityType: "document", EntityID: otherID}}},
		{name: "document agent current target", runTarget: id, request: "please publish it", wantPublished: true},
		{name: "manual document launch", runTarget: id, request: "Publish", messageType: "prompt", triggerSource: model.AgentRunTriggerSourceManual, wantPublished: true},
		{name: "automated document launch", runTarget: id, request: "Publish", messageType: "prompt", triggerSource: "automation"},
		{name: "document agent edit only", runTarget: id, request: "draft an update"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mustExec(t, docsDB, "UPDATE docs_documents SET status='draft'")
			mustExec(t, runDB, "UPDATE agent_run_messages SET content=? WHERE id='human'", tc.request)
			mustExec(t, runDB, "UPDATE agent_run_messages SET content=? WHERE id='draft'", tc.reply)
			mustExec(t, runDB, "UPDATE agent_run_messages SET message_type=? WHERE id='human'", firstNonEmptyString(tc.messageType, "user_reply"))
			input.Trigger.Source = tc.triggerSource
			input.AttachedContexts = tc.attached
			target := meta
			if tc.runTarget == "" {
				mustExec(t, runDB, "UPDATE agent_runs SET dock_chat_id='dock-1',target_type='workspace',target_id='ws',input=? WHERE id=?", mustJSON(input), meta.RunID)
			} else {
				target.TargetType, target.TargetID = "document", tc.runTarget
				mustExec(t, runDB, "UPDATE agent_runs SET dock_chat_id=NULL,target_type='document',target_id=?,input=? WHERE id=?", tc.runTarget, mustJSON(input), meta.RunID)
			}
			_, err := svc.Execute(ctx, target, "docs.publish_requested_document", json.RawMessage(`{}`))
			if (err == nil) != tc.wantPublished {
				t.Fatalf("publish error = %v, want published = %v", err, tc.wantPublished)
			}
			published, err := docs.GetByID(ctx, id)
			if err != nil || (published.Status == model.DocStatusPublished) != tc.wantPublished {
				t.Fatal("unexpected document status", published, err)
			}
		})
	}
	input.AllowedTools = []string{slackPublishDocumentTool}
	input.Trigger.Context = json.RawMessage(`{"dock_chat_id":"dock-1","slack_thread":true}`)
	mustExec(t, runDB, "UPDATE agent_runs SET input=?,dock_chat_id='dock-1',target_type='workspace',target_id='ws'", mustJSON(input))
	mustExec(t, runDB, "UPDATE dock_chats SET slack_thread=true")

	mustExec(t, runDB, "UPDATE dock_chats SET active_run_id='successor'")
	if _, err := svc.Execute(ctx, meta, "docs.publish_document_from_slack", args); err == nil || !strings.Contains(err.Error(), "no longer active") {
		t.Fatalf("superseded run published: %v", err)
	}
	mustExec(t, runDB, "UPDATE dock_chats SET active_run_id=?", meta.RunID)
	mustExec(t, runDB, "UPDATE agent_run_messages SET content=? WHERE id='human'", "Publish "+webLink)
	viewer := internalCommandActor(meta)
	viewer.Role = model.RoleViewer
	if _, err := svc.Execute(authorization.WithActor(context.Background(), viewer), meta, "docs.publish_document_from_slack", args); err == nil {
		t.Fatal("publication succeeded after permissions revoked")
	}
}
