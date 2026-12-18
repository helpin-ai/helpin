package service

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/agentcontract"
	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type dockCoverageReader struct {
	detail *model.SupportCoverageGapDetail
}

func TestCoverageDelegationRequiresSourceAccessAndAttachedChat(t *testing.T) {
	db := setupDockApprovalTestDB(t)
	if err := db.Exec(`CREATE TABLE dock_chats (id TEXT, workspace_id TEXT, user_id TEXT, coverage_gap_id TEXT, archived_at DATETIME);
		CREATE TABLE support_coverage_gaps (id TEXT, workspace_id TEXT, status TEXT, metadata TEXT);
		CREATE TABLE support_gap_evidence (workspace_id TEXT, gap_id TEXT, conversation_id TEXT);
		CREATE TABLE support_conversations (id TEXT, workspace_id TEXT, mailbox_id TEXT, status TEXT, merged_into_id TEXT);
		CREATE TABLE support_mailboxes (id TEXT, active BOOLEAN, linked_team_id TEXT);
		CREATE TABLE support_mailbox_memberships (workspace_member_id TEXT, mailbox_id TEXT);
		CREATE TABLE workspace_members (id TEXT, status TEXT);
		CREATE TABLE team_workspace_memberships (team_id TEXT, workspace_member_id TEXT);
		INSERT INTO dock_chats VALUES ('chat','w','u','g',NULL);
		INSERT INTO support_coverage_gaps VALUES ('g','w','open','{}'), ('other','w','open','{}');
		INSERT INTO support_conversations VALUES ('a','w',NULL,'open',NULL), ('b','w','restricted','open',NULL);
		INSERT INTO support_gap_evidence VALUES ('w','g','a');`).Error; err != nil {
		t.Fatal(err)
	}
	modules := dockChatModuleRepo{"member-u": {model.ModuleSupport}}
	svc := &InternalCommandService{
		authz:                  authorization.NewAuthzService(nil, dockChatMemberRepo{}, modules),
		dockChatRepo:           repository.NewDockChatRepository(db),
		supportCoverageService: &SupportCoverageService{coverageRepo: repository.NewSupportCoverageRepository(db)},
	}
	ctx := context.Background()
	meta := model.InternalCommandContext{WorkspaceID: "w", ActorID: "u"}
	run := &model.AgentRun{WorkspaceID: "w", DockChatID: strPtr("chat"), TriggeredByUserID: strPtr("u")}
	if err := svc.authorizeCoverageDelegation(ctx, meta, run, "g"); err != nil {
		t.Fatalf("attached improvement: %v", err)
	}
	for _, tc := range []struct{ workspace, user, gap string }{{"w", "u", "other"}, {"w", "someone", "g"}, {"other", "u", "g"}} {
		if err := svc.authorizeCoverageDelegation(ctx, model.InternalCommandContext{WorkspaceID: tc.workspace, ActorID: tc.user}, run, tc.gap); err == nil {
			t.Fatalf("accepted unrelated launch: %+v", tc)
		}
	}
	if err := db.Exec("INSERT INTO support_gap_evidence VALUES ('w','g','b')").Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.authorizeCoverageDelegation(ctx, meta, run, "g"); err == nil {
		t.Fatal("delegation included a restricted conversation")
	}
}

func TestCoverageDelegationRequiresQuillAndReview(t *testing.T) {
	step := model.CommandBarPlanStep{AgentID: "quill", Target: model.CommandBarPageContext{EntityType: "support_coverage_gap", EntityID: "g"}}
	svc := &CommandBarService{agentService: &AgentService{}}
	if _, err := svc.DispatchPlan(context.Background(), "w", "u", model.CommandBarDispatchRequest{Text: "draft", Steps: []model.CommandBarPlanStep{step}}); err == nil || !strings.Contains(err.Error(), "attached support improvement") {
		t.Fatalf("unbound command bar launch: %v", err)
	}
	profile := agentcontract.GetRuntimeProfile(model.AgentPresetDocumentationAgent)
	agent := model.Agent{IsSystem: true, PresetKey: model.AgentPresetDocumentationAgent, AllowedTools: mustJSON(profile.AllowedTools), AllowedTargets: mustJSON(profile.AllowedTargetTypes)}
	if err := validateCommandBarStepTargetForAgent(step, &agent, 0); err != nil {
		t.Fatal(err)
	}
	agent.IsSystem = false
	if err := validateCommandBarStepTargetForAgent(step, &agent, 0); err == nil {
		t.Fatal("accepted a custom agent")
	}
	tools, err := coverageDelegationTools(agent, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"search_documents", "read_document", "create_document", "publish_document_change_proposal", "complete_support_coverage_gap"} {
		if !slices.Contains(tools, tool) {
			t.Fatalf("missing %s", tool)
		}
	}
	for _, tool := range []string{"write_document_content", "edit_document", "publish_requested_document", "archive_document", "spawn_subtasks"} {
		if slices.Contains(tools, tool) {
			t.Fatalf("unexpected %s", tool)
		}
	}
	limited, err := coverageDelegationTools(agent, []string{"read_document", "publish_requested_document"})
	if err != nil || len(limited) != 2 || !slices.Contains(limited, "read_document") || !slices.Contains(limited, "complete_support_coverage_gap") {
		t.Fatalf("limited tools %v %v", limited, err)
	}
}

func TestCoverageDelegationRejectsAutomaticResolution(t *testing.T) {
	ctx := context.Background()
	db := newInteractiveApprovalTestDB(t)
	repo := repository.NewAgentRunRepository(db)
	trigger, err := buildCommandBarTriggerContext("Draft an answer", model.CommandBarPageContext{}, []model.CommandBarPlanStep{{AgentID: "quill"}}, 0, "plan")
	if err != nil {
		t.Fatal(err)
	}
	run := &model.AgentRun{
		ID: "quill-run", WorkspaceID: "ws-1", AgentID: "quill", TargetType: "support_coverage_gap", TargetID: "gap-1",
		RuntimeKind: "native_sdk", InvocationMode: model.InvocationModeAutonomous,
		ApprovalState: "not_required", PauseReason: model.AgentRunPauseReasonNone,
		Status: model.AgentRunStatusRunning, Input: mustJSON(model.AgentRunInputPayload{Trigger: trigger}), OutputSummary: json.RawMessage(`{}`),
	}
	if err := repo.Create(ctx, run); err != nil {
		t.Fatal(err)
	}
	svc := &InternalCommandService{agentRunRepo: repo, supportCoverageService: &SupportCoverageService{}}
	meta := model.InternalCommandContext{WorkspaceID: run.WorkspaceID, RunID: run.ID, TargetID: run.TargetID, TargetType: run.TargetType}
	_, err = svc.executeCompleteSupportCoverageGap(ctx, meta, mustJSON(completeSupportCoverageGapRequest{
		Outcome: SupportCoverageAgentOutcomeResolved, Action: SupportCoverageAgentActionDocumentUpdated,
		SourceStatus: SupportCoverageAgentSourceVerified, DocumentID: "doc-1", DocumentationEvidence: "Reviewed article",
		SourceEvidence: "Reviewed policy", Summary: "Changed article",
	}))
	if err == nil || !strings.Contains(err.Error(), "leave this improvement open") {
		t.Fatalf("automatic resolution guard: %v", err)
	}
}

func (r dockCoverageReader) GetGapDetail(_ context.Context, workspaceID, gapID string) (*model.SupportCoverageGapDetail, error) {
	if r.detail.WorkspaceID != workspaceID || r.detail.ID != gapID {
		return nil, gorm.ErrRecordNotFound
	}
	return r.detail, nil
}

func coverageDockService(t *testing.T) (*DockChatService, *model.SupportCoverageGapDetail) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:coverage_dock_%d?mode=memory&cache=shared", time.Now().UnixNano())), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TABLE dock_chats ( flow_builder TEXT,
 id TEXT PRIMARY KEY, workspace_id TEXT, user_id TEXT, title TEXT, visibility TEXT,
 module_id TEXT, support_conversation_id TEXT, coverage_gap_id TEXT, initial_context TEXT,
 execution_enabled BOOLEAN DEFAULT false, active_run_id TEXT, archived_at DATETIME,
 last_message_at DATETIME, created_at DATETIME, updated_at DATETIME);
 CREATE UNIQUE INDEX coverage_dock_unique ON dock_chats(workspace_id, coverage_gap_id) WHERE archived_at IS NULL;`).Error; err != nil {
		t.Fatal(err)
	}
	detail := &model.SupportCoverageGapDetail{
		SupportCoverageGap:  model.SupportCoverageGap{ID: "gap-1", WorkspaceID: "ws-1", Title: "Invoice corrections", Status: "open", V1GapType: "missing_article", LastSeenAt: time.Now().UTC()},
		AnalysisExplanation: &model.SupportCoverageAnalysisExplanation{CustomerNeed: "Correct an invoice", AIFailure: "No correction guidance"},
	}
	s := &DockChatService{chatRepo: repository.NewDockChatRepository(db), coverageContextReader: dockCoverageReader{detail}}
	return s, detail
}

func TestCoverageDockChatReusesThreadAndKeepsOriginalFindings(t *testing.T) {
	s, detail := coverageDockService(t)
	id := detail.ID
	request := model.CreateDockChatRequest{CoverageGapID: &id}
	chat, err := s.CreateChat(context.Background(), "ws-1", "user-1", request)
	if err != nil {
		t.Fatal(err)
	}
	if chat.Visibility != model.DockChatVisibilityModule || chat.ModuleID == nil || *chat.ModuleID != model.ModuleSupport {
		t.Fatalf("wrong scope: %+v", chat)
	}
	if chat.ActiveRunID != nil {
		t.Fatal("opening a chat started execution")
	}
	if chat.InitialContext == nil || !strings.Contains(chat.InitialContext.Content, "No correction guidance") {
		t.Fatalf("missing findings: %+v", chat.InitialContext)
	}
	original := chat.InitialContext.Content
	detail.AnalysisExplanation.AIFailure = "Updated finding"
	again, err := s.CreateChat(context.Background(), "ws-1", "user-1", request)
	if err != nil || again.ID != chat.ID || again.InitialContext.Content != original {
		t.Fatalf("lost saved context or duplicated thread: %+v %v", again, err)
	}
	if _, err := s.CreateChat(context.Background(), "ws-2", "user-1", request); err == nil {
		t.Fatal("cross-workspace gap accepted")
	}
}

func TestCoverageDockContextCannotBeUnpinnedByNavigation(t *testing.T) {
	id := "gap-1"
	contexts := dockChatAttachedContexts(&model.DockChat{CoverageGapID: &id}, map[string]interface{}{"entity_type": "document", "entity_id": "doc-1"}, nil)
	if len(contexts) != 2 || contexts[0].EntityType != "support_coverage_gap" || contexts[0].EntityID != id {
		t.Fatalf("lost gap: %+v", contexts)
	}
}

func TestCoverageDockDelegatesTheGapDispositionContract(t *testing.T) {
	_, detail := coverageDockService(t)
	context := coverageDockTurnContext(detail)
	if !strings.Contains(context, "delegate to the documentation agent targeting support_coverage_gap/gap-1") {
		t.Fatal("missing gap-targeted delegation")
	}
	if strings.Contains(context, "Finish every run by calling complete_support_coverage_gap") {
		t.Fatal("Ask Agent received the child's completion contract")
	}
}

func TestCoverageDockFindingsPrioritizePreparedWork(t *testing.T) {
	_, detail := coverageDockService(t)
	detail.Suggestions = []model.SupportGapSuggestion{{Status: "draft", IsActive: true}}
	if !strings.Contains(coverageDockFindings(detail).Content, "Review the proposed fix") {
		t.Fatal("prepared work still suggests drafting")
	}
}

func TestCoverageDockFindingsSaveSourceAndAnalysisDetails(t *testing.T) {
	s, detail := coverageDockService(t)
	detail.AnalysisExplanation.HumanResolution = "Billing reviews requests."
	detail.AnalysisExplanation.DecisionReason = "Several conversations needed a human answer."
	id := "conv-1"
	detail.Evidence = []model.SupportGapEvidenceView{{SupportGapEvidence: model.SupportGapEvidence{ID: "ev-1", ConversationID: &id, Excerpt: "How can I correct my invoice?"}}}
	detail.ConversationsAll = 9
	chat, err := s.CreateChat(context.Background(), "ws-1", "user-1", model.CreateDockChatRequest{CoverageGapID: &detail.ID})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(chat.InitialContext)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot map[string]interface{}
	if err := json.Unmarshal(encoded, &snapshot); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(chat.InitialContext.Content, "**What worked:** Billing reviews requests.") {
		t.Fatal("confirmed resolution missing from brief")
	}
	if snapshot["source_summary"] != "Showing the latest 1 of 9 conversations." || snapshot["sources"] == nil || snapshot["details"] == nil {
		t.Fatalf("incomplete snapshot: %s", encoded)
	}
	original := string(encoded)
	detail.Evidence[0].Excerpt = "Changed evidence"
	detail.AnalysisExplanation.DecisionReason = "Changed rationale"
	again, err := s.CreateChat(context.Background(), "ws-1", "user-1", model.CreateDockChatRequest{CoverageGapID: &detail.ID})
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ = json.Marshal(again.InitialContext)
	if string(encoded) != original {
		t.Fatal("source or analysis snapshot changed on reopen")
	}
}

func TestCoverageDockSourcesSummarizeEachConversation(t *testing.T) {
	_, detail := coverageDockService(t)
	conversationID, customerMessage, aiReply := "conversation-1", "message-1", "message-2"
	customer := func(evidence model.SupportGapEvidence, role string) model.SupportGapEvidenceView {
		return model.SupportGapEvidenceView{SupportGapEvidence: evidence, SenderRole: role, CustomerName: "Tracey Smith", CustomerEmail: "tracey@example.com"}
	}
	detail.Evidence = []model.SupportGapEvidenceView{
		customer(model.SupportGapEvidence{ID: "ev-3", ConversationID: &conversationID, EvidenceType: "daily_conversation_analysis",
			Excerpt: "Wants a discount", Metadata: []byte(`{"customer_need":"Wants a recurring discount on a monthly plan","ai_failure":"No pricing policy for monthly discounts"}`)}, ""),
		customer(model.SupportGapEvidence{ID: "ev-2", ConversationID: &conversationID, MessageID: &aiReply, EvidenceType: "human_reply_after_ai", Excerpt: "We can offer 30% off."}, "user"),
		customer(model.SupportGapEvidence{ID: "ev-1", ConversationID: &conversationID, MessageID: &customerMessage, EvidenceType: "human_reply_after_ai", Excerpt: "Can I get a discount?"}, "customer"),
	}
	sources := coverageDockFindings(detail).Sources
	if len(sources) != 1 {
		t.Fatalf("got %d sources, want one per conversation: %+v", len(sources), sources)
	}
	source := sources[0]
	if source.Label != "Tracey Smith · tracey@example.com" {
		t.Fatalf("label = %q, want the customer", source.Label)
	}
	if !strings.Contains(source.Content, "**Summary:** Wants a recurring discount on a monthly plan") ||
		!strings.Contains(source.Content, "**Why the AI couldn't solve it:** No pricing policy for monthly discounts") {
		t.Fatalf("content lacks the summary and AI failure: %q", source.Content)
	}
	if strings.Contains(source.Content, "30% off") {
		t.Fatalf("content replays the conversation: %q", source.Content)
	}
	if source.Reference == nil || source.Reference.EntityType != "support_conversation" || source.Reference.EntityID != conversationID {
		t.Fatalf("reference = %+v, want the conversation", source.Reference)
	}
}

func TestCoverageDockSourceWithoutAnalysisShowsCustomerQuestion(t *testing.T) {
	_, detail := coverageDockService(t)
	conversationID, customerMessage, aiReply := "conversation-1", "message-1", "message-2"
	detail.Evidence = []model.SupportGapEvidenceView{
		{SupportGapEvidence: model.SupportGapEvidence{ID: "ev-2", ConversationID: &conversationID, MessageID: &aiReply, Excerpt: "Here is how billing works."}, SenderRole: "ai"},
		{SupportGapEvidence: model.SupportGapEvidence{ID: "ev-1", ConversationID: &conversationID, MessageID: &customerMessage, Excerpt: "Why was I charged twice?"}, SenderRole: "customer", CustomerEmail: "sam@example.com"},
	}
	source := coverageDockFindings(detail).Sources[0]
	if source.Label != "sam@example.com" || source.Content != "**Customer asked:** Why was I charged twice?" {
		t.Fatalf("source = %+v, want the customer email and question", source)
	}
}

func TestCoverageDockRejectsClosedAndUnshareableAssociations(t *testing.T) {
	s, detail := coverageDockService(t)
	id, conversation := detail.ID, "conversation-1"
	private := model.DockChatVisibilityPrivate
	for _, request := range []model.CreateDockChatRequest{
		{CoverageGapID: &id, SupportConversationID: &conversation},
		{CoverageGapID: &id, Visibility: &private},
	} {
		if _, err := s.CreateChat(context.Background(), "ws-1", "user-1", request); err == nil {
			t.Fatal("invalid association accepted")
		}
	}
	detail.Status = "done"
	if _, err := s.CreateChat(context.Background(), "ws-1", "user-1", model.CreateDockChatRequest{CoverageGapID: &id}); err == nil {
		t.Fatal("closed gap can start work")
	}
}

func TestCoverageDockSharesReadAccessAndEnforcesTurnPermissions(t *testing.T) {
	s, detail := coverageDockService(t)
	id := detail.ID
	chat, err := s.CreateChat(context.Background(), "ws-1", "user-1", model.CreateDockChatRequest{CoverageGapID: &id})
	if err != nil {
		t.Fatal(err)
	}
	s.authz = authorization.NewAuthzService(nil, dockChatMemberRepo{}, dockChatModuleRepo{
		"member-user-1": {model.ModuleSupport}, "member-user-2": {model.ModuleSupport},
	})
	shared, err := s.FindCoverageGapChat(context.Background(), "ws-1", "user-2", id)
	if err != nil || shared == nil || shared.ID != chat.ID {
		t.Fatalf("teammate lost shared work: %+v %v", shared, err)
	}
	if _, err := s.FindCoverageGapChat(context.Background(), "ws-1", "outsider", id); err == nil {
		t.Fatal("non-support user saw gap work")
	}
	if err := s.authorizeCoverageChatTurn(context.Background(), chat, "user-2"); err == nil {
		t.Fatal("teammate bypassed creator-owned execution")
	}
	s.authz = authorization.NewAuthzService(nil, dockChatMemberRepo{}, dockChatModuleRepo{})
	allowed, err := s.canAccessChat(context.Background(), chat, "user-1")
	if err != nil {
		t.Fatal(err)
	}
	if allowed {
		t.Fatal("creator retained access after support access was revoked")
	}
}
