package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/tiptap"
)

func TestProposalApplyLabel(t *testing.T) {
	t.Parallel()

	longSummary := strings.Repeat("a", 120)

	tests := []struct {
		name     string
		proposal *model.DocsChangeProposal
		want     string
	}{
		{
			name:     "nil proposal returns generic label",
			proposal: nil,
			want:     "Applied proposal",
		},
		{
			name:     "empty summary returns generic label",
			proposal: &model.DocsChangeProposal{Summary: ""},
			want:     "Applied proposal",
		},
		{
			name:     "whitespace-only summary returns generic label",
			proposal: &model.DocsChangeProposal{Summary: "   \n\t  "},
			want:     "Applied proposal",
		},
		{
			name:     "summary is included after Applied prefix",
			proposal: &model.DocsChangeProposal{Summary: "Update billing FAQ"},
			want:     "Applied: Update billing FAQ",
		},
		{
			name:     "summary is trimmed before use",
			proposal: &model.DocsChangeProposal{Summary: "  Update billing FAQ\n"},
			want:     "Applied: Update billing FAQ",
		},
		{
			name:     "long summary is truncated with ellipsis",
			proposal: &model.DocsChangeProposal{Summary: longSummary},
			want:     "Applied: " + strings.Repeat("a", 80) + "…",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := proposalApplyLabel(tt.proposal)
			if got != tt.want {
				t.Errorf("proposalApplyLabel() = %q, want %q", got, tt.want)
			}
		})
	}
}

func setupDocsChangeProposalServiceTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dbName := fmt.Sprintf("file:docs-change-proposal-service-%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dbName), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite db: %v", err)
	}
	stmts := []string{
		`CREATE TABLE docs_documents (
			is_locked BOOLEAN NOT NULL DEFAULT FALSE,
			id TEXT PRIMARY KEY,
			workspace_id TEXT NOT NULL,
			space_id TEXT NOT NULL,
			title TEXT NOT NULL,
			status TEXT NOT NULL,
			visibility TEXT NOT NULL,
			created_by TEXT NOT NULL,
			created_at DATETIME,
			updated_at DATETIME,
			deleted_at DATETIME
		)`,
		`CREATE TABLE docs_change_proposals (
			mcp_client_name TEXT,
			id TEXT PRIMARY KEY DEFAULT (lower(hex(randomblob(16)))),
			workspace_id TEXT NOT NULL,
			document_id TEXT NOT NULL,
			block_id TEXT,
			agent_id TEXT,
			agent_run_id TEXT,
			scope TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending',
			revision INTEGER NOT NULL DEFAULT 0,
			summary TEXT NOT NULL,
			content_markdown TEXT NOT NULL,
			base_content BLOB, base_markdown TEXT NOT NULL DEFAULT '',
			content BLOB NOT NULL,
			sources BLOB NOT NULL DEFAULT '[]',
			created_by TEXT NOT NULL,
			resolved_by TEXT,
			resolved_at DATETIME,
			created_at DATETIME,
			updated_at DATETIME
		)`,
		`CREATE TABLE docs_contents (
			id TEXT PRIMARY KEY,
			document_id TEXT NOT NULL UNIQUE,
			content JSON,
			content_text TEXT,
			word_count INTEGER NOT NULL DEFAULT 0,
			import_source_html TEXT,
			import_source_system TEXT,
			import_source_object_id TEXT,
			created_at DATETIME,
			updated_at DATETIME
		)`,
	}
	for _, stmt := range stmts {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatalf("create test table: %v", err)
		}
	}
	return db
}

func TestDocsChangeProposalServiceGetReturnsResolvedProposal(t *testing.T) {
	ctx := context.Background()
	db := setupDocsChangeProposalServiceTestDB(t)
	docRepo := repository.NewDocsDocumentRepository(db)
	proposalRepo := repository.NewDocsChangeProposalRepository(db)
	svc := NewDocsChangeProposalService(proposalRepo, docRepo, nil, nil, nil, nil)

	if err := db.WithContext(ctx).Exec(
		`INSERT INTO docs_documents (id, workspace_id, space_id, title, status, visibility, created_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"doc-1",
		"ws-1",
		"space-1",
		"Billing",
		model.DocStatusPublished,
		model.SpaceVisibilityWorkspaceWide,
		"user-1",
		time.Now().UTC(),
		time.Now().UTC(),
	).Error; err != nil {
		t.Fatalf("seed doc: %v", err)
	}
	if _, err := proposalRepo.Create(ctx, &model.DocsChangeProposal{
		ID:              "proposal-1",
		WorkspaceID:     "ws-1",
		DocumentID:      "doc-1",
		Scope:           "document",
		Status:          model.DocsChangeProposalStatusApplied,
		Summary:         "Update docs",
		ContentMarkdown: "New docs",
		Content:         []byte(`{"type":"doc","content":[]}`),
		Sources:         []byte(`[{"type":"document","label":"Refund policy"}]`),
		CreatedBy:       "agent-1",
		CreatedAt:       time.Now().UTC(),
		UpdatedAt:       time.Now().UTC(),
	}); err != nil {
		t.Fatalf("seed proposal: %v", err)
	}

	proposal, err := svc.Get(ctx, "ws-1", "doc-1", "proposal-1")
	if err != nil {
		t.Fatalf("get proposal: %v", err)
	}
	if proposal == nil {
		t.Fatal("got nil proposal")
	}
	if proposal.Status != model.DocsChangeProposalStatusApplied {
		t.Fatalf("Status = %q, want applied", proposal.Status)
	}
	var sources []model.DocsChangeProposalSource
	if err := json.Unmarshal(proposal.Sources, &sources); err != nil {
		t.Fatalf("unmarshal sanitized sources: %v", err)
	}
	if len(sources) != 1 || sources[0].Type != "document" || sources[0].Label != "Refund policy" {
		t.Fatalf("sources = %#v", sources)
	}
}

func TestDocsChangeProposalServiceGetReturnsPendingAppliedAndDiscardedProposals(t *testing.T) {
	ctx := context.Background()
	db := setupDocsChangeProposalServiceTestDB(t)
	docRepo := repository.NewDocsDocumentRepository(db)
	proposalRepo := repository.NewDocsChangeProposalRepository(db)
	svc := NewDocsChangeProposalService(proposalRepo, docRepo, nil, nil, nil, nil)
	now := time.Now().UTC()

	if err := db.WithContext(ctx).Exec(
		`INSERT INTO docs_documents (id, workspace_id, space_id, title, status, visibility, created_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"doc-1", "ws-1", "space-1", "Billing", model.DocStatusPublished, model.SpaceVisibilityWorkspaceWide, "user-1", now, now,
	).Error; err != nil {
		t.Fatalf("seed doc: %v", err)
	}
	for _, status := range []string{
		model.DocsChangeProposalStatusPending,
		model.DocsChangeProposalStatusApplied,
		model.DocsChangeProposalStatusDiscarded,
	} {
		if _, err := proposalRepo.Create(ctx, &model.DocsChangeProposal{
			ID:              "proposal-" + status,
			WorkspaceID:     "ws-1",
			DocumentID:      "doc-1",
			Scope:           "document",
			Status:          status,
			Summary:         "Update docs",
			ContentMarkdown: "New docs",
			Content:         []byte(`{"type":"doc","content":[]}`),
			Sources:         []byte(`[]`),
			CreatedBy:       "agent-1",
			CreatedAt:       now,
			UpdatedAt:       now,
		}); err != nil {
			t.Fatalf("seed proposal %s: %v", status, err)
		}
		got, err := svc.Get(ctx, "ws-1", "doc-1", "proposal-"+status)
		if err != nil {
			t.Fatalf("get proposal %s: %v", status, err)
		}
		if got.Status != status {
			t.Fatalf("Status = %q, want %q", got.Status, status)
		}
	}
}

type recordingProposalVersionSnapshotter struct {
	versionType string
	proposalID  string
}

func (r *recordingProposalVersionSnapshotter) SnapshotOnProposalApply(_ context.Context, _ string, _ string, proposal *model.DocsChangeProposal) (*model.DocsVersion, error) {
	r.proposalID = proposal.ID
	r.versionType = model.VersionTypeProposalApply
	return &model.DocsVersion{VersionType: model.VersionTypeProposalApply}, nil
}

func TestDocsChangeProposalServiceCreateCapturesBaseMarkdown(t *testing.T) {
	ctx := model.WithMCPClientName(context.Background(), "ChatGPT")
	db := setupDocsChangeProposalServiceTestDB(t)
	docRepo := repository.NewDocsDocumentRepository(db)
	proposalRepo := repository.NewDocsChangeProposalRepository(db)
	contentSvc := NewDocsContentService(repository.NewDocsContentRepository(db), docRepo, nil)
	svc := NewDocsChangeProposalService(proposalRepo, docRepo, contentSvc, nil, nil, nil)
	now := time.Now().UTC()

	if err := db.WithContext(ctx).Exec(
		`INSERT INTO docs_documents (id, workspace_id, space_id, title, status, visibility, created_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"doc-1", "ws-1", "space-1", "Billing", model.DocStatusPublished, model.SpaceVisibilityWorkspaceWide, "user-1", now, now,
	).Error; err != nil {
		t.Fatalf("seed doc: %v", err)
	}
	if err := db.WithContext(ctx).Exec(
		`INSERT INTO docs_contents (id, document_id, content, content_text, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		"content-1", "doc-1",
		[]byte(`{"type":"doc","content":[{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Refunds"}]},{"type":"paragraph","content":[{"type":"text","text":"Refunds take 5 days."}]}]}`),
		"Refunds\nRefunds take 5 days.", now, now,
	).Error; err != nil {
		t.Fatalf("seed content: %v", err)
	}

	created, err := svc.Create(ctx, "ws-1", model.CreateDocsChangeProposalRequest{
		Scope:           "document",
		DocumentID:      "doc-1",
		Summary:         "Update refund policy",
		ContentMarkdown: "## Refunds\n\nRefunds take 10 days.",
		Content:         []byte(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Refunds take 10 days."}]}]}`),
		CreatedBy:       "agent-1",
	})
	if err != nil {
		t.Fatalf("create proposal: %v", err)
	}
	reloaded, err := proposalRepo.GetByID(context.Background(), "ws-1", created.ID)
	if err != nil || reloaded == nil || reloaded.MCPClientName != "ChatGPT" {
		t.Fatalf("reloaded proposal = %+v, error = %v", reloaded, err)
	}
	if !strings.Contains(created.BaseMarkdown, "## Refunds") || !strings.Contains(created.BaseMarkdown, "Refunds take 5 days.") {
		t.Fatalf("BaseMarkdown = %q, want current content rendered as markdown", created.BaseMarkdown)
	}
	var updated model.DocsDocument
	if err := db.WithContext(ctx).Where("id = ?", "doc-1").First(&updated).Error; err != nil {
		t.Fatalf("reload document: %v", err)
	}
	if !updated.UpdatedAt.After(now) {
		t.Fatalf("document updated_at = %s, want it refreshed after proposal creation at %s", updated.UpdatedAt, now)
	}
}

func TestDocsChangeProposalServiceApplyRecordsProposalApplyVersionSnapshot(t *testing.T) {
	ctx := context.Background()
	db := setupDocsChangeProposalServiceTestDB(t)
	docRepo := repository.NewDocsDocumentRepository(db)
	proposalRepo := repository.NewDocsChangeProposalRepository(db)
	contentSvc := NewDocsContentService(repository.NewDocsContentRepository(db), docRepo, nil)
	versionSnapshotter := &recordingProposalVersionSnapshotter{}
	svc := NewDocsChangeProposalService(proposalRepo, docRepo, contentSvc, nil, versionSnapshotter, nil)
	now := time.Now().UTC()

	if err := db.WithContext(ctx).Exec(
		`INSERT INTO docs_documents (id, workspace_id, space_id, title, status, visibility, created_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"doc-1", "ws-1", "space-1", "Billing", model.DocStatusPublished, model.SpaceVisibilityWorkspaceWide, "user-1", now, now,
	).Error; err != nil {
		t.Fatalf("seed doc: %v", err)
	}
	if _, err := proposalRepo.Create(ctx, &model.DocsChangeProposal{
		ID:              "proposal-1",
		WorkspaceID:     "ws-1",
		DocumentID:      "doc-1",
		Scope:           "document",
		Status:          model.DocsChangeProposalStatusPending,
		Summary:         "Update docs",
		ContentMarkdown: "New docs",
		Content:         []byte(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"New docs"}]}]}`),
		Sources:         []byte(`[]`),
		CreatedBy:       "agent-1",
		CreatedAt:       now,
		UpdatedAt:       now,
	}); err != nil {
		t.Fatalf("seed proposal: %v", err)
	}

	proposal, _, err := svc.Apply(ctx, "ws-1", "doc-1", "proposal-1", "user-1")
	if err != nil {
		t.Fatalf("apply proposal: %v", err)
	}
	if proposal.Status != model.DocsChangeProposalStatusApplied {
		t.Fatalf("Status = %q, want applied", proposal.Status)
	}
	if versionSnapshotter.proposalID != "proposal-1" {
		t.Fatalf("snapshot proposalID = %q, want proposal-1", versionSnapshotter.proposalID)
	}
	if versionSnapshotter.versionType != model.VersionTypeProposalApply {
		t.Fatalf("snapshot versionType = %q, want %q", versionSnapshotter.versionType, model.VersionTypeProposalApply)
	}
}

// setupBlockProposalApplyTest seeds a two-paragraph document and returns the
// proposal service wired to real block and content services.
func setupBlockProposalApplyTest(t *testing.T) (*DocsChangeProposalService, *repository.DocsChangeProposalRepository, *repository.DocsBlockRepository, []model.DocsBlock) {
	t.Helper()
	ctx := context.Background()
	db := setupDocsBlockServiceTestDB(t)
	if err := db.Exec(`CREATE TABLE docs_change_proposals (
		mcp_client_name TEXT,
		id TEXT PRIMARY KEY DEFAULT (lower(hex(randomblob(16)))),
		workspace_id TEXT NOT NULL,
		document_id TEXT NOT NULL,
		block_id TEXT,
		agent_id TEXT,
		agent_run_id TEXT,
		scope TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'pending',
		revision INTEGER NOT NULL DEFAULT 0,
		summary TEXT NOT NULL,
		content_markdown TEXT NOT NULL,
		base_content BLOB, base_markdown TEXT NOT NULL DEFAULT '',
		content BLOB NOT NULL,
		sources BLOB NOT NULL DEFAULT '[]',
		created_by TEXT NOT NULL,
		resolved_by TEXT,
		resolved_at DATETIME,
		created_at DATETIME,
		updated_at DATETIME
	)`).Error; err != nil {
		t.Fatalf("create proposals table: %v", err)
	}
	insertDocsBlockServiceTestDocument(t, db, "doc-1", "ws-1", false)
	blockRepo, contentSvc, blockSvc := newDocsBlockServiceTestServices(db)
	initial := `{"type":"doc","content":[` +
		`{"type":"paragraph","content":[{"type":"text","text":"First paragraph"}]},` +
		`{"type":"paragraph","content":[{"type":"text","text":"Second paragraph"}]}]}`
	if _, err := contentSvc.Save(ctx, "doc-1", json.RawMessage(initial), "user-1"); err != nil {
		t.Fatalf("save initial content: %v", err)
	}
	blocks, err := blockRepo.ListByDocument(ctx, "doc-1", false)
	if err != nil {
		t.Fatalf("list blocks: %v", err)
	}
	proposalRepo := repository.NewDocsChangeProposalRepository(db)
	svc := NewDocsChangeProposalService(proposalRepo, repository.NewDocsDocumentRepository(db), contentSvc, blockSvc, nil, nil)
	return svc, proposalRepo, blockRepo, blocks
}

func TestDocsChangeProposalServiceApplyInsertAfterAddsBlocksAfterAnchor(t *testing.T) {
	ctx := context.Background()
	svc, _, blockRepo, blocks := setupBlockProposalApplyTest(t)
	content, err := commandProposalInsertContentFromMarkdown("Inserted one\n\nInserted two")
	if err != nil {
		t.Fatalf("build insert content: %v", err)
	}
	created, err := svc.Create(ctx, "ws-1", model.CreateDocsChangeProposalRequest{
		Scope: "insert_after", DocumentID: "doc-1", BlockID: &blocks[0].ID, Revision: blocks[0].Revision,
		Summary: "Add two steps", ContentMarkdown: "Inserted one\n\nInserted two", Content: content, CreatedBy: "agent-1",
	})
	if err != nil {
		t.Fatalf("create insert proposal: %v", err)
	}

	if _, _, err := svc.Apply(ctx, "ws-1", "doc-1", created.ID, "user-1"); err != nil {
		t.Fatalf("apply insert proposal: %v", err)
	}

	after, err := blockRepo.ListByDocument(ctx, "doc-1", false)
	if err != nil {
		t.Fatalf("list blocks after apply: %v", err)
	}
	assertBlockTexts(t, after, []string{"First paragraph", "Inserted one", "Inserted two", "Second paragraph"})
}

func TestDocsChangeProposalServiceApplyDeleteBlockRemovesBlock(t *testing.T) {
	ctx := context.Background()
	svc, _, blockRepo, blocks := setupBlockProposalApplyTest(t)
	created, err := svc.Create(ctx, "ws-1", model.CreateDocsChangeProposalRequest{
		Scope: "delete_block", DocumentID: "doc-1", BlockID: &blocks[0].ID, Revision: blocks[0].Revision,
		Summary: "Remove outdated sentence", ContentMarkdown: "ignored", CreatedBy: "agent-1",
	})
	if err != nil {
		t.Fatalf("create delete proposal: %v", err)
	}
	if created.ContentMarkdown != "" {
		t.Fatalf("ContentMarkdown = %q, want empty for a delete", created.ContentMarkdown)
	}
	if !strings.Contains(created.BaseMarkdown, "First paragraph") {
		t.Fatalf("BaseMarkdown = %q, want the block being removed", created.BaseMarkdown)
	}

	if _, _, err := svc.Apply(ctx, "ws-1", "doc-1", created.ID, "user-1"); err != nil {
		t.Fatalf("apply delete proposal: %v", err)
	}

	after, err := blockRepo.ListByDocument(ctx, "doc-1", false)
	if err != nil {
		t.Fatalf("list blocks after apply: %v", err)
	}
	assertBlockTexts(t, after, []string{"Second paragraph"})
}

func TestDocsChangeProposalServiceApplyDeleteBlockRejectsEditedBlock(t *testing.T) {
	ctx := context.Background()
	svc, proposalRepo, blockRepo, blocks := setupBlockProposalApplyTest(t)
	created, err := proposalRepo.Create(ctx, &model.DocsChangeProposal{
		WorkspaceID: "ws-1", DocumentID: "doc-1", BlockID: &blocks[0].ID, Revision: blocks[0].Revision + 1,
		Scope: "delete_block", Status: model.DocsChangeProposalStatusPending, Summary: "Remove",
		Content: json.RawMessage(`{}`), Sources: json.RawMessage(`[]`), CreatedBy: "agent-1",
	})
	if err != nil {
		t.Fatalf("seed proposal: %v", err)
	}

	_, _, err = svc.Apply(ctx, "ws-1", "doc-1", created.ID, "user-1")
	if !errors.Is(err, ErrDocsStaleBlockRevision) {
		t.Fatalf("apply error = %v, want ErrDocsStaleBlockRevision", err)
	}
	after, err := blockRepo.ListByDocument(ctx, "doc-1", false)
	if err != nil {
		t.Fatalf("list blocks after failed apply: %v", err)
	}
	assertBlockTexts(t, after, []string{"First paragraph", "Second paragraph"})
}

func TestDocsChangeProposalServiceBaseChangedIgnoresInsertAnchorEdits(t *testing.T) {
	ctx := context.Background()
	svc, _, _, blocks := setupBlockProposalApplyTest(t)
	// The anchor now reads "First paragraph", not the markdown recorded at proposal time.
	insert := &model.DocsChangeProposal{WorkspaceID: "ws-1", DocumentID: "doc-1", BlockID: &blocks[0].ID, Scope: "insert_after", BaseMarkdown: "Old anchor text"}
	if svc.BaseChanged(ctx, insert) {
		t.Fatal("BaseChanged = true for insert_after, want false: the anchor only marks the position")
	}
}

func TestDocsChangeProposalServiceBaseChangedReportsEditedBlock(t *testing.T) {
	ctx := context.Background()
	svc, _, _, blocks := setupBlockProposalApplyTest(t)
	replace := &model.DocsChangeProposal{WorkspaceID: "ws-1", DocumentID: "doc-1", BlockID: &blocks[0].ID, Scope: "block", BaseMarkdown: "Old anchor text"}
	if !svc.BaseChanged(ctx, replace) {
		t.Fatal("BaseChanged = false for an edited block proposal, want true")
	}
}

func TestDocsChangeProposalServiceBaseChangedReportsDeletedBlock(t *testing.T) {
	ctx := context.Background()
	svc, _, _, blocks := setupBlockProposalApplyTest(t)
	if _, err := svc.blockSvc.Delete(ctx, "doc-1", blocks[0].ID, "editor-1"); err != nil {
		t.Fatalf("delete block: %v", err)
	}
	remove := &model.DocsChangeProposal{WorkspaceID: "ws-1", DocumentID: "doc-1", BlockID: &blocks[0].ID, Scope: "delete_block", BaseMarkdown: "First paragraph"}
	if !svc.BaseChanged(ctx, remove) {
		t.Fatal("BaseChanged = false for a delete whose block is already gone, want true")
	}
}

// runOnceAfterQuery runs fn once, right after the next query on table.
func runOnceAfterQuery(t *testing.T, db *gorm.DB, table string, fn func()) {
	t.Helper()
	fired := false
	err := db.Callback().Query().After("gorm:query").Register("test:once-after-"+table, func(tx *gorm.DB) {
		if fired || tx.Statement.Table != table {
			return
		}
		fired = true
		fn()
	})
	if err != nil {
		t.Fatalf("register query callback: %v", err)
	}
}

func TestDocsChangeProposalServiceApplyDeleteBlockRejectsEditDuringApply(t *testing.T) {
	tests := []struct {
		name    string
		table   string
		wantErr error
	}{
		{name: "edit lands after the revision check", table: "docs_blocks", wantErr: ErrDocsStaleBlockRevision},
		{name: "edit lands after the content snapshot is read", table: "docs_contents", wantErr: ErrDocsContentConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			svc, proposalRepo, blockRepo, blocks := setupBlockProposalApplyTest(t)
			created, err := proposalRepo.Create(ctx, &model.DocsChangeProposal{
				WorkspaceID: "ws-1", DocumentID: "doc-1", BlockID: &blocks[0].ID, Revision: blocks[0].Revision,
				Scope: "delete_block", Status: model.DocsChangeProposalStatusPending, Summary: "Remove",
				Content: json.RawMessage(`{}`), Sources: json.RawMessage(`[]`), CreatedBy: "agent-1",
			})
			if err != nil {
				t.Fatalf("seed proposal: %v", err)
			}
			edit := json.RawMessage(`{"type":"paragraph","content":[{"type":"text","text":"Edited during apply"}]}`)
			runOnceAfterQuery(t, blockRepo.GetDB(), tt.table, func() {
				if _, err := svc.blockSvc.Patch(ctx, "doc-1", blocks[0].ID, blocks[0].Revision, edit, "editor-1"); err != nil {
					t.Errorf("concurrent edit: %v", err)
				}
			})

			_, _, err = svc.Apply(ctx, "ws-1", "doc-1", created.ID, "user-1")
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("apply error = %v, want %v", err, tt.wantErr)
			}
			after, err := blockRepo.ListByDocument(ctx, "doc-1", false)
			if err != nil {
				t.Fatalf("list blocks after failed apply: %v", err)
			}
			assertBlockTexts(t, after, []string{"Edited during apply", "Second paragraph"})
			proposal, err := proposalRepo.GetByID(ctx, "ws-1", created.ID)
			if err != nil {
				t.Fatalf("reload proposal: %v", err)
			}
			if proposal.Status != model.DocsChangeProposalStatusPending {
				t.Errorf("proposal status = %q, want pending", proposal.Status)
			}
		})
	}
}

// failNextProposalStatusUpdate makes the next proposal status write fail once,
// after the proposal's content change has been saved.
func failNextProposalStatusUpdate(t *testing.T, db *gorm.DB) {
	t.Helper()
	failed := false
	err := db.Callback().Update().Before("gorm:update").Register("test:fail-resolve-once", func(tx *gorm.DB) {
		if failed || tx.Statement.Table != "docs_change_proposals" {
			return
		}
		failed = true
		tx.AddError(errors.New("injected status update failure"))
	})
	if err != nil {
		t.Fatalf("register update callback: %v", err)
	}
}

// createInsertProposal proposes two paragraphs after the first block.
func createInsertProposal(t *testing.T, svc *DocsChangeProposalService, anchor model.DocsBlock) *model.DocsChangeProposal {
	t.Helper()
	content, err := commandProposalInsertContentFromMarkdown("Inserted one\n\nInserted two")
	if err != nil {
		t.Fatalf("build insert content: %v", err)
	}
	created, err := svc.Create(context.Background(), "ws-1", model.CreateDocsChangeProposalRequest{
		Scope: "insert_after", DocumentID: "doc-1", BlockID: &anchor.ID, Revision: anchor.Revision,
		Summary: "Add two steps", ContentMarkdown: "Inserted one\n\nInserted two", Content: content, CreatedBy: "agent-1",
	})
	if err != nil {
		t.Fatalf("create insert proposal: %v", err)
	}
	return created
}

// createDeleteProposal proposes removing block at its current revision.
func createDeleteProposal(t *testing.T, repo *repository.DocsChangeProposalRepository, block model.DocsBlock) *model.DocsChangeProposal {
	t.Helper()
	created, err := repo.Create(context.Background(), &model.DocsChangeProposal{
		WorkspaceID: "ws-1", DocumentID: "doc-1", BlockID: &block.ID, Revision: block.Revision,
		Scope: "delete_block", Status: model.DocsChangeProposalStatusPending, Summary: "Remove",
		Content: json.RawMessage(`{}`), Sources: json.RawMessage(`[]`), CreatedBy: "agent-1",
	})
	if err != nil {
		t.Fatalf("seed delete proposal: %v", err)
	}
	return created
}

func assertProposalStatus(t *testing.T, repo *repository.DocsChangeProposalRepository, id, want string) {
	t.Helper()
	proposal, err := repo.GetByID(context.Background(), "ws-1", id)
	if err != nil {
		t.Fatalf("reload proposal: %v", err)
	}
	if proposal.Status != want {
		t.Errorf("proposal status = %q, want %q", proposal.Status, want)
	}
}

func listDocBlocks(t *testing.T, repo *repository.DocsBlockRepository) []model.DocsBlock {
	t.Helper()
	blocks, err := repo.ListByDocument(context.Background(), "doc-1", false)
	if err != nil {
		t.Fatalf("list blocks: %v", err)
	}
	return blocks
}

func TestDocsChangeProposalServiceApplyInsertAfterKeepsAnchorEdits(t *testing.T) {
	ctx := context.Background()
	svc, proposalRepo, blockRepo, blocks := setupBlockProposalApplyTest(t)
	created := createInsertProposal(t, svc, blocks[0])
	edit := json.RawMessage(`{"type":"paragraph","content":[{"type":"text","text":"First paragraph, edited"}]}`)
	if _, err := svc.blockSvc.Patch(ctx, "doc-1", blocks[0].ID, blocks[0].Revision, edit, "editor-1"); err != nil {
		t.Fatalf("edit anchor: %v", err)
	}

	if _, _, err := svc.Apply(ctx, "ws-1", "doc-1", created.ID, "user-1"); err != nil {
		t.Fatalf("apply insert after anchor edit: %v", err)
	}

	assertBlockTexts(t, listDocBlocks(t, blockRepo), []string{"First paragraph, edited", "Inserted one", "Inserted two", "Second paragraph"})
	assertProposalStatus(t, proposalRepo, created.ID, model.DocsChangeProposalStatusApplied)
}

func TestDocsChangeProposalServiceApplyInsertAfterRejectsRemovedAnchor(t *testing.T) {
	ctx := context.Background()
	svc, proposalRepo, blockRepo, blocks := setupBlockProposalApplyTest(t)
	created := createInsertProposal(t, svc, blocks[0])
	if _, err := svc.blockSvc.Delete(ctx, "doc-1", blocks[0].ID, "editor-1"); err != nil {
		t.Fatalf("delete anchor: %v", err)
	}

	_, _, err := svc.Apply(ctx, "ws-1", "doc-1", created.ID, "user-1")
	if !errors.Is(err, ErrDocsProposalAnchorRemoved) {
		t.Fatalf("apply error = %v, want ErrDocsProposalAnchorRemoved", err)
	}
	assertBlockTexts(t, listDocBlocks(t, blockRepo), []string{"Second paragraph"})
	assertProposalStatus(t, proposalRepo, created.ID, model.DocsChangeProposalStatusPending)
}

func TestDocsChangeProposalServiceApplyDeleteBlockRollsBackWhenStatusUpdateFails(t *testing.T) {
	ctx := context.Background()
	svc, proposalRepo, blockRepo, blocks := setupBlockProposalApplyTest(t)
	created := createDeleteProposal(t, proposalRepo, blocks[0])
	failNextProposalStatusUpdate(t, blockRepo.GetDB())

	if _, _, err := svc.Apply(ctx, "ws-1", "doc-1", created.ID, "user-1"); err == nil {
		t.Fatal("first apply succeeded, want the injected status update failure")
	}
	// The delete shares the status update's transaction, so it was undone too.
	assertBlockTexts(t, listDocBlocks(t, blockRepo), []string{"First paragraph", "Second paragraph"})
	assertProposalStatus(t, proposalRepo, created.ID, model.DocsChangeProposalStatusPending)

	if _, _, err := svc.Apply(ctx, "ws-1", "doc-1", created.ID, "user-1"); err != nil {
		t.Fatalf("retried apply: %v", err)
	}
	assertBlockTexts(t, listDocBlocks(t, blockRepo), []string{"Second paragraph"})
	assertProposalStatus(t, proposalRepo, created.ID, model.DocsChangeProposalStatusApplied)
}

func TestDocsChangeProposalServiceApplyDeleteBlockRejectsBlockAlreadyGone(t *testing.T) {
	ctx := context.Background()
	svc, proposalRepo, blockRepo, blocks := setupBlockProposalApplyTest(t)
	created := createDeleteProposal(t, proposalRepo, blocks[0])
	if _, err := svc.blockSvc.Delete(ctx, "doc-1", blocks[0].ID, "editor-1"); err != nil {
		t.Fatalf("delete block: %v", err)
	}

	_, _, err := svc.Apply(ctx, "ws-1", "doc-1", created.ID, "user-1")
	if !errors.Is(err, ErrDocsStaleBlockRevision) {
		t.Fatalf("apply error = %v, want ErrDocsStaleBlockRevision", err)
	}
	assertBlockTexts(t, listDocBlocks(t, blockRepo), []string{"Second paragraph"})
	assertProposalStatus(t, proposalRepo, created.ID, model.DocsChangeProposalStatusPending)
}

func TestDocsChangeProposalServiceApplyDeleteBlockRejectsDocumentRewrite(t *testing.T) {
	ctx := context.Background()
	svc, proposalRepo, blockRepo, blocks := setupBlockProposalApplyTest(t)
	created := createDeleteProposal(t, proposalRepo, blocks[0])
	// A document proposal rebuilds the content from markdown, which gives every
	// block a new ID; here it also rewords the block the delete targets.
	markdown := "First paragraph, reworded\n\nSecond paragraph"
	rewrite, err := svc.Create(ctx, "ws-1", model.CreateDocsChangeProposalRequest{
		Scope: "document", DocumentID: "doc-1", Summary: "Rewrite", ContentMarkdown: markdown,
		Content: tiptap.MarkdownToJSON(markdown), CreatedBy: "agent-1",
	})
	if err != nil {
		t.Fatalf("create document proposal: %v", err)
	}
	if _, _, err := svc.Apply(ctx, "ws-1", "doc-1", rewrite.ID, "user-1"); err != nil {
		t.Fatalf("apply document proposal: %v", err)
	}

	_, _, err = svc.Apply(ctx, "ws-1", "doc-1", created.ID, "user-1")
	if !errors.Is(err, ErrDocsStaleBlockRevision) {
		t.Fatalf("apply error = %v, want ErrDocsStaleBlockRevision", err)
	}
	assertBlockTexts(t, listDocBlocks(t, blockRepo), []string{"First paragraph, reworded", "Second paragraph"})
	assertProposalStatus(t, proposalRepo, created.ID, model.DocsChangeProposalStatusPending)
}

func TestDocsChangeProposalServiceApplyDeleteBlockRejectsTextMovedToNewBlock(t *testing.T) {
	ctx := context.Background()
	svc, proposalRepo, blockRepo, blocks := setupBlockProposalApplyTest(t)
	created := createDeleteProposal(t, proposalRepo, blocks[0])
	// Only the first block loses its ID (cut and paste), so the save removes it alone.
	moved := `{"type":"doc","content":[` +
		`{"type":"paragraph","attrs":{"blockId":"` + blocks[1].ID + `"},"content":[{"type":"text","text":"Second paragraph"}]},` +
		`{"type":"paragraph","content":[{"type":"text","text":"First paragraph"}]}]}`
	if _, err := svc.contentSvc.Save(ctx, "doc-1", json.RawMessage(moved), "editor-1"); err != nil {
		t.Fatalf("save moved content: %v", err)
	}

	_, _, err := svc.Apply(ctx, "ws-1", "doc-1", created.ID, "user-1")
	if !errors.Is(err, ErrDocsStaleBlockRevision) {
		t.Fatalf("apply error = %v, want ErrDocsStaleBlockRevision", err)
	}
	assertBlockTexts(t, listDocBlocks(t, blockRepo), []string{"Second paragraph", "First paragraph"})
	assertProposalStatus(t, proposalRepo, created.ID, model.DocsChangeProposalStatusPending)
}

func TestDocsChangeProposalServiceApplyDeleteBlockRejectsEditedThenDeletedBlock(t *testing.T) {
	ctx := context.Background()
	svc, proposalRepo, blockRepo, blocks := setupBlockProposalApplyTest(t)
	created := createDeleteProposal(t, proposalRepo, blocks[0])
	edit := json.RawMessage(`{"type":"paragraph","content":[{"type":"text","text":"First paragraph, edited"}]}`)
	if _, err := svc.blockSvc.Patch(ctx, "doc-1", blocks[0].ID, blocks[0].Revision, edit, "editor-1"); err != nil {
		t.Fatalf("edit block: %v", err)
	}
	if _, err := svc.blockSvc.Delete(ctx, "doc-1", blocks[0].ID, "editor-1"); err != nil {
		t.Fatalf("delete block: %v", err)
	}

	_, _, err := svc.Apply(ctx, "ws-1", "doc-1", created.ID, "user-1")
	if !errors.Is(err, ErrDocsStaleBlockRevision) {
		t.Fatalf("apply error = %v, want ErrDocsStaleBlockRevision", err)
	}
	assertBlockTexts(t, listDocBlocks(t, blockRepo), []string{"Second paragraph"})
	assertProposalStatus(t, proposalRepo, created.ID, model.DocsChangeProposalStatusPending)
}

func TestDocsChangeProposalServiceApplyDeleteBlockRefusesLockedDocument(t *testing.T) {
	ctx := context.Background()
	svc, proposalRepo, blockRepo, blocks := setupBlockProposalApplyTest(t)
	created := createDeleteProposal(t, proposalRepo, blocks[0])
	if _, err := svc.blockSvc.Delete(ctx, "doc-1", blocks[0].ID, "editor-1"); err != nil {
		t.Fatalf("delete block: %v", err)
	}
	if err := blockRepo.GetDB().Exec(`UPDATE docs_documents SET is_locked = ? WHERE id = ?`, true, "doc-1").Error; err != nil {
		t.Fatalf("lock document: %v", err)
	}

	_, _, err := svc.Apply(ctx, "ws-1", "doc-1", created.ID, "user-1")
	if !errors.Is(err, ErrDocsDocumentLocked) {
		t.Fatalf("apply error = %v, want ErrDocsDocumentLocked", err)
	}
	assertProposalStatus(t, proposalRepo, created.ID, model.DocsChangeProposalStatusPending)
}

func TestDocsChangeProposalServiceApplyInsertAfterRetryAddsBlocksOnce(t *testing.T) {
	ctx := context.Background()
	svc, proposalRepo, blockRepo, blocks := setupBlockProposalApplyTest(t)
	content, err := commandProposalInsertContentFromMarkdown("Inserted one\n\nInserted two")
	if err != nil {
		t.Fatalf("build insert content: %v", err)
	}
	created, err := svc.Create(ctx, "ws-1", model.CreateDocsChangeProposalRequest{
		Scope: "insert_after", DocumentID: "doc-1", BlockID: &blocks[0].ID, Revision: blocks[0].Revision,
		Summary: "Add two steps", ContentMarkdown: "Inserted one\n\nInserted two", Content: content, CreatedBy: "agent-1",
	})
	if err != nil {
		t.Fatalf("create insert proposal: %v", err)
	}
	failNextProposalStatusUpdate(t, blockRepo.GetDB())

	if _, _, err := svc.Apply(ctx, "ws-1", "doc-1", created.ID, "user-1"); err == nil {
		t.Fatal("first apply succeeded, want the injected status update failure")
	}
	assertBlockTexts(t, listDocBlocks(t, blockRepo), []string{"First paragraph", "Second paragraph"})
	assertProposalStatus(t, proposalRepo, created.ID, model.DocsChangeProposalStatusPending)
	if _, _, err := svc.Apply(ctx, "ws-1", "doc-1", created.ID, "user-1"); err != nil {
		t.Fatalf("retried apply: %v", err)
	}

	after, err := blockRepo.ListByDocument(ctx, "doc-1", false)
	if err != nil {
		t.Fatalf("list blocks after retry: %v", err)
	}
	assertBlockTexts(t, after, []string{"First paragraph", "Inserted one", "Inserted two", "Second paragraph"})
	proposal, err := proposalRepo.GetByID(ctx, "ws-1", created.ID)
	if err != nil {
		t.Fatalf("reload proposal: %v", err)
	}
	if proposal.Status != model.DocsChangeProposalStatusApplied {
		t.Errorf("proposal status = %q, want applied", proposal.Status)
	}
}

func TestDocsChangeProposalServiceDiscardedInsertLeavesDocumentUnchanged(t *testing.T) {
	for _, scenario := range []string{"discard during apply", "discard after failed status update"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			svc, proposals, blocks, original := setupBlockProposalApplyTest(t)
			proposal := createInsertProposal(t, svc, original[0])
			documentContent := func() string {
				t.Helper()
				content, err := svc.contentSvc.Get(ctx, "doc-1")
				if err != nil || content == nil {
					t.Fatalf("load document: %v", err)
				}
				return string(content.Content)
			}
			before := documentContent()
			discard := func() {
				if _, err := svc.Discard(ctx, "ws-1", "doc-1", proposal.ID, "reviewer-2"); err != nil {
					t.Fatalf("discard proposal: %v", err)
				}
			}
			if scenario == "discard during apply" {
				runOnceAfterQuery(t, blocks.GetDB(), "docs_change_proposals", discard)
			} else {
				failNextProposalStatusUpdate(t, blocks.GetDB())
			}

			_, _, err := svc.Apply(ctx, "ws-1", "doc-1", proposal.ID, "reviewer-1")
			if err == nil {
				t.Fatal("apply unexpectedly succeeded")
			}
			if scenario == "discard after failed status update" {
				discard()
			} else if !errors.Is(err, ErrDocsChangeProposalResolved) {
				t.Fatalf("apply error = %v, want proposal already resolved", err)
			}
			assertProposalStatus(t, proposals, proposal.ID, model.DocsChangeProposalStatusDiscarded)
			if documentContent() != before {
				t.Fatal("discarded insert changed the document content")
			}
			assertBlockTexts(t, listDocBlocks(t, blocks), []string{"First paragraph", "Second paragraph"})
		})
	}
}

func TestCommandProposalInsertContentFromMarkdown(t *testing.T) {
	raw, err := commandProposalInsertContentFromMarkdown("New step.\n\n![Settings page](helpin://artifacts/abc)")
	if err != nil {
		t.Fatalf("build insert content: %v", err)
	}
	var doc struct {
		Content []struct {
			Type  string         `json:"type"`
			Attrs map[string]any `json:"attrs"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("decode insert content: %v", err)
	}
	if len(doc.Content) != 2 || doc.Content[1].Type != "resizableImage" || doc.Content[1].Attrs["src"] != "helpin://artifacts/abc" {
		t.Fatalf("insert content = %s, want a paragraph and a resizableImage", raw)
	}
}

func TestPublishDocumentChangeProposalCommandBlockScopes(t *testing.T) {
	tests := []struct {
		name      string
		input     func(block model.DocsBlock) string
		wantErr   string
		wantStale bool
	}{
		{
			name: "accepts an insert",
			input: func(b model.DocsBlock) string {
				return proposalCommandInput("insert_after", b.ID, b.Revision, "New step")
			},
		},
		{
			name:  "accepts a delete without content",
			input: func(b model.DocsBlock) string { return proposalCommandInput("delete_block", b.ID, b.Revision, "") },
		},
		{
			name: "requires block_id for an insert",
			input: func(b model.DocsBlock) string {
				return proposalCommandInput("insert_after", "", b.Revision, "New step")
			},
			wantErr: "block_id is required",
		},
		{
			name:    "requires a revision for a delete",
			input:   func(b model.DocsBlock) string { return proposalCommandInput("delete_block", b.ID, 0, "") },
			wantErr: "revision is required",
		},
		{
			name:    "requires content for an insert",
			input:   func(b model.DocsBlock) string { return proposalCommandInput("insert_after", b.ID, b.Revision, "") },
			wantErr: "content is required",
		},
		{
			name: "rejects content on a delete",
			input: func(b model.DocsBlock) string {
				return proposalCommandInput("delete_block", b.ID, b.Revision, "Replacement")
			},
			wantErr: "content must be empty for delete_block proposals",
		},
		{
			name:      "rejects a stale revision",
			input:     func(b model.DocsBlock) string { return proposalCommandInput("delete_block", b.ID, b.Revision+1, "") },
			wantStale: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, _, _, blocks := setupBlockProposalApplyTest(t)
			commands := NewInternalCommandService(nil, nil, nil, nil, nil, nil, nil, nil)
			commands.SetDocsChangeProposalService(svc)
			commands.SetDocsBlockService(svc.blockSvc)

			output, err := commands.Execute(context.Background(), model.InternalCommandContext{
				WorkspaceID: "ws-1", TargetType: "document", TargetID: "doc-1",
			}, "docs.publish_document_change_proposal", json.RawMessage(tt.input(blocks[0])))

			switch {
			case tt.wantStale:
				if !errors.Is(err, ErrDocsStaleBlockRevision) {
					t.Fatalf("error = %v, want ErrDocsStaleBlockRevision", err)
				}
			case tt.wantErr != "":
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want %q", err, tt.wantErr)
				}
			case err != nil:
				t.Fatalf("publish proposal: %v", err)
			default:
				var result struct {
					Status string `json:"status"`
				}
				if err := json.Unmarshal(output, &result); err != nil || result.Status != "submitted" {
					t.Fatalf("output = %s, err = %v, want status submitted", output, err)
				}
			}
		})
	}
}

func proposalCommandInput(scope, blockID string, revision int, content string) string {
	return fmt.Sprintf(`{"scope":%q,"document_id":"doc-1","block_id":%q,"revision":%d,"content":%q,"summary":"Change"}`,
		scope, blockID, revision, content)
}

func TestDocsProposalStaleDocComparison(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _ := setupBlockProposalApplyTest(t)
	p, err := svc.Create(ctx, "ws-1", model.CreateDocsChangeProposalRequest{Scope: "document", DocumentID: "doc-1", Summary: "Change", ContentMarkdown: "Earlier proposal", Content: tiptap.MarkdownToJSON("Earlier proposal"), CreatedBy: "agent-1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.contentSvc.Save(ctx, "doc-1", tiptap.MarkdownToJSON("Later human revision"), "user-1"); err != nil {
		t.Fatal(err)
	}
	if !svc.BaseChanged(ctx, p) {
		t.Fatal("expected changed base")
	}
	_, _, err = svc.Apply(ctx, "ws-1", "doc-1", p.ID, "user-1")
	if !errors.Is(err, ErrDocsContentConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}
	r, err := svc.contentSvc.Get(ctx, "doc-1")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(r.ContentText) != "Later human revision" {
		t.Fatal(r.ContentText)
	}
}

func TestDocsProposalStatusFailure(t *testing.T) {
	for _, scope := range []string{"block", "document"} {
		t.Run(scope, func(t *testing.T) {
			ctx := context.Background()
			svc, pr, br, bl := setupBlockProposalApplyTest(t)
			md := "Replacement text"
			req := model.CreateDocsChangeProposalRequest{Scope: scope, DocumentID: "doc-1", Summary: "Change", ContentMarkdown: md, Content: tiptap.MarkdownToJSON(md), CreatedBy: "agent-1"}
			if scope == "block" {
				req.BlockID = &bl[0].ID
				req.Revision = bl[0].Revision
				raw, err := commandProposalBlockContentFromMarkdown(bl[0].Content, md)
				if err != nil {
					t.Fatal(err)
				}
				req.Content = raw
			}
			p, err := svc.Create(ctx, "ws-1", req)
			if err != nil {
				t.Fatal(err)
			}
			if len(p.BaseContent) == 0 {
				t.Fatal("missing original structured content")
			}
			failNextProposalStatusUpdate(t, br.GetDB())
			_, _, applyErr := svc.Apply(ctx, "ws-1", "doc-1", p.ID, "user-1")
			r, err := svc.contentSvc.Get(ctx, "doc-1")
			if err != nil {
				t.Fatal(err)
			}
			p, err = pr.GetByID(ctx, "ws-1", p.ID)
			if err != nil {
				t.Fatal(err)
			}
			if applyErr == nil || p.Status != "pending" || strings.Contains(r.ContentText, md) {
				t.Fatalf("scope %s, error %v, text %q, status %s", scope, applyErr, r.ContentText, p.Status)
			}
		})
	}
}

func TestDocsChangeProposalFlowAttribution(t *testing.T) {
	db := setupDocsChangeProposalServiceTestDB(t)
	for _, statement := range []string{
		`CREATE TABLE automation_rules (id TEXT PRIMARY KEY, workspace_id TEXT, name TEXT)`,
		`CREATE TABLE agent_trigger_executions (workspace_id TEXT, run_id TEXT, reference_type TEXT, reference_id TEXT)`,
		`INSERT INTO docs_documents (id,workspace_id,space_id,title,status,visibility,created_by) VALUES ('doc','ws','space','Shortcuts','published','workspace_wide','user')`,
		`INSERT INTO docs_change_proposals (id,workspace_id,document_id,agent_run_id,scope,summary,content_markdown,content,sources,created_by)
		VALUES ('p','ws','doc','run','block','Edit','Edit',CAST('{}' AS BLOB),CAST('[]' AS BLOB),'agent'),
		('q','ws','doc','other','block','Edit','Edit',CAST('{}' AS BLOB),CAST('[]' AS BLOB),'agent')`,
		`INSERT INTO automation_rules VALUES ('flow','ws','Maintain docs'),('foreign','elsewhere','Private')`,
		`INSERT INTO agent_trigger_executions VALUES ('ws','run','automation_rule','flow'),
			('elsewhere','other','automation_rule','flow'), ('ws','other','automation_rule','foreign'),
			('ws','other','agent','flow')`,
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc := NewDocsChangeProposalService(repository.NewDocsChangeProposalRepository(db), repository.NewDocsDocumentRepository(db), nil, nil, nil, nil)
	authz := authorization.NewAuthzService(db, nil, nil)
	svc.SetFlowAccess(authz)
	for _, tc := range []struct {
		role, workspace string
		visible         bool
	}{
		{model.RoleOwner, "ws", true}, {model.RoleMember, "ws", false}, {model.RoleAdmin, "elsewhere", false},
	} {
		t.Run(tc.role, func(t *testing.T) {
			ctx := authorization.WithActor(context.Background(), &authorization.Actor{WorkspaceID: tc.workspace, Role: tc.role})
			proposals, err := svc.ListPending(ctx, "ws", "doc")
			if err != nil || len(proposals) != 2 {
				t.Fatalf("list: %v, got %d", err, len(proposals))
			}
			for _, p := range proposals {
				detail, err := svc.Get(ctx, "ws", "doc", p.ID)
				if err != nil {
					t.Fatal(err)
				}
				for _, flow := range []*model.DocsProposalFlow{p.Flow, detail.Flow} {
					if tc.visible && p.ID == "p" {
						if flow == nil || flow.ID != "flow" || flow.Name != "Maintain docs" {
							t.Fatalf("missing flow: %+v", flow)
						}
					} else if flow != nil {
						t.Fatalf("unrelated or inaccessible flow: %+v", flow)
					}
				}
			}
		})
	}
}
