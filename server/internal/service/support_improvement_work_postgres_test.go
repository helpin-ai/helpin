//go:build integration

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/tiptap"
)

func TestImprovementWorkPostgres(t *testing.T) {
	db := openCoverageRunPostgres(t).Begin()
	defer db.Rollback()
	exec := func(sql string, args ...any) {
		t.Helper()
		if err := db.Exec(sql, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	ws, other, user, thread := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	now := time.Now().UTC()
	seedCoverageRunWorkspace(t, db, ws)
	seedCoverageRunWorkspace(t, db, other)
	exec("INSERT INTO users (id,email,full_name,password_hash) VALUES (?,?,'Reviewer','fixture')", user, user+"@example.test")
	ctx := authorization.WithActor(context.Background(), &authorization.Actor{WorkspaceID: ws, WorkspaceMemberID: uuid.NewString(), UserID: user, Role: model.RoleOwner})
	repo := repository.NewSupportCoverageRepository(db)
	svc := NewSupportCoverageService(repo)
	svc.SetImprovementAccess(authorization.NewAuthzService(nil, nil, nil), NewDocsSpaceService(repository.NewDocsSpaceRepository(db), nil),
		NewDocsHelpcenterService(repository.NewDocsHelpcenterRepository(db), repository.NewDocsHelpcenterPublicationRepository(db), nil, nil, nil, nil, nil, nil, nil))
	gap, _, err := repo.UpsertGapByDedupeKey(ctx, &model.SupportCoverageGap{
		WorkspaceID: ws, DedupeKey: "billing", FirstSeenAt: now, LastSeenAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	read := func(ctx context.Context) *model.SupportImprovementDetail {
		t.Helper()
		d, err := svc.GetImprovement(ctx, ws, gap.ID)
		if err != nil || d == nil {
			t.Fatalf("get improvement: %v, %v", d, err)
		}
		return d
	}
	if d := read(ctx); d.AgentChat != "" || d.RelatedWork == nil || len(d.RelatedWork) > 0 {
		t.Fatalf("new workspace: %+v", d)
	}
	seedCoverageRunConversation(t, db, ws, thread, 1, now)
	if err := repo.CreateEvidence(ctx, &model.SupportGapEvidence{
		ID: uuid.NewString(), WorkspaceID: ws, GapID: gap.ID, ConversationID: &thread, SourceKey: uuid.NewString(),
		EvidenceType: model.SupportCoverageGapSourceDailyConversationAnalysis, Metadata: json.RawMessage(`{}`), CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	chat, turn, followup, delegated, unrelated := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec("INSERT INTO dock_chats (id,workspace_id,user_id,coverage_gap_id,visibility,module_id) VALUES (?,?,?,?,'module','support')", chat, ws, user, gap.ID)
	for _, id := range []string{turn, followup, delegated, unrelated} {
		var chatID *string
		if id == turn || id == followup {
			chatID = &chat
		}
		exec("INSERT INTO agent_runs (id,workspace_id,agent_id,target_id,dock_chat_id) VALUES (?,?,?,?,?)", id, ws, uuid.NewString(), uuid.NewString(), chatID)
	}
	exec("INSERT INTO command_bar_plans (id,workspace_id,prompt,dock_chat_id,run_ids_by_step) VALUES (?,?,'fix this',?,?)", uuid.NewString(), ws, chat, `{"quill":"`+delegated+`"}`)
	space, doc, foreign, task := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec("INSERT INTO docs_spaces (id,workspace_id,name,slug,created_by) VALUES (?,?,'Help','help',?)", space, ws, user)
	exec("INSERT INTO docs_documents (id,workspace_id,space_id,title,created_by,status) VALUES (?,?,?,'Billing',?,'draft'),(?,?,?,'Foreign',?,'published')", doc, ws, space, user, foreign, other, uuid.NewString(), user)
	workflow, state := uuid.NewString(), uuid.NewString()
	exec("INSERT INTO pm_workflows (id,workspace_id,name) VALUES (?,?,'Support')", workflow, ws)
	exec("INSERT INTO pm_workflow_states (id,workflow_id,name,state_type) VALUES (?,?,'In review','started')", state, workflow)
	exec("INSERT INTO pm_tasks (id,workspace_id,display_id,name,workflow_id,workflow_state_id) VALUES (?,?,21,'Fix billing',?,?)", task, ws, workflow, state)
	record := repository.NewAgentRunRepository(db)
	for _, id := range []string{turn, followup} {
		if err := record.RecordWorkResults(ctx, id, []model.AutomationWorkResult{
			{EntityType: "task", EntityID: task, Action: "Created"},
			{EntityType: "document", EntityID: foreign, Action: "Created"},
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, run := range []string{delegated, followup, unrelated} {
		exec("INSERT INTO docs_change_proposals (workspace_id,document_id,agent_run_id,scope,summary,content_markdown,content,created_by) VALUES (?,?,?,'document','Edit','Edit','{}','agent')", ws, doc, run)
	}
	d := read(ctx)
	if d.AgentChat != "continue" || len(d.RelatedWork) != 2 || d.RelatedWork[0].ID != doc || d.RelatedWork[0].Status != "draft" || len(d.RelatedWork[0].ProposalIDs) != 2 ||
		d.RelatedWork[1].ID != task || !strings.Contains(d.RelatedWork[1].Title, "21 · Fix billing") || d.RelatedWork[1].Status != "In review" {
		t.Fatalf("multi-turn work: %+v", d)
	}
	member := authorization.WithActor(context.Background(), &authorization.Actor{WorkspaceID: ws, WorkspaceMemberID: uuid.NewString(), UserID: uuid.NewString(), Role: model.RoleMember})
	checkList := func(reader context.Context, term string, work []string, want int) {
		t.Helper()
		page, err := svc.ListImprovements(reader, model.ImprovementFilter{View: "needs_action", Search: term, Work: work})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Items) != want || page.Total != int64(want) || page.Counts["needs_action"] != int64(want) {
			t.Fatalf("search=%q work=%v, got %d/%d want %d", term, work, len(page.Items), page.Total, want)
		}
		if want == 1 && reader == ctx && (!page.Items[0].HasAgentChat || !slices.Contains(page.Items[0].WorkStatuses, "started")) {
			t.Fatalf("missing linked work: %+v", page.Items[0].WorkStatuses)
		}
	}
	if err := db.Exec("UPDATE support_conversations SET subject='Adding a teammate' WHERE id=?", thread).Error; err != nil {
		t.Fatal(err)
	}
	checkList(ctx, "#1", nil, 1)
	checkList(ctx, "adding A TEAMMATE", nil, 1)
	checkList(ctx, "", nil, 1)
	checkList(ctx, "fix BILLING", []string{"task"}, 1)
	checkList(ctx, "", []string{"none"}, 0)
	checkList(ctx, "", []string{"review", "done"}, 1)
	checkList(ctx, "", []string{"none", "started"}, 1)
	checkList(ctx, "Foreign", nil, 0)
	checkList(member, "Fix billing", nil, 0)
	checkList(member, "", []string{"task", "review"}, 0)
	checkList(member, "", []string{"none"}, 1)
	if d := read(member); d.AgentChat != "read_only" || len(d.RelatedWork) > 0 {
		t.Fatalf("restricted teammate: %+v", d)
	}
	if d, err := svc.GetImprovement(ctx, other, gap.ID); err != nil || d != nil {
		t.Fatalf("cross-workspace read: %v, %v", d, err)
	}
	noAgents := authorization.NewAuthzService(nil, nil, nil)
	noAgents.SetDeploymentModules([]model.ModuleID{model.ModuleSupport})
	noAgentService := NewSupportCoverageService(repo)
	noAgentService.SetImprovementAccess(noAgents, nil, nil)
	withoutChat, err := noAgentService.GetImprovement(ctx, ws, gap.ID)
	if err != nil || withoutChat == nil || withoutChat.AgentChat != "" {
		t.Fatalf("disabled chat exposed: %+v %v", withoutChat, err)
	}
	hidden, err := noAgentService.ListImprovements(ctx, model.ImprovementFilter{View: "needs_action"})
	if err != nil || len(hidden.Items) != 1 || hidden.Items[0].HasAgentChat {
		t.Fatalf("disabled chat in list: %+v %v", hidden, err)
	}
	exec("UPDATE docs_change_proposals SET status='discarded' WHERE agent_run_id IN (?,?)", delegated, followup)
	checkList(ctx, "", []string{"review"}, 0)
	if d := read(ctx); len(d.RelatedWork) != 1 || d.RelatedWork[0].ID != task {
		t.Fatalf("discarded work: %+v", d.RelatedWork)
	}
	exec("UPDATE docs_change_proposals SET status='applied' WHERE agent_run_id=?", delegated)
	exec("UPDATE docs_documents SET title='New billing rules',status='published' WHERE id=?", doc)
	exec("UPDATE support_conversations SET linked_task_id=? WHERE id=?", task, thread)
	exec("INSERT INTO crm_associations (workspace_id,from_object_type,from_object_id,to_object_type,to_object_id) VALUES (?,'task',?,'support_conversation',?)", ws, task, thread)
	exec("UPDATE pm_workflow_states SET name='Fixed' WHERE id=?", state)
	exec("UPDATE dock_chats SET archived_at=now() WHERE id=?", chat)
	// The supporting conversation is older than every excerpt in the detail preview.
	exec(`INSERT INTO support_gap_evidence (workspace_id, gap_id, evidence_type, source_key, created_at)
		SELECT ?, ?, 'daily_conversation_analysis', gen_random_uuid()::text, now() + interval '1 minute' FROM generate_series(1, 50)`, ws, gap.ID)
	d = read(ctx)
	if len(d.Evidence) != 50 || d.Evidence[0].ConversationID != nil {
		t.Fatal("expected only the newer evidence in the preview")
	}
	if d.AgentChat != "" || len(d.RelatedWork) != 2 || d.RelatedWork[0].Title != "New billing rules" || len(d.RelatedWork[0].ProposalIDs) != 0 ||
		d.RelatedWork[0].Status != "published" || d.RelatedWork[1].Status != "Fixed" || !slices.Equal(d.RelatedWork[1].ConversationIDs, []string{thread}) || d.Status != gap.Status {
		t.Fatalf("current state after publish: %+v", d)
	}
	if err := repo.ResolveImprovement(ctx, ws, user, gap.ID); err != nil {
		t.Fatal(err)
	}
	if d := read(ctx); d.StatusChangedByName != "Reviewer" || len(d.RelatedWork) != 2 {
		t.Fatalf("resolved detail: %+v", d)
	}
}

func TestImprovementCorrectionPostgres(t *testing.T) {
	db := openCoverageRunPostgres(t).Begin()
	defer db.Rollback()
	ws, user, space, doc := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	ctx := authorization.WithActor(context.Background(), &authorization.Actor{WorkspaceID: ws, UserID: user, Role: model.RoleOwner})
	seedCoverageRunWorkspace(t, db, ws)
	if err := db.Exec("INSERT INTO users (id,email,full_name,password_hash) VALUES (?,?,'Reviewer','fixture')", user, user+"@example.test").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO docs_spaces (id,workspace_id,name,slug,created_by) VALUES (?,?,'Guides','guides',?)", space, ws, user).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO docs_documents (id,workspace_id,space_id,title,created_by,status) VALUES (?,?,?,'Returns',?,'published')", doc, ws, space, user).Error; err != nil {
		t.Fatal(err)
	}
	repo := repository.NewSupportCoverageRepository(db)
	now := time.Now().UTC()
	gap, _, err := repo.UpsertGapByDedupeKey(ctx, &model.SupportCoverageGap{
		WorkspaceID: ws, DedupeKey: "returns", FirstSeenAt: now, LastSeenAt: now, V1GapType: model.SupportCoverageV1GapOutdatedOrConflictingArticle,
	})
	if err != nil {
		t.Fatal(err)
	}
	docs := repository.NewDocsDocumentRepository(db)
	spaces := repository.NewDocsSpaceRepository(db)
	content := repository.NewDocsContentRepository(db)
	blocks := repository.NewDocsBlockRepository(db)
	content.SetBlockRepository(blocks)
	edits := NewDocsContentService(content, docs, nil)
	versions := repository.NewDocsVersionRepository(db)
	svc := NewSupportCoverageDraftService(repo, NewDocsDocumentService(docs, spaces, nil, false), edits, NewDocsVersionService(versions, content, docs, nil), nil)
	before, err := edits.Save(ctx, doc, tiptap.MarkdownToJSON("Keep the receipt.\n\nReturn within 14 days."), user)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := blocks.ListByDocument(ctx, doc, false)
	if err != nil || len(rows) != 2 {
		t.Fatalf("paragraphs: %v, %v", rows, err)
	}
	if err := db.Exec("INSERT INTO docs_helpcenter_articles (document_id,public_id,slug,public_published_at) VALUES (?,?,'returns',?)", doc, uuid.NewString(), now).Error; err != nil {
		t.Fatal(err)
	}
	publications := repository.NewDocsHelpcenterPublicationRepository(db)
	if _, err := publications.UpsertArticlePublication(ctx, &model.DocsHelpcenterArticlePublication{
		WorkspaceID: ws, SpaceID: space, DocumentID: doc, Title: "Returns", Locale: "en", Slug: "returns", Content: before.Content, ContentText: before.ContentText, PublishedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	suggestion, err := repo.CreateActiveDraftSuggestion(ctx, &model.SupportGapSuggestion{
		WorkspaceID: ws, GapID: gap.ID, Title: "Correct the deadline", Status: "draft", SuggestionType: "replace_block", TargetDocumentID: &doc,
		Content: tiptap.MarkdownToJSON("Return within 30 days."),
	})
	if err != nil {
		t.Fatal(err)
	}
	review := CoverageSuggestionReview{Route: "replace_block", FollowAfterSave: true, BlockID: rows[1].ID, Revision: rows[1].Revision}
	if err := svc.ApplyReviewedSuggestion(ctx, ws, suggestion.ID, user, review); err != nil {
		t.Fatal(err)
	}
	after, err := edits.Get(ctx, doc)
	if err != nil || !strings.Contains(after.ContentText, "Keep the receipt.") || !strings.Contains(after.ContentText, "30 days") || strings.Contains(after.ContentText, "14 days") {
		t.Fatalf("wrong draft: %+v, %v", after, err)
	}
	live, err := publications.GetArticlePublication(ctx, doc, "en")
	if err != nil || live.ContentText != before.ContentText {
		t.Fatalf("unexpected publication: %+v, %v", live, err)
	}
	history, err := versions.ListByDocument(ctx, doc)
	if err != nil || len(history) != 1 || history[0].ContentText != before.ContentText {
		t.Fatalf("version history: %+v, %v", history, err)
	}
	improvements := NewSupportCoverageService(repo)
	improvements.SetImprovementAccess(authorization.NewAuthzService(nil, nil, nil), NewDocsSpaceService(spaces, nil),
		NewDocsHelpcenterService(repository.NewDocsHelpcenterRepository(db), publications, docs, content, spaces, nil, nil, nil, nil))
	detail, err := improvements.GetImprovement(ctx, ws, gap.ID)
	if err != nil || detail == nil || detail.Status != "open" || len(detail.RelatedWork) != 1 || detail.RelatedWork[0].Status != "unpublished_changes" ||
		len(detail.Suggestions) != 1 || detail.Suggestions[0].TargetDocumentTitle != "Returns" {
		t.Fatalf("correction detail: %+v, %v", detail, err)
	}
}

func TestImprovementListPostgres(t *testing.T) {
	db := openCoverageRunPostgres(t).Begin()
	defer db.Rollback()
	ws, other := uuid.NewString(), uuid.NewString()
	seedCoverageRunWorkspace(t, db, ws)
	seedCoverageRunWorkspace(t, db, other)
	ctx := authorization.WithActor(context.Background(), &authorization.Actor{WorkspaceID: ws, WorkspaceMemberID: uuid.NewString(), UserID: uuid.NewString(), Role: model.RoleOwner})
	repo := repository.NewSupportCoverageRepository(db)
	svc := NewSupportCoverageService(repo)
	svc.SetImprovementAccess(authorization.NewAuthzService(nil, nil, nil), nil, nil)
	now := time.Now().UTC().Truncate(time.Second)
	insert := func(workspace, status, title, category string, n int) string {
		t.Helper()
		at := now.Add(time.Duration(n) * time.Minute)
		gap, _, err := repo.UpsertGapByDedupeKey(ctx, &model.SupportCoverageGap{
			WorkspaceID: workspace, DedupeKey: uuid.NewString(), FirstSeenAt: at, LastSeenAt: at,
			Status: status, Title: title, GapKind: "action", GapCategory: category,
		})
		if err != nil {
			t.Fatal(err)
		}
		return gap.ID
	}
	list := func(f model.ImprovementFilter) *model.ImprovementPage {
		t.Helper()
		if f.View == "" {
			f.View = "needs_action"
		}
		page, err := svc.ListImprovements(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	for i := 0; i < 21; i++ {
		insert(ws, "open", fmt.Sprintf("Action %02d", i), "action", i)
	}
	bug := insert(ws, "open", "Zebra 100%_failure", "bug", 21)
	insert(ws, "done", "Resolved 100%_failure", "bug", 22)
	insert(ws, "rejected", "Ignored issue", "bug", 23)
	insert(other, "open", "Foreign 100%_failure", "bug", 24)
	f := model.ImprovementFilter{Sort: "alpha", Work: []string{"none"}}
	p := list(f)
	if p.Total != 22 || len(p.Items) != 20 || p.Items[0].Title != "Action 00" || p.Counts["ignored"] != 1 || p.Counts["resolved"] != 1 {
		t.Fatalf("first page: %+v, %d", p.Counts, len(p.Items))
	}
	f.Page = 2
	if p = list(f); len(p.Items) != 2 || p.Items[1].ID != bug || p.Items[1].ImprovementCategory != "bug" {
		t.Fatal("second page omitted the matching bug")
	}
	f.Page = 1
	f.Sort = "newest"
	if list(f).Items[0].ID != bug {
		t.Fatal("newest issue missing")
	}
	f.Sort = "oldest"
	if list(f).Items[0].Title != "Action 00" {
		t.Fatal("wrong oldest issue")
	}
	f.Categories = []string{"bug", "knowledge"}
	f.Search = "%_"
	if p = list(f); p.Total != 1 || len(p.Items) != 1 || p.Items[0].ID != bug || p.Counts["resolved"] != 1 || p.Counts["ignored"] != 0 {
		t.Fatalf("combined filters: %+v", p.Counts)
	}
	f.View = "resolved"
	f.Item = bug
	if p = list(f); p.Total != 1 || len(p.Items) != 0 {
		t.Fatal("selected item escaped its queue or changed totals")
	}

	health := repository.NewCoverageV2Repository(db)
	if at, err := health.LastCompletedBatch(ctx, ws); err != nil || at != nil {
		t.Fatalf("new workspace: %v %v", at, err)
	}
	for n, status := range []string{model.CoverageBatchSucceeded, model.CoverageBatchPartialFailed, model.CoverageBatchFailed, model.CoverageBatchSucceeded} {
		workspace := ws
		if n == 3 {
			workspace = other
		}
		at := now.Add(time.Duration(n) * time.Hour)
		if err := db.Create(&model.CoverageBatch{WorkspaceID: workspace, WindowStart: at.Add(-time.Hour), WindowEnd: at, AnalyzerVersion: "test", PolicyVersion: "test", Status: status, CompletedAt: &at}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if at, err := health.LastCompletedBatch(ctx, ws); err != nil || at == nil || !at.Equal(now.Add(time.Hour)) {
		t.Fatalf("failed run or another workspace replaced the last completion: %v %v", at, err)
	}
}
