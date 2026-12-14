package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/tiptap"
	"github.com/helpin-ai/helpin/server/internal/websocket"
	"gorm.io/gorm"
)

// proposalVersionSnapshotter is the small consumer interface used by
// DocsChangeProposalService to record an applied proposal in version history.
// Defined here (where it is consumed) so tests can inject fakes without
// pulling in the full DocsVersionService.
type proposalVersionSnapshotter interface {
	SnapshotOnProposalApply(ctx context.Context, documentID, userID string, proposal *model.DocsChangeProposal) (*model.DocsVersion, error)
}

type DocsChangeProposalService struct {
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
	proposal := &model.DocsChangeProposal{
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
		BaseMarkdown:    s.baseMarkdownForProposal(ctx, workspaceID, documentID, scope, blockID),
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

// baseMarkdownForProposal captures the content the proposal replaces, rendered
// as markdown, so reviewers get a like-for-like diff against the proposed
// markdown. For insert_after it is the anchor block. Failures are non-fatal —
// the proposal is valid without a base.
func (s *DocsChangeProposalService) baseMarkdownForProposal(ctx context.Context, workspaceID, documentID, scope string, blockID *string) string {
	switch scope {
	case "block", "insert_after", "delete_block":
		if s.blockSvc == nil || blockID == nil {
			return ""
		}
		blocks, err := s.blockSvc.List(ctx, workspaceID, documentID)
		if err != nil {
			return ""
		}
		for i := range blocks {
			if blocks[i].ID != *blockID {
				continue
			}
			return docsMarkdownFromTiptap(json.RawMessage(`{"type":"doc","content":[`+string(blocks[i].Content)+`]}`), blocks[i].ContentText)
		}
	case "document":
		if s.contentSvc == nil {
			return ""
		}
		content, err := s.contentSvc.Get(ctx, documentID)
		if err != nil || content == nil {
			return ""
		}
		return docsMarkdownFromTiptap(content.Content, content.ContentText)
	}
	return ""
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
	return proposal, nil
}

func (s *DocsChangeProposalService) Apply(ctx context.Context, workspaceID, documentID, proposalID, actorID string) (*model.DocsChangeProposal, *model.DocsContent, error) {
	proposal, err := s.loadPending(ctx, workspaceID, proposalID)
	if err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(proposal.DocumentID) != strings.TrimSpace(documentID) {
		return nil, nil, ErrDocsChangeProposalNotFound
	}
	var content *model.DocsContent
	switch proposal.Scope {
	case "document":
		content, err = s.contentSvc.Save(ctx, proposal.DocumentID, proposal.Content, actorID)
	case "block":
		if proposal.BlockID == nil || strings.TrimSpace(*proposal.BlockID) == "" {
			return nil, nil, fmt.Errorf("block_id is required")
		}
		content, err = s.blockSvc.Patch(ctx, proposal.DocumentID, strings.TrimSpace(*proposal.BlockID), proposal.Revision, proposal.Content, actorID)
	case "insert_after":
		content, err = s.applyInsertAfterProposal(ctx, proposal, actorID)
	case "delete_block":
		// The delete and the status change share one transaction, so a
		// proposal is never left pending after its block was removed.
		content, err = s.applyDeleteBlockProposal(ctx, proposal, actorID)
	default:
		err = fmt.Errorf("unsupported proposal scope %q", proposal.Scope)
	}
	if err != nil {
		return nil, nil, err
	}
	if proposal.Scope != "delete_block" {
		if err := s.proposalRepo.Resolve(ctx, workspaceID, proposal.ID, model.DocsChangeProposalStatusApplied, actorID); err != nil {
			return nil, nil, err
		}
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
	return proposal, content, nil
}

// applyInsertAfterProposal adds the proposal's blocks right after its anchor
// block. The anchor only marks the position, so an edit to the anchor since
// the proposal was made does not block the insert.
func (s *DocsChangeProposalService) applyInsertAfterProposal(ctx context.Context, proposal *model.DocsChangeProposal, actorID string) (*model.DocsContent, error) {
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
	content, err := s.blockSvc.CreateBlocksOnce(ctx, proposal.DocumentID, anchorID, doc.Content, insertProposalBlockIDs(proposal.ID, len(doc.Content)), actorID)
	if errors.Is(err, errDocsAfterBlockNotFound) {
		return nil, fmt.Errorf("insert anchor block %s: %w", anchorID, ErrDocsProposalAnchorRemoved)
	}
	return content, err
}

// insertProposalBlockIDs derives stable IDs for the blocks an insert proposal
// adds. If marking the proposal applied fails after the blocks were saved, a
// retried apply finds them by ID instead of inserting a second copy.
func insertProposalBlockIDs(proposalID string, count int) []string {
	ids := make([]string, count)
	for i := range ids {
		ids[i] = uuid.NewSHA1(uuid.NameSpaceOID, []byte("helpin:docs-proposal:"+proposalID+":"+strconv.Itoa(i))).String()
	}
	return ids
}

// applyDeleteBlockProposal removes the proposal's block only when the block is
// unchanged since the proposal was made, so a reviewer never deletes text they
// have not seen. The proposal is marked applied in the same transaction as the
// delete: if either step fails, neither happens and a retry starts clean.
func (s *DocsChangeProposalService) applyDeleteBlockProposal(ctx context.Context, proposal *model.DocsChangeProposal, actorID string) (*model.DocsContent, error) {
	blockID := strings.TrimSpace(derefString(proposal.BlockID))
	if blockID == "" {
		return nil, fmt.Errorf("block_id is required")
	}
	return s.blockSvc.DeleteAtRevision(ctx, proposal.DocumentID, blockID, proposal.Revision, actorID, func(tx *gorm.DB) error {
		return s.proposalRepo.ResolveTx(ctx, tx, proposal.WorkspaceID, proposal.ID, model.DocsChangeProposalStatusApplied, actorID)
	})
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

// BaseChanged reports whether the content a proposal replaces has changed
// since the proposal was created. It compares the markdown captured at
// proposal time with the current rendering of the same document or block.
// A proposal without a captured base is never reported as changed.
func (s *DocsChangeProposalService) BaseChanged(ctx context.Context, proposal *model.DocsChangeProposal) bool {
	if s == nil || proposal == nil || strings.TrimSpace(proposal.BaseMarkdown) == "" {
		return false
	}
	// An insert replaces nothing; its anchor block only marks the position.
	if proposal.Scope == "insert_after" {
		return false
	}
	current := s.baseMarkdownForProposal(ctx, proposal.WorkspaceID, proposal.DocumentID, proposal.Scope, proposal.BlockID)
	return strings.TrimSpace(current) != strings.TrimSpace(proposal.BaseMarkdown)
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
