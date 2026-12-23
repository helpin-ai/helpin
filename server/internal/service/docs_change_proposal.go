package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/tiptap"
	"github.com/helpin-ai/helpin/server/internal/websocket"
)

// proposalVersionSnapshotter is the small consumer interface used by
// DocsChangeProposalService to record an applied proposal in version history.
// Defined here (where it is consumed) so tests can inject fakes without
// pulling in the full DocsVersionService.
type proposalVersionSnapshotter interface {
	SnapshotOnProposalApply(ctx context.Context, documentID, userID string, proposal *model.DocsChangeProposal) (*model.DocsVersion, error)
}

type DocsChangeProposalService struct {
	authz        *authorization.AuthzService
	proposalRepo *repository.DocsChangeProposalRepository
	docRepo      *repository.DocsDocumentRepository
	contentSvc   *DocsContentService
	blockSvc     *DocsBlockService
	versionSvc   proposalVersionSnapshotter
	wsPublisher  *websocket.Publisher
}

func NewDocsChangeProposalService(proposalRepo *repository.DocsChangeProposalRepository, docRepo *repository.DocsDocumentRepository, contentSvc *DocsContentService, blockSvc *DocsBlockService, versionSvc proposalVersionSnapshotter, wsPublisher *websocket.Publisher) *DocsChangeProposalService {
	return &DocsChangeProposalService{
		proposalRepo: proposalRepo,
		docRepo:      docRepo,
		contentSvc:   contentSvc,
		blockSvc:     blockSvc,
		versionSvc:   versionSvc,
		wsPublisher:  wsPublisher,
	}
}

func (s *DocsChangeProposalService) Create(ctx context.Context, workspaceID string, req model.CreateDocsChangeProposalRequest) (*model.DocsChangeProposal, error) {
	if s == nil || s.proposalRepo == nil {
		return nil, fmt.Errorf("docs change proposal service is not configured")
	}
	workspaceID = strings.TrimSpace(workspaceID)
	scope := strings.ToLower(strings.TrimSpace(req.Scope))
	documentID := strings.TrimSpace(req.DocumentID)
	summary := strings.TrimSpace(req.Summary)
	contentMarkdown := strings.TrimSpace(req.ContentMarkdown)
	createdBy := strings.TrimSpace(req.CreatedBy)
	if workspaceID == "" || documentID == "" {
		return nil, fmt.Errorf("workspace_id and document_id are required")
	}
	switch scope {
	case "document", "block", "insert_after", "delete_block":
	default:
		return nil, fmt.Errorf("scope must be document, block, insert_after, or delete_block")
	}
	if summary == "" {
		return nil, fmt.Errorf("summary is required")
	}
	// A delete removes the block, so it carries no replacement content.
	if scope == "delete_block" {
		contentMarkdown = ""
		req.Content = json.RawMessage(`{}`)
	} else if contentMarkdown == "" {
		return nil, fmt.Errorf("content_markdown is required")
	}
	if len(req.Content) == 0 || strings.TrimSpace(string(req.Content)) == "" || strings.TrimSpace(string(req.Content)) == "null" {
		return nil, fmt.Errorf("content is required")
	}
	doc, err := s.docRepo.GetByID(ctx, documentID)
	if err != nil {
		return nil, err
	}
	if doc == nil || doc.WorkspaceID != workspaceID {
		return nil, fmt.Errorf("document not found")
	}
	var blockID *string
	if scope != "document" {
		trimmedBlockID := strings.TrimSpace(derefString(req.BlockID))
		if trimmedBlockID == "" {
			return nil, fmt.Errorf("block_id is required for block proposals")
		}
		if req.Revision <= 0 {
			return nil, fmt.Errorf("revision is required for block proposals")
		}
		blockID = &trimmedBlockID
	} else if req.BlockID != nil && strings.TrimSpace(*req.BlockID) != "" {
		trimmedBlockID := strings.TrimSpace(*req.BlockID)
		blockID = &trimmedBlockID
	}
	sources := req.Sources
	if len(sources) == 0 || strings.TrimSpace(string(sources)) == "" || strings.TrimSpace(string(sources)) == "null" {
		sources = json.RawMessage(`[]`)
	} else {
		normalizedSources, err := json.Marshal(model.NormalizeDocsChangeProposalSources(sources))
		if err != nil {
			return nil, fmt.Errorf("marshal proposal sources: %w", err)
		}
		sources = normalizedSources
	}
	base, markdown, err := s.proposalBase(ctx, workspaceID, documentID, scope, blockID)
	if err != nil {
		return nil, err
	}
	proposal := &model.DocsChangeProposal{
		BaseContent:     base,
		MCPClientName:   model.MCPClientName(ctx),
		WorkspaceID:     workspaceID,
		DocumentID:      documentID,
		BlockID:         blockID,
		AgentID:         trimPtr(req.AgentID),
		AgentRunID:      trimPtr(req.AgentRunID),
		Scope:           scope,
		Status:          model.DocsChangeProposalStatusPending,
		Revision:        req.Revision,
		Summary:         summary,
		ContentMarkdown: contentMarkdown,
		BaseMarkdown:    markdown,
		Content:         append(json.RawMessage(nil), req.Content...),
		Sources:         append(json.RawMessage(nil), sources...),
		CreatedBy:       createdBy,
	}
	created, err := s.proposalRepo.Create(ctx, proposal)
	if err != nil {
		return nil, err
	}
	// A pending AI proposal is a meaningful document activity. Keep the parent
	// document in the Recent docs ordering even though its published content
	// has not changed yet.
	if err := s.docRepo.UpdateFields(ctx, documentID, map[string]interface{}{"updated_at": time.Now().UTC()}); err != nil {
		slog.WarnContext(ctx, "refresh document recency after change proposal", "error", err, "document_id", documentID)
	}
	s.publishProposalEvent("created", created, createdBy)
	return created, nil
}

// Capture both representations from one read. Markdown alone loses table
// structure and cannot safely identify a document revision.
func (s *DocsChangeProposalService) proposalBase(ctx context.Context, workspaceID, documentID, scope string, blockID *string) (json.RawMessage, string, error) {
	if scope == "document" && s.contentSvc != nil {
		c, err := s.contentSvc.Get(ctx, documentID)
		if err != nil {
			return nil, "", err
		}
		if c != nil {
			return c.Content, docsMarkdownFromTiptap(c.Content, c.ContentText), nil
		}
	}
	if scope != "document" && blockID != nil && s.blockSvc != nil {
		blocks, err := s.blockSvc.List(ctx, workspaceID, documentID)
		if err != nil {
			return nil, "", err
		}
		for _, b := range blocks {
			if b.ID == *blockID {
				return b.Content, docsMarkdownFromTiptap(json.RawMessage(`{"type":"doc","content":[`+string(b.Content)+`]}`), b.ContentText), nil
			}
		}
	}
	return nil, "", nil
}

// docsMarkdownFromTiptap converts a TipTap document to markdown, falling back
// to the derived plain text when conversion does not produce markdown.
func docsMarkdownFromTiptap(content json.RawMessage, fallbackText string) string {
	raw := strings.TrimSpace(string(content))
	if raw == "" {
		return strings.TrimSpace(fallbackText)
	}
	markdown := tiptap.RichTextToMarkdown(raw)
	if markdown == raw {
		return strings.TrimSpace(fallbackText)
	}
	return markdown
}

func (s *DocsChangeProposalService) SetFlowAccess(authz *authorization.AuthzService) {
	s.authz = authz
}

// Resolve at read time so renamed flows stay current and the caller must have
// the same access as GET /automation/flows. A missing flow never blocks review.
func (s *DocsChangeProposalService) attachFlows(ctx context.Context, ws string, proposals []model.DocsChangeProposal) {
	actor := authorization.GetActor(ctx)
	if s.authz == nil || actor == nil || actor.WorkspaceID != ws || !s.authz.Can(actor, authorization.PermPMRead) {
		return
	}
	var ids []string
	seen := make(map[string]bool)
	for i := range proposals {
		if id := proposals[i].AgentRunID; id != nil && *id != "" && !seen[*id] {
			ids = append(ids, *id)
			seen[*id] = true
		}
	}
	if len(ids) == 0 {
		return
	}
	allowed, err := s.authz.CanAccessModule(ctx, actor, model.ModuleAutomation)
	if err != nil {
		slog.WarnContext(ctx, "check proposal flow access", "workspace_id", ws, "error", err)
		return
	}
	if !allowed {
		return
	}
	flows, err := s.proposalRepo.FlowsByRun(ctx, ws, ids)
	if err != nil {
		slog.WarnContext(ctx, "load proposal flows", "workspace_id", ws, "error", err)
		return
	}
	for i := range proposals {
		if id := proposals[i].AgentRunID; id != nil {
			proposals[i].Flow = flows[*id]
		}
	}
}

func (s *DocsChangeProposalService) ListPending(ctx context.Context, workspaceID, documentID string) ([]model.DocsChangeProposal, error) {
	if s == nil || s.proposalRepo == nil {
		return nil, fmt.Errorf("docs change proposal service is not configured")
	}
	doc, err := s.docRepo.GetByID(ctx, documentID)
	if err != nil {
		return nil, err
	}
	if doc == nil || doc.WorkspaceID != workspaceID {
		return nil, fmt.Errorf("document not found")
	}
	proposals, err := s.proposalRepo.ListPendingByDocument(ctx, workspaceID, documentID)
	if err != nil {
		return nil, err
	}
	s.attachFlows(ctx, workspaceID, proposals)
	return proposals, nil
}

func (s *DocsChangeProposalService) Get(ctx context.Context, workspaceID, documentID, proposalID string) (*model.DocsChangeProposal, error) {
	if s == nil || s.proposalRepo == nil {
		return nil, fmt.Errorf("docs change proposal service is not configured")
	}
	proposal, err := s.proposalRepo.GetByDocumentIDAndID(ctx, strings.TrimSpace(workspaceID), strings.TrimSpace(documentID), strings.TrimSpace(proposalID))
	if err != nil {
		return nil, err
	}
	if proposal == nil {
		return nil, ErrDocsChangeProposalNotFound
	}
	proposals := []model.DocsChangeProposal{*proposal}
	s.attachFlows(ctx, proposal.WorkspaceID, proposals)
	return &proposals[0], nil
}

func (s *DocsChangeProposalService) Apply(ctx context.Context, workspaceID, documentID, proposalID, actorID string) (*model.DocsChangeProposal, *model.DocsContent, error) {
	proposal, err := s.loadPending(ctx, workspaceID, proposalID)
	if err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(proposal.DocumentID) != strings.TrimSpace(documentID) {
		return nil, nil, ErrDocsChangeProposalNotFound
	}
	// All edits commit only if this reviewer wins the pending status
	// update. A concurrent discard or a failed update rolls back the content too.
	resolveApplied := func(tx *gorm.DB) error {
		return s.proposalRepo.ResolveTx(ctx, tx, workspaceID, proposal.ID, model.DocsChangeProposalStatusApplied, actorID)
	}
	content, err := s.applyPending(ctx, proposal, actorID, resolveApplied)
	if err != nil {
		return nil, nil, err
	}
	return proposal, content, nil
}

func (s *DocsChangeProposalService) applyPending(ctx context.Context, proposal *model.DocsChangeProposal, actorID string, resolveApplied func(*gorm.DB) error) (*model.DocsContent, error) {
	var err error
	var content *model.DocsContent
	switch proposal.Scope {
	case "document":
		// A missing snapshot (including legacy proposals) matches only a
		// document with no content row. Never overwrite an unverifiable draft.
		if len(proposal.BaseContent) == 0 && proposal.BaseMarkdown != "" {
			return nil, ErrDocsContentConflict
		}
		content, err = s.contentSvc.SaveVersionedThen(ctx, proposal.DocumentID, proposal.Content, actorID, tiptap.DocumentVersion(proposal.BaseContent), resolveApplied)
	case "block":
		if proposal.BlockID == nil || strings.TrimSpace(*proposal.BlockID) == "" {
			return nil, fmt.Errorf("block_id is required")
		}
		content, err = s.blockSvc.patchThen(ctx, proposal.DocumentID, strings.TrimSpace(*proposal.BlockID), proposal.Revision, proposal.Content, actorID, resolveApplied)
	case "insert_after":
		content, err = s.applyInsertAfterProposal(ctx, proposal, actorID, resolveApplied)
	case "delete_block":
		blockID := strings.TrimSpace(derefString(proposal.BlockID))
		if blockID == "" {
			return nil, fmt.Errorf("block_id is required")
		}
		content, err = s.blockSvc.DeleteAtRevision(ctx, proposal.DocumentID, blockID, proposal.Revision, actorID, resolveApplied)
	default:
		err = fmt.Errorf("unsupported proposal scope %q", proposal.Scope)
	}
	if err != nil {
		return nil, err
	}
	proposal.Status = model.DocsChangeProposalStatusApplied
	proposal.ResolvedBy = &actorID
	// Record the applied change in version history. Failures here are
	// non-fatal: the proposal has already been applied and the content has
	// already been written, so we log and continue rather than unwinding.
	if s.versionSvc != nil {
		if _, err := s.versionSvc.SnapshotOnProposalApply(ctx, proposal.DocumentID, actorID, proposal); err != nil {
			slog.WarnContext(ctx, "snapshot on proposal apply failed",
				"error", err,
				"workspace_id", proposal.WorkspaceID,
				"document_id", proposal.DocumentID,
				"proposal_id", proposal.ID,
				"agent_id", derefString(proposal.AgentID),
				"agent_run_id", derefString(proposal.AgentRunID),
			)
		}
	}
	s.publishProposalEvent("updated", proposal, actorID)
	return content, nil
}

// applyInsertAfterProposal adds the proposal's blocks right after its anchor
// block. The anchor only marks the position, so an edit to the anchor since
// the proposal was made does not block the insert.
func (s *DocsChangeProposalService) applyInsertAfterProposal(ctx context.Context, proposal *model.DocsChangeProposal, actorID string, resolveApplied func(*gorm.DB) error) (*model.DocsContent, error) {
	anchorID := strings.TrimSpace(derefString(proposal.BlockID))
	if anchorID == "" {
		return nil, fmt.Errorf("block_id is required")
	}
	var doc struct {
		Content []json.RawMessage `json:"content"`
	}
	if err := json.Unmarshal(proposal.Content, &doc); err != nil {
		return nil, fmt.Errorf("parse insert proposal content: %w", err)
	}
	if len(doc.Content) == 0 {
		return nil, errCommandInput("insert proposal has no blocks")
	}
	content, _, err := s.blockSvc.createBlocks(ctx, proposal.DocumentID, &anchorID, false, doc.Content, actorID, resolveApplied)
	if errors.Is(err, errDocsAfterBlockNotFound) {
		return nil, fmt.Errorf("insert anchor block %s: %w", anchorID, ErrDocsProposalAnchorRemoved)
	}
	return content, err
}

func (s *DocsChangeProposalService) Discard(ctx context.Context, workspaceID, documentID, proposalID, actorID string) (*model.DocsChangeProposal, error) {
	proposal, err := s.loadPending(ctx, workspaceID, proposalID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(proposal.DocumentID) != strings.TrimSpace(documentID) {
		return nil, ErrDocsChangeProposalNotFound
	}
	if err := s.proposalRepo.Resolve(ctx, workspaceID, proposal.ID, model.DocsChangeProposalStatusDiscarded, actorID); err != nil {
		return nil, err
	}
	proposal.Status = model.DocsChangeProposalStatusDiscarded
	proposal.ResolvedBy = &actorID
	s.publishProposalEvent("updated", proposal, actorID)
	return proposal, nil
}

// BaseChanged compares structured content where available. Inserts depend
// on anchor existence only. Apply checks again under the document lock.
func (s *DocsChangeProposalService) BaseChanged(ctx context.Context, p *model.DocsChangeProposal) bool {
	if s == nil || p == nil || p.Scope == "insert_after" {
		return false
	}
	base, md, err := s.proposalBase(ctx, p.WorkspaceID, p.DocumentID, p.Scope, p.BlockID)
	if err != nil {
		return true
	}
	if len(p.BaseContent) > 0 || p.Scope == "document" {
		return tiptap.DocumentVersion(base) != tiptap.DocumentVersion(p.BaseContent) || len(p.BaseContent) == 0 && p.BaseMarkdown != ""
	}
	return p.BaseMarkdown != "" && strings.TrimSpace(md) != strings.TrimSpace(p.BaseMarkdown)
}

func (s *DocsChangeProposalService) loadPending(ctx context.Context, workspaceID, proposalID string) (*model.DocsChangeProposal, error) {
	if s == nil || s.proposalRepo == nil {
		return nil, fmt.Errorf("docs change proposal service is not configured")
	}
	proposal, err := s.proposalRepo.GetByID(ctx, workspaceID, proposalID)
	if err != nil {
		return nil, err
	}
	if proposal == nil {
		return nil, ErrDocsChangeProposalNotFound
	}
	if proposal.Status != model.DocsChangeProposalStatusPending {
		return nil, ErrDocsChangeProposalResolved
	}
	return proposal, nil
}

func (s *DocsChangeProposalService) publishProposalEvent(action string, proposal *model.DocsChangeProposal, actorID string) {
	if proposal == nil {
		return
	}
	publishWorkspaceEventWithParent(s.wsPublisher, action, "docs_change_proposal", proposal.ID, proposal.WorkspaceID, actorID, "docs_document", proposal.DocumentID, map[string]any{
		"document_id": proposal.DocumentID,
		"block_id":    derefString(proposal.BlockID),
		"status":      proposal.Status,
		"scope":       proposal.Scope,
	})
}
