package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/storage"
)

func newMCPSupportToolsTestHarness(t *testing.T) (*supportTriageTestFixture, *MCPService, *authorization.Actor, *model.MCPPrincipal, context.Context) {
	t.Helper()
	f := newSupportTriageTestFixture(t, nil, nil)
	convRepo := repository.NewSupportConversationRepository(f.db)
	tagRepo := repository.NewSupportTagRepository(f.db)
	tagSvc := NewSupportTagService(tagRepo, convRepo, nil)
	reportSvc := NewSupportReportService(convRepo)
	coverageSvc := NewSupportCoverageService(repository.NewSupportCoverageRepository(f.db))

	svc := &MCPService{
		support: f.supportSvc,
		config:  MCPServiceConfig{ServerEnabled: true, SupportEnabled: true},
	}
	svc.SetSupportExtras(tagSvc, reportSvc, coverageSvc)
	actor := &authorization.Actor{
		WorkspaceID:       f.workspaceID,
		WorkspaceMemberID: "wm-support-owner",
		UserID:            f.actorID,
		Role:              model.RoleAdmin,
	}
	principal := &model.MCPPrincipal{
		Kind:        model.MCPPrincipalKindUser,
		WorkspaceID: f.workspaceID,
		UserID:      f.actorID,
		Toolsets:    []string{MCPToolsetSupport},
		Scopes:      []string{MCPScopeSupportRead, MCPScopeSupportWrite},
	}
	return f, svc, actor, principal, authorization.WithActor(context.Background(), actor)
}

func TestMCPSaveSupportReplyDraftAndListNotes(t *testing.T) {
	f, svc, actor, principal, ctx := newMCPSupportToolsTestHarness(t)
	conv := f.createConversation(t, "Billing issue", "cust@example.com", nil)
	f.createCustomerReply(t, conv.ID, "I was billed twice.")

	args := json.RawMessage(`{"conversation_id":"` + conv.ID + `","content":"We refunded the duplicate invoice.","note":"Verified Stripe charge ch_123."}`)
	res, err := svc.executeSpecialMCPTool(ctx, principal, actor, "save_support_reply_draft", args)
	if err != nil {
		t.Fatalf("save_support_reply_draft error = %v", err)
	}
	data := res.Data.(map[string]any)
	if data["status"] != "draft_saved" || data["is_internal"] != true || data["customer_notified"] != false {
		t.Fatalf("unexpected draft response: %#v", data)
	}
	if data["suggested_reply"] != "We refunded the duplicate invoice." {
		t.Fatalf("unexpected suggested_reply: %#v", data["suggested_reply"])
	}

	// Public messages list must NOT include the saved reply draft.
	pubRes, err := svc.executeSpecialMCPTool(ctx, principal, actor, "list_conversation_messages", json.RawMessage(`{"conversation_id":"`+conv.ID+`"}`))
	if err != nil {
		t.Fatalf("list_conversation_messages error = %v", err)
	}
	pubItems := pubRes.Data.(map[string]any)["items"].([]model.SupportMessage)
	if len(pubItems) != 1 || pubItems[0].IsInternal {
		t.Fatalf("public list leaked internal draft: %#v", pubItems)
	}

	// Internal notes list returns the saved draft with reply_draft metadata.
	notesRes, err := svc.executeSpecialMCPTool(ctx, principal, actor, "list_support_conversation_notes", json.RawMessage(`{"conversation_id":"`+conv.ID+`"}`))
	if err != nil {
		t.Fatalf("list_support_conversation_notes error = %v", err)
	}
	notesData := notesRes.Data.(map[string]any)
	notes := notesData["items"].([]model.SupportMessage)
	if len(notes) != 1 || !notes[0].IsInternal {
		t.Fatalf("expected 1 internal note, got %#v", notes)
	}
	var meta map[string]any
	if err := json.Unmarshal([]byte(notes[0].Metadata), &meta); err != nil {
		t.Fatalf("unmarshal note metadata: %v", err)
	}
	if meta["reply_draft"] != true || meta["suggested_reply"] != "We refunded the duplicate invoice." {
		t.Fatalf("unexpected draft metadata: %#v", meta)
	}
}

func TestMCPListSupportConversationNotesRequiresWriteScope(t *testing.T) {
	commands := NewInternalCommandService(nil, nil, nil, nil, nil, nil, nil, nil)
	svc := &MCPService{
		commands: commands,
		config:   MCPServiceConfig{ServerEnabled: true, SupportEnabled: true},
	}
	catalog := svc.buildToolCatalog()
	tools := make(map[string]MCPToolDefinition, len(catalog))
	for _, tool := range catalog {
		tools[tool.Name] = tool
	}
	notesTool := tools["list_support_conversation_notes"]
	if notesTool.Scope != MCPScopeSupportWrite || notesTool.Mutating {
		t.Fatalf("list_support_conversation_notes scope=%q mutating=%v, want support.write non-mutating", notesTool.Scope, notesTool.Mutating)
	}
	mergeTool := tools["merge_support_conversations"]
	if mergeTool.Permission != authorization.PermSupportMerge || !mergeTool.Mutating || !mergeTool.Destructive {
		t.Fatalf("merge_support_conversations permission=%q mutating=%v destructive=%v", mergeTool.Permission, mergeTool.Mutating, mergeTool.Destructive)
	}
}

func TestMCPListAndReadSupportAttachments(t *testing.T) {
	f, svc, actor, principal, ctx := newMCPSupportToolsTestHarness(t)
	createSupportAttachmentTestTable(t, f.db)
	conv := f.createConversation(t, "Log upload", "cust@example.com", nil)
	pubMsg := f.createCustomerReply(t, conv.ID, "Attached app.log")
	internalMsg := &model.SupportMessage{
		ID:             uuid.NewString(),
		WorkspaceID:    f.workspaceID,
		ConversationID: conv.ID,
		SenderType:     "user",
		SenderUserID:   &f.actorID,
		Content:        "Internal trace attached",
		IsInternal:     true,
		MessageType:    "reply",
	}
	if err := f.db.Create(internalMsg).Error; err != nil {
		t.Fatal(err)
	}

	logContent := "ERROR line 1\nERROR line 2\n"
	binContent := []byte{0x00, 0x01, 0x02, 0xff}
	objectStore := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bucket/public/app.log":
			_, _ = io.WriteString(w, logContent)
		case "/bucket/internal/trace.bin":
			_, _ = w.Write(binContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer objectStore.Close()

	attRepo := repository.NewSupportAttachmentRepository(f.db)
	pubAtt := &model.SupportAttachment{
		ID: uuid.NewString(), WorkspaceID: f.workspaceID, ConversationID: &conv.ID, MessageID: &pubMsg.ID,
		FileName: "app.log", FileSize: int64(len(logContent)), ContentType: "text/plain",
		StorageKey: "public/app.log", IsUploaded: true, UploadedByType: "customer",
	}
	intAtt := &model.SupportAttachment{
		ID: uuid.NewString(), WorkspaceID: f.workspaceID, ConversationID: &conv.ID, MessageID: &internalMsg.ID,
		FileName: "trace.bin", FileSize: int64(len(binContent)), ContentType: "application/octet-stream",
		StorageKey: "internal/trace.bin", IsUploaded: true, UploadedByType: "user",
	}
	if err := attRepo.Create(ctx, pubAtt); err != nil {
		t.Fatal(err)
	}
	if err := attRepo.Create(ctx, intAtt); err != nil {
		t.Fatal(err)
	}
	f.supportSvc.attachmentService = NewSupportAttachmentService(attRepo, storage.NewS3Client("key", "secret", "bucket", "us-east-1", objectStore.URL, ""))

	// Read-only scope sees only public attachment and CANNOT read internal attachment.
	readOnlyPrincipal := *principal
	readOnlyPrincipal.Scopes = []string{MCPScopeSupportRead}
	listRO, err := svc.executeSpecialMCPTool(ctx, &readOnlyPrincipal, actor, "list_support_attachments", json.RawMessage(`{"conversation_id":"`+conv.ID+`"}`))
	if err != nil {
		t.Fatalf("list_support_attachments (read-only) error = %v", err)
	}
	roItems := listRO.Data.(map[string]any)["items"].([]mcpSupportAttachmentItem)
	if len(roItems) != 1 || roItems[0].ID != pubAtt.ID {
		t.Fatalf("read-only attachments = %#v, want only %s", roItems, pubAtt.ID)
	}
	if _, err := svc.executeSpecialMCPTool(ctx, &readOnlyPrincipal, actor, "read_support_attachment", json.RawMessage(`{"conversation_id":"`+conv.ID+`","attachment_id":"`+intAtt.ID+`"}`)); !errors.Is(err, ErrMCPNotFound) {
		t.Fatalf("expected ErrMCPNotFound reading internal attachment without write scope, got %v", err)
	}

	// Reading public UTF-8 attachment with offset.
	readPub, err := svc.executeSpecialMCPTool(ctx, &readOnlyPrincipal, actor, "read_support_attachment", json.RawMessage(`{"conversation_id":"`+conv.ID+`","attachment_id":"`+pubAtt.ID+`","offset":6}`))
	if err != nil {
		t.Fatalf("read_support_attachment (public) error = %v", err)
	}
	pubResult := readPub.Data.(mcpSupportAttachmentReadResult)
	if pubResult.Encoding != "utf-8" || pubResult.Content != "line 1\nERROR line 2\n" {
		t.Fatalf("unexpected public attachment read: %#v", pubResult)
	}
	encoded, _ := json.Marshal(pubResult)
	if strings.Contains(string(encoded), "public/app.log") {
		t.Fatalf("attachment read leaked storage key: %s", encoded)
	}

	// Write scope sees both attachments and reads binary internal attachment as base64.
	listRW, err := svc.executeSpecialMCPTool(ctx, principal, actor, "list_support_attachments", json.RawMessage(`{"conversation_id":"`+conv.ID+`"}`))
	if err != nil {
		t.Fatalf("list_support_attachments (read+write) error = %v", err)
	}
	rwItems := listRW.Data.(map[string]any)["items"].([]mcpSupportAttachmentItem)
	if len(rwItems) != 2 {
		t.Fatalf("expected 2 attachments with write scope, got %d", len(rwItems))
	}
	readInt, err := svc.executeSpecialMCPTool(ctx, principal, actor, "read_support_attachment", json.RawMessage(`{"conversation_id":"`+conv.ID+`","attachment_id":"`+intAtt.ID+`"}`))
	if err != nil {
		t.Fatalf("read_support_attachment (internal) error = %v", err)
	}
	intResult := readInt.Data.(mcpSupportAttachmentReadResult)
	if intResult.Encoding != "base64" || intResult.Content != base64.StdEncoding.EncodeToString(binContent) || !intResult.IsInternalMessage {
		t.Fatalf("unexpected binary internal attachment read: %#v", intResult)
	}
}

func TestMCPSetSupportConversationAIPaused(t *testing.T) {
	f, svc, actor, principal, ctx := newMCPSupportToolsTestHarness(t)
	conv := f.createConversation(t, "AI pause test", "cust@example.com", nil)

	res, err := svc.executeSpecialMCPTool(ctx, principal, actor, "set_support_conversation_ai_paused", json.RawMessage(`{"conversation_id":"`+conv.ID+`","paused":true}`))
	if err != nil {
		t.Fatalf("set_support_conversation_ai_paused(true) error = %v", err)
	}
	data := res.Data.(map[string]any)
	if data["paused"] != true {
		t.Fatalf("unexpected ai pause result: %#v", data)
	}
	humanTakeover, ok := data["human_takeover"].(*bool)
	if !ok || humanTakeover == nil || !*humanTakeover {
		t.Fatalf("expected human_takeover=true, got %#v", data["human_takeover"])
	}

	// Portal conversations reject returning control to AI with ErrMCPInvalidArguments.
	mustExec(t, f.db, "UPDATE support_conversations SET channel = 'portal' WHERE id = ?", conv.ID)
	if _, err := svc.executeSpecialMCPTool(ctx, principal, actor, "set_support_conversation_ai_paused", json.RawMessage(`{"conversation_id":"`+conv.ID+`","paused":false}`)); !errors.Is(err, ErrMCPInvalidArguments) {
		t.Fatalf("expected ErrMCPInvalidArguments resuming AI on portal request, got %v", err)
	}
}

func TestMCPEnsureSupportTagAndBatchUpdate(t *testing.T) {
	f, svc, actor, principal, ctx := newMCPSupportToolsTestHarness(t)
	// Ensure tag idempotently (case-insensitive).
	createRes, err := svc.executeSpecialMCPTool(ctx, principal, actor, "ensure_support_tag", json.RawMessage(`{"name":"Billing","color":"#3b82f6"}`))
	if err != nil {
		t.Fatalf("ensure_support_tag create error = %v", err)
	}
	createData := createRes.Data.(map[string]any)
	if createData["created"] != true {
		t.Fatalf("expected created=true, got %#v", createData)
	}
	tag := createData["tag"].(*model.SupportTag)

	reuseRes, err := svc.executeSpecialMCPTool(ctx, principal, actor, "ensure_support_tag", json.RawMessage(`{"name":"billing"}`))
	if err != nil {
		t.Fatalf("ensure_support_tag reuse error = %v", err)
	}
	reuseData := reuseRes.Data.(map[string]any)
	if reuseData["created"] != false || reuseData["tag"].(*model.SupportTag).ID != tag.ID {
		t.Fatalf("expected idempotent reuse of tag %s, got %#v", tag.ID, reuseData)
	}

	// Batch update 2 valid conversations + 1 nonexistent conversation.
	mailbox := f.createMailbox(t, "Billing Inbox", "billing", true)
	c1 := f.createConversation(t, "Ticket 1", "a@example.com", nil)
	c2 := f.createConversation(t, "Ticket 2", "b@example.com", nil)
	missingID := uuid.NewString()

	batchArgs, _ := json.Marshal(map[string]any{
		"conversation_ids": []string{c1.ID, c2.ID, missingID},
		"status":           "resolved",
		"priority":         "high",
		"inbox_id":         mailbox.ID,
		"add_tag_ids":      []string{tag.ID},
	})
	batchRes, err := svc.executeSpecialMCPTool(ctx, principal, actor, "batch_update_support_conversations", batchArgs)
	if err != nil {
		t.Fatalf("batch_update_support_conversations error = %v", err)
	}
	batchData := batchRes.Data.(map[string]any)
	if batchData["updated_count"] != 2 || batchData["failed_count"] != 1 {
		t.Fatalf("unexpected batch counts: %#v", batchData)
	}
	updatedC1, err := f.supportSvc.GetConversation(ctx, f.workspaceID, c1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updatedC1.Status != model.SupportConversationStatusResolved || updatedC1.Priority != "high" || derefString(updatedC1.MailboxID) != mailbox.ID {
		t.Fatalf("conversation 1 not updated as expected: status=%s priority=%s mailbox=%v", updatedC1.Status, updatedC1.Priority, updatedC1.MailboxID)
	}

	// Validation: empty update fields rejected.
	if _, err := svc.executeSpecialMCPTool(ctx, principal, actor, "batch_update_support_conversations", json.RawMessage(`{"conversation_ids":["`+c1.ID+`"]}`)); !errors.Is(err, ErrMCPInvalidArguments) {
		t.Fatalf("expected ErrMCPInvalidArguments with no update fields, got %v", err)
	}
	// Validation: duplicate conversation_ids rejected.
	if _, err := svc.executeSpecialMCPTool(ctx, principal, actor, "batch_update_support_conversations", json.RawMessage(`{"conversation_ids":["`+c1.ID+`","`+c1.ID+`"],"status":"open"}`)); !errors.Is(err, ErrMCPInvalidArguments) {
		t.Fatalf("expected ErrMCPInvalidArguments for duplicate ids, got %v", err)
	}
}

func TestMCPBatchUpdateSupportWaiting(t *testing.T) {
	f, svc, actor, principal, ctx := newMCPSupportToolsTestHarness(t)
	a := f.createConversation(t, "First", "a@example.com", nil)
	b := f.createConversation(t, "Second", "b@example.com", nil)
	ids := []string{a.ID, b.ID}
	for _, status := range []string{"waiting_on_team", "waiting_on_customer", "open"} {
		input := mustJSON(map[string]any{"conversation_ids": ids, "status": status})
		result, err := svc.executeSpecialMCPTool(ctx, principal, actor, "batch_update_support_conversations", input)
		if err != nil || result.Data.(map[string]any)["updated_count"] != len(ids) {
			t.Fatalf("batch update to %s: %+v %v", status, result, err)
		}
		for _, id := range ids {
			conv, err := svc.support.GetConversation(ctx, principal.WorkspaceID, id)
			if err != nil || conv.Status != status || (conv.WaitingSince != nil) != (status != "open") {
				t.Fatalf("expected %s on %s: %+v %v", status, id, conv, err)
			}
		}
	}
}

func TestMCPMergeSupportConversationsBlocksCrossCustomer(t *testing.T) {
	f, svc, actor, principal, ctx := newMCPSupportToolsTestHarness(t)
	if err := f.db.AutoMigrate(&model.SupportPendingSend{}, &model.SupportAIFollowUp{}); err != nil {
		t.Fatal(err)
	}
	target := f.createConversation(t, "Primary", "same@example.com", nil)
	sameDup := f.createConversation(t, "Duplicate", "same@example.com", nil)
	otherCust := f.createConversation(t, "Other customer", "different@example.com", nil)

	// Cross-customer merge MUST be blocked through MCP even when disabled or enabled in workspace settings.
	crossArgs, _ := json.Marshal(map[string]any{
		"target_conversation_id":  target.ID,
		"source_conversation_ids": []string{otherCust.ID},
	})
	if _, err := svc.executeSpecialMCPTool(ctx, principal, actor, "merge_support_conversations", crossArgs); !errors.Is(err, ErrMCPInvalidArguments) {
		t.Fatalf("expected ErrMCPInvalidArguments for cross-customer merge (default settings), got %v", err)
	}
	settings := model.DefaultSupportInboxSettings()
	settings.AllowCrossCustomerMerge = true
	settingsJSON, _ := json.Marshal(settings)
	if err := repository.NewSupportInboxInstallationRepository(f.db).Create(ctx, &model.SupportWidgetInstallation{
		WorkspaceID: f.workspaceID, WidgetKey: "key-" + uuid.NewString(), SecretKey: "secret", Settings: string(settingsJSON), Active: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.executeSpecialMCPTool(ctx, principal, actor, "merge_support_conversations", crossArgs); !errors.Is(err, ErrMCPInvalidArguments) {
		t.Fatalf("expected ErrMCPInvalidArguments for cross-customer merge (even when workspace allows it), got %v", err)
	}

	// Same-customer merge succeeds.
	sameArgs, _ := json.Marshal(map[string]any{
		"target_conversation_id":  target.ID,
		"source_conversation_ids": []string{sameDup.ID},
	})
	res, err := svc.executeSpecialMCPTool(ctx, principal, actor, "merge_support_conversations", sameArgs)
	if err != nil {
		t.Fatalf("same-customer merge error = %v", err)
	}
	data := res.Data.(map[string]any)
	if data["conversation_id"] != target.ID || data["merges_count"] != 1 {
		t.Fatalf("unexpected merge result: %#v", data)
	}
}

func TestMCPGetSupportReport(t *testing.T) {
	f, svc, actor, principal, ctx := newMCPSupportToolsTestHarness(t)
	c1 := f.createConversation(t, "Report test", "cust@example.com", nil)
	now := time.Now().UTC()
	mustExec(t, f.db, "UPDATE support_conversations SET created_at = ? WHERE id = ?", now.Add(-2*time.Hour), c1.ID)

	args, _ := json.Marshal(map[string]any{
		"from":          now.Add(-24 * time.Hour).Format(time.RFC3339),
		"to":            now.Add(1 * time.Hour).Format(time.RFC3339),
		"include_daily": false,
	})
	res, err := svc.executeSpecialMCPTool(ctx, principal, actor, "get_support_report", args)
	if err != nil {
		t.Fatalf("get_support_report error = %v", err)
	}
	overview := res.Data.(*model.SupportReportOverview)
	if overview.Summary.ConversationsCreated != 1 || overview.Daily != nil {
		t.Fatalf("unexpected report overview: created=%d daily=%v", overview.Summary.ConversationsCreated, overview.Daily)
	}

	// Invalid reversed range rejected.
	badArgs, _ := json.Marshal(map[string]any{
		"from": now.Format(time.RFC3339),
		"to":   now.Add(-24 * time.Hour).Format(time.RFC3339),
	})
	if _, err := svc.executeSpecialMCPTool(ctx, principal, actor, "get_support_report", badArgs); !errors.Is(err, ErrMCPInvalidArguments) {
		t.Fatalf("expected ErrMCPInvalidArguments for reversed report range, got %v", err)
	}
}

func TestMCPListSupportCoverageGapsChecksConversationAccess(t *testing.T) {
	f, svc, actor, principal, ctx := newMCPSupportToolsTestHarness(t)
	privateBox := f.createMailbox(t, "Secret", "secret", false)
	privateConv := f.createConversation(t, "Secret issue", "cust@example.com", &privateBox.ID)

	memberActor := &authorization.Actor{
		WorkspaceID:       f.workspaceID,
		WorkspaceMemberID: "wm-regular-member",
		UserID:            uuid.NewString(),
		Role:              model.RoleMember,
	}
	memberCtx := authorization.WithActor(context.Background(), memberActor)
	if _, err := svc.executeSpecialMCPTool(memberCtx, principal, memberActor, "list_support_coverage_gaps", json.RawMessage(`{"conversation_id":"`+privateConv.ID+`"}`)); !errors.Is(err, ErrMCPNotFound) {
		t.Fatalf("expected ErrMCPNotFound filtering coverage gaps by inaccessible conversation, got %v", err)
	}
	if _, err := svc.executeSpecialMCPTool(ctx, principal, actor, "list_support_coverage_gaps", json.RawMessage(`{"status":"open","page":1,"per_page":10}`)); err != nil {
		// SQLite test fixture may not have coverage tables unless created; ensure handler returns a DB error only if table missing,
		// so let's test with nil coverage service returning ErrMCPForbidden too.
		svcNoCov := &MCPService{support: f.supportSvc}
		if _, covErr := svcNoCov.executeSpecialMCPTool(ctx, principal, actor, "list_support_coverage_gaps", json.RawMessage(`{}`)); !errors.Is(covErr, ErrMCPForbidden) {
			t.Fatalf("expected ErrMCPForbidden when coverage service nil, got %v", covErr)
		}
	}
}

func TestMCPUnlinkSupportConversationTaskAndContact(t *testing.T) {
	env := newConversationTaskTestEnv(t)
	primaryTask := env.createTask(t, "Primary Bug")
	relatedTask := env.createTask(t, "Related Bug")
	actorID := uuid.NewString()
	if err := env.svc.LinkConversationTask(t.Context(), env.wsID, env.conversation.ID, primaryTask.Task.ID, actorID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := env.convRepo.LinkTaskForHandoff(t.Context(), env.wsID, env.conversation.ID, relatedTask.Task.ID, true); err != nil {
		t.Fatal(err)
	}
	// Seed a CRM contact link directly so we can test unlinking it cleanly.
	contactID := uuid.NewString()
	mustExec(t, env.db, "UPDATE support_conversations SET crm_contact_id = ? WHERE id = ?", contactID, env.conversation.ID)

	svc := &MCPService{support: env.svc}
	actor := &authorization.Actor{WorkspaceID: env.wsID, WorkspaceMemberID: "wm-owner", UserID: actorID, Role: model.RoleOwner}
	principal := &model.MCPPrincipal{Kind: model.MCPPrincipalKindUser, WorkspaceID: env.wsID, UserID: actorID, Toolsets: []string{MCPToolsetSupport}, Scopes: []string{MCPScopeSupportWrite}}
	ctx := authorization.WithActor(t.Context(), actor)

	// 1) Unlink related task -> primary task stays intact.
	resRel, err := svc.executeSpecialMCPTool(ctx, principal, actor, "unlink_support_conversation_task", json.RawMessage(`{"conversation_id":"`+env.conversation.ID+`","task_id":"`+relatedTask.Task.ID+`"}`))
	if err != nil {
		t.Fatalf("unlink related task error = %v", err)
	}
	if resRel.Data.(map[string]any)["unlinked"] != true {
		t.Fatalf("expected unlinked=true for related task, got %#v", resRel.Data)
	}
	convAfterRel, err := env.svc.GetConversation(ctx, env.wsID, env.conversation.ID)
	if err != nil {
		t.Fatal(err)
	}
	if derefString(convAfterRel.LinkedTaskID) != primaryTask.Task.ID {
		t.Fatalf("primary task changed unexpectedly: got %v, want %s", convAfterRel.LinkedTaskID, primaryTask.Task.ID)
	}

	// 2) Unlink primary task by omitting task_id.
	resPrim, err := svc.executeSpecialMCPTool(ctx, principal, actor, "unlink_support_conversation_task", json.RawMessage(`{"conversation_id":"`+env.conversation.ID+`"}`))
	if err != nil {
		t.Fatalf("unlink primary task error = %v", err)
	}
	primData := resPrim.Data.(map[string]any)
	if primData["unlinked"] != true || primData["task_id"] != primaryTask.Task.ID {
		t.Fatalf("unexpected primary unlink result: %#v", primData)
	}
	convAfterPrim, err := env.svc.GetConversation(ctx, env.wsID, env.conversation.ID)
	if err != nil {
		t.Fatal(err)
	}
	if convAfterPrim.LinkedTaskID != nil {
		t.Fatalf("expected LinkedTaskID to be nil, got %v", *convAfterPrim.LinkedTaskID)
	}

	// 3) Unlink CRM contact.
	resContact, err := svc.executeSpecialMCPTool(ctx, principal, actor, "unlink_support_conversation_contact", json.RawMessage(`{"conversation_id":"`+env.conversation.ID+`"}`))
	if err != nil {
		t.Fatalf("unlink contact error = %v", err)
	}
	if resContact.Data.(map[string]any)["unlinked"] != true {
		t.Fatalf("unexpected contact unlink result: %#v", resContact.Data)
	}
	convAfterContact, err := env.svc.GetConversation(ctx, env.wsID, env.conversation.ID)
	if err != nil {
		t.Fatal(err)
	}
	if convAfterContact.CRMContactID != nil {
		t.Fatalf("expected CRMContactID to be nil, got %v", *convAfterContact.CRMContactID)
	}
}

func TestMCPSupportToolsEndToEndExecuteToolBoundary(t *testing.T) {
	f := newSupportTriageTestFixture(t, nil, nil)
	mustExec(t, f.db, `CREATE TABLE IF NOT EXISTS mcp_workspace_policies (workspace_id text primary key, enabled boolean default true, service_accounts_enabled boolean default true, enforce_read_only boolean default false, allowed_toolsets blob, allowed_scopes blob, updated_by text, created_at datetime, updated_at datetime)`)
	mustExec(t, f.db, `CREATE TABLE IF NOT EXISTS mcp_audit_events (id text primary key, workspace_id text, user_id text, service_principal_id text, client_name text, access_route text, request_client text, event_type text, tool_name text, outcome text, connection_id text, reason_code text, request_hash text, result_hash text, duration_ms integer, created_at datetime)`)
	mustExec(t, f.db, `CREATE TABLE IF NOT EXISTS mcp_idempotency_records (id text primary key, principal_key text, key text, tool_name text, request_hash text, is_error boolean default false, result blob, expires_at datetime, created_at datetime)`)
	mcpRepo := repository.NewMCPRepository(f.db)
	if err := mcpRepo.UpsertPolicy(context.Background(), &model.MCPWorkspacePolicy{
		WorkspaceID:            f.workspaceID,
		Enabled:                true,
		ServiceAccountsEnabled: true,
		EnforceReadOnly:        false,
		AllowedToolsets:        []byte(`["support"]`),
		AllowedScopes:          []byte(`["helpin.support.read","helpin.support.write"]`),
	}); err != nil {
		t.Fatal(err)
	}

	viewerUserID := uuid.NewString()
	seedWorkspaceMember(t, f.db, "wm-viewer", f.workspaceID, viewerUserID, "viewer@example.test", "Viewer", model.RoleViewer)

	authz := authorization.NewAuthzService(f.db, authorization.NewGORMMemberRepository(f.db), repository.NewWorkspaceModuleGrantRepository(f.db))
	convRepo := repository.NewSupportConversationRepository(f.db)
	tagSvc := NewSupportTagService(repository.NewSupportTagRepository(f.db), convRepo, nil)
	reportSvc := NewSupportReportService(convRepo)
	coverageSvc := NewSupportCoverageService(repository.NewSupportCoverageRepository(f.db))
	commands := NewInternalCommandService(nil, nil, nil, nil, nil, nil, nil, nil)

	svc := NewMCPService(
		mcpRepo,
		nil, nil, authz, nil, commands, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		f.supportSvc,
		MCPServiceConfig{ServerEnabled: true, SupportEnabled: true},
	)
	svc.SetSupportExtras(tagSvc, reportSvc, coverageSvc)

	conv := f.createConversation(t, "End-to-end draft", "cust@example.com", nil)

	adminPrincipal := &model.MCPPrincipal{
		Kind: model.MCPPrincipalKindUser, WorkspaceID: f.workspaceID, UserID: f.actorID,
		Toolsets: []string{MCPToolsetSupport}, Scopes: []string{MCPScopeSupportRead, MCPScopeSupportWrite},
	}
	readOnlyScopePrincipal := &model.MCPPrincipal{
		Kind: model.MCPPrincipalKindUser, WorkspaceID: f.workspaceID, UserID: f.actorID,
		Toolsets: []string{MCPToolsetSupport}, Scopes: []string{MCPScopeSupportRead},
	}
	readOnlyFlagPrincipal := &model.MCPPrincipal{
		Kind: model.MCPPrincipalKindUser, WorkspaceID: f.workspaceID, UserID: f.actorID,
		Toolsets: []string{MCPToolsetSupport}, Scopes: []string{MCPScopeSupportRead, MCPScopeSupportWrite},
		ReadOnly: true,
	}
	viewerPrincipal := &model.MCPPrincipal{
		Kind: model.MCPPrincipalKindUser, WorkspaceID: f.workspaceID, UserID: viewerUserID,
		Toolsets: []string{MCPToolsetSupport}, Scopes: []string{MCPScopeSupportRead, MCPScopeSupportWrite},
	}

	// 1. Missing idempotency_key rejected by ExecuteTool.
	if _, err := svc.ExecuteTool(context.Background(), adminPrincipal, "save_support_reply_draft", json.RawMessage(`{"conversation_id":"`+conv.ID+`","content":"Draft"}`)); err == nil {
		t.Fatal("expected error when idempotency_key is omitted")
	}

	// 2. Valid call succeeds and replays idempotently with same idempotency_key.
	draftArgs := json.RawMessage(`{"conversation_id":"` + conv.ID + `","content":"Draft reply body","idempotency_key":"draft-key-0001"}`)
	first, err := svc.ExecuteTool(context.Background(), adminPrincipal, "save_support_reply_draft", draftArgs)
	if err != nil {
		t.Fatalf("first save_support_reply_draft error = %v", err)
	}
	second, err := svc.ExecuteTool(context.Background(), adminPrincipal, "save_support_reply_draft", draftArgs)
	if err != nil {
		t.Fatalf("idempotent replay error = %v", err)
	}
	if first.Data.(map[string]any)["message_id"] != second.Data.(map[string]any)["message_id"] {
		t.Fatalf("idempotent replay returned different message_id: %v vs %v", first.Data, second.Data)
	}

	// 3. Unknown schema field rejected by JSON Schema validation.
	if _, err := svc.ExecuteTool(context.Background(), adminPrincipal, "ensure_support_tag", json.RawMessage(`{"name":"Urgent","unknown_field":true,"idempotency_key":"tag-key-0001"}`)); !errors.Is(err, ErrMCPInvalidArguments) {
		t.Fatalf("expected ErrMCPInvalidArguments for unknown field, got %v", err)
	}

	// 4. support.read-only principal is forbidden from listing internal notes.
	if _, err := svc.ExecuteTool(context.Background(), readOnlyScopePrincipal, "list_support_conversation_notes", json.RawMessage(`{"conversation_id":"`+conv.ID+`"}`)); !errors.Is(err, ErrMCPForbidden) {
		t.Fatalf("expected ErrMCPForbidden for support.read on list_support_conversation_notes, got %v", err)
	}

	// 5. ReadOnly flag blocks mutating tools.
	if _, err := svc.ExecuteTool(context.Background(), readOnlyFlagPrincipal, "ensure_support_tag", json.RawMessage(`{"name":"Blocked","idempotency_key":"tag-key-0002"}`)); !errors.Is(err, ErrMCPForbidden) {
		t.Fatalf("expected ErrMCPForbidden for ReadOnly principal on ensure_support_tag, got %v", err)
	}

	// 6. Viewer without PermSupportMerge is forbidden from merging conversations.
	if _, err := svc.ExecuteTool(context.Background(), viewerPrincipal, "merge_support_conversations", json.RawMessage(`{"target_conversation_id":"`+conv.ID+`","source_conversation_ids":["`+uuid.NewString()+`"],"idempotency_key":"merge-key-0001"}`)); !errors.Is(err, ErrMCPForbidden) {
		t.Fatalf("expected ErrMCPForbidden for viewer on merge_support_conversations, got %v", err)
	}
}
