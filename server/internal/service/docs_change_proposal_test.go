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

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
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
			base_markdown TEXT NOT NULL DEFAULT '',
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
		base_markdown TEXT NOT NULL DEFAULT '',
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
	replace := &model.DocsChangeProposal{WorkspaceID: "ws-1", DocumentID: "doc-1", BlockID: &blocks[0].ID, Scope: "block", BaseMarkdown: "Old anchor text"}
	if !svc.BaseChanged(ctx, replace) {
		t.Fatal("BaseChanged = false for an edited block proposal, want true")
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
