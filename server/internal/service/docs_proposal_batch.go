package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/tiptap"
)

type ProposalBatch struct {
	IDs    []string `json:"proposal_ids"`
	Action string   `json:"action"`
}

type ProposalBatchResult struct {
	Proposals []model.DocsChangeProposal `json:"proposals"`
	Content   *model.DocsContent         `json:"content,omitempty"`
}

// Resolve only IDs the reviewer actually saw. A new suggestion arriving while
// the article is open must never be accepted or rejected implicitly.
func (s *DocsChangeProposalService) ResolveBatch(ctx context.Context, workspaceID, documentID, actorID string, input ProposalBatch) (*ProposalBatchResult, error) {
	if len(input.IDs) < 2 || (input.Action != "accept" && input.Action != "reject") {
		return nil, ErrProposalSelection
	}
	pending, err := s.ListPending(ctx, workspaceID, documentID)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]model.DocsChangeProposal, len(pending))
	for _, p := range pending {
		byID[p.ID] = p
	}
	sort.Strings(input.IDs) // acquire status row locks in a consistent order
	result := &ProposalBatchResult{}
	for i, id := range input.IDs {
		if i > 0 && input.IDs[i-1] == id {
			return nil, ErrProposalSelection
		}
		p, ok := byID[id]
		if !ok {
			return nil, ErrDocsChangeProposalResolved
		}
		result.Proposals = append(result.Proposals, p)
	}
	status := model.DocsChangeProposalStatusDiscarded
	resolve := func(tx *gorm.DB) error {
		for _, p := range result.Proposals {
			if err := s.proposalRepo.ResolveTx(ctx, tx, workspaceID, p.ID, status, actorID); err != nil {
				return err
			}
		}
		return nil
	}
	if input.Action == "reject" {
		err = s.proposalRepo.Transaction(ctx, resolve)
	} else {
		status = model.DocsChangeProposalStatusApplied
		result.Content, err = s.applyReviewedBlocks(ctx, documentID, actorID, result.Proposals, resolve)
	}
	if err != nil {
		return nil, err
	}
	if result.Content != nil && s.versionSvc != nil {
		snapshot := &model.DocsChangeProposal{DocumentID: documentID, WorkspaceID: workspaceID, Summary: fmt.Sprintf("%d reviewed updates", len(result.Proposals))}
		if _, err := s.versionSvc.SnapshotOnProposalApply(ctx, documentID, actorID, snapshot); err != nil {
			slog.WarnContext(ctx, "snapshot after document review failed", "document_id", documentID, "error", err)
		}
	}
	for i := range result.Proposals {
		p := &result.Proposals[i]
		p.Status = status
		p.ResolvedBy = &actorID
		s.publishProposalEvent("updated", p, actorID)
	}
	return result, nil
}

// Build the article in document order from a single snapshot. Never compose
// competing versions of a block or mix a document replacement with edits.
func (s *DocsChangeProposalService) applyReviewedBlocks(ctx context.Context, documentID, actorID string, proposals []model.DocsChangeProposal, resolve func(*gorm.DB) error) (*model.DocsContent, error) {
	targets := map[string]model.DocsChangeProposal{}
	for _, p := range proposals {
		id := derefString(p.BlockID)
		if _, exists := targets[id]; id == "" || exists || p.Scope == "document" {
			return nil, ErrProposalSelection
		}
		targets[id] = p
	}
	doc, err := s.blockSvc.loadEditableDocument(ctx, documentID)
	if err != nil {
		return nil, err
	}
	aggregate, err := s.blockSvc.currentAggregate(ctx, documentID)
	if err != nil {
		return nil, err
	}
	blocks, err := s.blockSvc.blockRepo.ListByDocument(ctx, documentID, false)
	if err != nil {
		return nil, err
	}
	live := map[string]model.DocsBlock{}
	for _, b := range blocks {
		live[b.ID] = b
	}
	next := make([]map[string]any, 0, len(aggregate.Content))
	for _, node := range aggregate.Content {
		id := aggregateBlockID(node)
		p, found := targets[id]
		if !found {
			next = append(next, node)
			continue
		}
		delete(targets, id)
		b, ok := live[id]
		if !ok {
			return nil, ErrDocsStaleBlockRevision
		}
		switch p.Scope {
		case "insert_after":
			var fragment struct {
				Content []json.RawMessage `json:"content"`
			}
			if json.Unmarshal(p.Content, &fragment) != nil || len(fragment.Content) == 0 {
				return nil, ErrProposalSelection
			}
			next = append(next, node)
			for _, raw := range fragment.Content {
				added, err := decodeBlockNode(raw)
				if err != nil {
					return nil, err
				}
				setAggregateBlockID(added, "")
				next = append(next, added)
			}
		case "block", "delete_block":
			current, err := json.Marshal(node)
			if err != nil {
				return nil, err
			}
			if p.Revision <= 0 || p.Revision != b.Revision || tiptap.DocumentVersion(current) != tiptap.DocumentVersion(b.Content) {
				return nil, ErrDocsStaleBlockRevision
			}
			if p.Scope == "block" {
				replacement, err := decodeBlockNode(p.Content)
				if err != nil {
					return nil, err
				}
				setAggregateBlockID(replacement, id)
				next = append(next, replacement)
			}
		default:
			return nil, ErrProposalSelection
		}
	}
	if len(targets) != 0 {
		return nil, ErrDocsStaleBlockRevision
	}
	aggregate.Content = next
	raw, err := json.Marshal(aggregate)
	if err != nil {
		return nil, err
	}
	saved, err := s.contentSvc.SaveVersionedThen(ctx, documentID, raw, actorID, aggregate.snapshotVersion, resolve)
	if err != nil {
		return nil, err
	}
	s.blockSvc.logBlockActivity(ctx, doc, actorID, "document_updated", map[string]interface{}{"reviewed_changes": len(proposals)})
	return saved, nil
}
