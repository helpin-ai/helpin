package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/tiptap"
	"gorm.io/gorm"
)

// errDocsAfterBlockNotFound means the block an insert was anchored to is not
// in the document.
var errDocsAfterBlockNotFound = errCommandNotFound("after block")

// DocsBlockService exposes block-level operations while keeping docs_contents
// as the materialized compatibility aggregate.
type DocsBlockService struct {
	blockRepo  *repository.DocsBlockRepository
	contentSvc *DocsContentService
	docRepo    *repository.DocsDocumentRepository
	activity   *PMActivityService
}

func NewDocsBlockService(blockRepo *repository.DocsBlockRepository, contentSvc *DocsContentService, docRepo *repository.DocsDocumentRepository) *DocsBlockService {
	return &DocsBlockService{blockRepo: blockRepo, contentSvc: contentSvc, docRepo: docRepo}
}

func (s *DocsBlockService) SetActivityService(activity *PMActivityService) {
	s.activity = activity
}

func (s *DocsBlockService) List(ctx context.Context, workspaceID, documentID string) ([]model.DocsBlock, error) {
	doc, err := s.docRepo.GetByID(ctx, documentID)
	if err != nil {
		return nil, err
	}
	if doc == nil || doc.WorkspaceID != workspaceID {
		return nil, errCommandNotFound("document")
	}
	blocks, err := s.blockRepo.ListByDocument(ctx, documentID, false)
	if err != nil {
		return nil, err
	}
	attachDocsBlockAgentReadable(blocks)
	return blocks, nil
}

func attachDocsBlockAgentReadable(blocks []model.DocsBlock) {
	for idx := range blocks {
		blocks[idx].AgentReadable = docsBlockAgentProjection(blocks[idx])
	}
}

// Get returns one live block of the document, with its agent projection.
func (s *DocsBlockService) Get(ctx context.Context, documentID, blockID string) (*model.DocsBlock, error) {
	block, err := s.blockRepo.GetByID(ctx, blockID)
	if err != nil {
		return nil, err
	}
	if block == nil || block.DocumentID != documentID || block.DeletedAt != nil {
		return nil, errCommandNotFound("block")
	}
	block.AgentReadable = docsBlockAgentProjection(*block)
	return block, nil
}

func (s *DocsBlockService) Patch(ctx context.Context, documentID, blockID string, expectedRevision int, content json.RawMessage, actorID string) (*model.DocsContent, error) {
	if expectedRevision <= 0 {
		return nil, errCommandInput("revision is required")
	}
	doc, err := s.loadEditableDocument(ctx, documentID)
	if err != nil {
		return nil, err
	}
	block, err := s.blockRepo.GetByID(ctx, blockID)
	if err != nil {
		return nil, err
	}
	if block == nil || block.DocumentID != documentID || block.DeletedAt != nil {
		return nil, errCommandNotFound("block")
	}
	if block.Revision != expectedRevision {
		return nil, ErrDocsStaleBlockRevision
	}
	node, err := decodeBlockNode(content)
	if err != nil {
		return nil, err
	}
	setAggregateBlockID(node, blockID)
	aggregate, err := s.currentAggregate(ctx, documentID)
	if err != nil {
		return nil, err
	}
	replaced := false
	for i, child := range aggregate.Content {
		if aggregateBlockID(child) == blockID {
			current, err := json.Marshal(child)
			if err != nil {
				return nil, err
			}
			if tiptap.DocumentVersion(current) != tiptap.DocumentVersion(block.Content) {
				return nil, ErrDocsStaleBlockRevision
			}
			aggregate.Content[i] = node
			replaced = true
			break
		}
	}
	if !replaced {
		return nil, fmt.Errorf("block not found in document")
	}
	raw, _ := json.Marshal(aggregate)
	saved, err := s.contentSvc.SaveVersioned(ctx, documentID, raw, actorID, aggregate.snapshotVersion)
	if err != nil {
		return nil, err
	}
	s.logBlockActivity(ctx, doc, actorID, "block_updated", map[string]interface{}{
		"block_id":          block.ID,
		"block_type":        block.Type,
		"previous_revision": block.Revision,
		"next_revision":     block.Revision + 1,
	})
	return saved, nil
}

func (s *DocsBlockService) Create(ctx context.Context, documentID string, afterBlockID *string, content json.RawMessage, actorID string) (*model.DocsContent, error) {
	saved, _, err := s.CreateBlocks(ctx, documentID, afterBlockID, false, []json.RawMessage{content}, actorID)
	return saved, err
}

// CreateBlocks inserts one or more block nodes at a single position. When
// afterBlockID is set the nodes are inserted right after it; otherwise they are
// prepended when atStart is true or appended at the end of the document. It
// returns the saved aggregate plus the stable IDs assigned to the inserted
// blocks, in insertion order.
func (s *DocsBlockService) CreateBlocks(ctx context.Context, documentID string, afterBlockID *string, atStart bool, contents []json.RawMessage, actorID string) (*model.DocsContent, []string, error) {
	return s.createBlocks(ctx, documentID, afterBlockID, atStart, contents, nil, actorID)
}

// CreateBlocksOnce inserts blocks with caller-chosen IDs right after
// afterBlockID. If any of those IDs is already in the document, an earlier
// call inserted the blocks, so it saves nothing and returns the current
// content. Callers derive the IDs from the request so a retry is safe.
func (s *DocsBlockService) CreateBlocksOnce(ctx context.Context, documentID, afterBlockID string, contents []json.RawMessage, blockIDs []string, actorID string) (*model.DocsContent, error) {
	if len(blockIDs) != len(contents) {
		return nil, fmt.Errorf("got %d block ids for %d blocks", len(blockIDs), len(contents))
	}
	saved, _, err := s.createBlocks(ctx, documentID, &afterBlockID, false, contents, blockIDs, actorID)
	return saved, err
}

// createBlocks implements CreateBlocks. With blockIDs set, the inserted
// blocks get those IDs and an insert already in the document is skipped.
func (s *DocsBlockService) createBlocks(ctx context.Context, documentID string, afterBlockID *string, atStart bool, contents []json.RawMessage, blockIDs []string, actorID string) (*model.DocsContent, []string, error) {
	if len(contents) == 0 {
		return nil, nil, errCommandInput("at least one block is required")
	}
	doc, err := s.loadEditableDocument(ctx, documentID)
	if err != nil {
		return nil, nil, err
	}
	nodes := make([]map[string]any, 0, len(contents))
	for i, content := range contents {
		node, err := decodeBlockNode(content)
		if err != nil {
			return nil, nil, err
		}
		id := ""
		if blockIDs != nil {
			id = blockIDs[i]
		}
		setAggregateBlockID(node, id)
		nodes = append(nodes, node)
	}
	aggregate, err := s.currentAggregate(ctx, documentID)
	if err != nil {
		return nil, nil, err
	}
	if blockIDs != nil && aggregateHasAnyBlock(aggregate, blockIDs) {
		current, err := s.contentSvc.Get(ctx, documentID)
		if err != nil {
			return nil, nil, err
		}
		return current, blockIDs, nil
	}
	insertAt := len(aggregate.Content)
	if atStart {
		insertAt = 0
	}
	if afterBlockID != nil && strings.TrimSpace(*afterBlockID) != "" {
		insertAt = -1
		for i, child := range aggregate.Content {
			if aggregateBlockID(child) == strings.TrimSpace(*afterBlockID) {
				insertAt = i + 1
				break
			}
		}
		if insertAt < 0 {
			return nil, nil, errDocsAfterBlockNotFound
		}
	}
	next := make([]map[string]any, 0, len(aggregate.Content)+len(nodes))
	next = append(next, aggregate.Content[:insertAt]...)
	next = append(next, nodes...)
	next = append(next, aggregate.Content[insertAt:]...)
	aggregate.Content = next
	raw, _ := json.Marshal(aggregate)
	saved, err := s.contentSvc.SaveVersioned(ctx, documentID, raw, actorID, aggregate.snapshotVersion)
	if err != nil {
		return nil, nil, err
	}
	createdIDs := make([]string, 0, len(nodes))
	for i, node := range nodes {
		createdID, createdType := aggregateBlockAt(saved.Content, insertAt+i)
		createdIDs = append(createdIDs, createdID)
		s.logBlockActivity(ctx, doc, actorID, "block_created", map[string]interface{}{
			"block_id":       createdID,
			"block_type":     firstNonBlank(createdType, asBlockString(node["type"])),
			"after_block_id": derefString(afterBlockID),
		})
	}
	return saved, createdIDs, nil
}

func (s *DocsBlockService) Reorder(ctx context.Context, documentID string, blockIDs []string, actorID string) (*model.DocsContent, error) {
	if len(blockIDs) == 0 {
		return nil, errCommandInput("block_ids is required")
	}
	doc, err := s.loadEditableDocument(ctx, documentID)
	if err != nil {
		return nil, err
	}
	aggregate, err := s.currentAggregate(ctx, documentID)
	if err != nil {
		return nil, err
	}
	byID := map[string]map[string]any{}
	for _, child := range aggregate.Content {
		if id := aggregateBlockID(child); id != "" {
			byID[id] = child
		}
	}
	next := make([]map[string]any, 0, len(aggregate.Content))
	seen := map[string]struct{}{}
	for _, id := range blockIDs {
		id = strings.TrimSpace(id)
		child, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("block %s not found", id)
		}
		next = append(next, child)
		seen[id] = struct{}{}
	}
	for _, child := range aggregate.Content {
		id := aggregateBlockID(child)
		if id == "" {
			next = append(next, child)
			continue
		}
		if _, ok := seen[id]; !ok {
			next = append(next, child)
		}
	}
	aggregate.Content = next
	raw, _ := json.Marshal(aggregate)
	saved, err := s.contentSvc.SaveVersioned(ctx, documentID, raw, actorID, aggregate.snapshotVersion)
	if err != nil {
		return nil, err
	}
	s.logBlockActivity(ctx, doc, actorID, "blocks_reordered", map[string]interface{}{
		"block_ids": blockIDs,
	})
	return saved, nil
}

// Delete removes a block from the document, whatever its current content.
func (s *DocsBlockService) Delete(ctx context.Context, documentID, blockID, actorID string) (*model.DocsContent, error) {
	doc, err := s.loadEditableDocument(ctx, documentID)
	if err != nil {
		return nil, err
	}
	return s.deleteBlock(ctx, doc, blockID, actorID, nil, nil)
}

// DeleteAtRevision removes a block only while it still has expectedRevision.
// The revision is checked against the same content snapshot the delete saves,
// and the save refuses a snapshot that changed, so an edit that lands during
// the call fails the delete instead of removing text the caller has not seen.
// A block that is already gone is reported as stale. afterSave, when set, runs
// in the save's transaction, so the caller can record the delete atomically.
func (s *DocsBlockService) DeleteAtRevision(ctx context.Context, documentID, blockID string, expectedRevision int, actorID string, afterSave func(tx *gorm.DB) error) (*model.DocsContent, error) {
	if expectedRevision <= 0 {
		return nil, errCommandInput("revision is required")
	}
	doc, err := s.loadEditableDocument(ctx, documentID)
	if err != nil {
		return nil, err
	}
	block, err := s.blockRepo.GetByID(ctx, blockID)
	if err != nil {
		return nil, err
	}
	if block == nil || block.DocumentID != documentID {
		return nil, errCommandNotFound("block")
	}
	if block.Revision != expectedRevision || block.DeletedAt != nil {
		return nil, ErrDocsStaleBlockRevision
	}
	expectedContent := tiptap.DocumentVersion(block.Content)
	return s.deleteBlock(ctx, doc, blockID, actorID, func(child map[string]any) error {
		current, err := json.Marshal(child)
		if err != nil {
			return fmt.Errorf("encode block %s: %w", blockID, err)
		}
		if tiptap.DocumentVersion(current) != expectedContent {
			return ErrDocsStaleBlockRevision
		}
		return nil
	}, afterSave)
}

// deleteBlock removes blockID from one content snapshot of doc and saves it
// only if that snapshot is still current. check, when set, vets the block as
// it appears in the snapshot; afterSave, when set, runs in the save's
// transaction.
func (s *DocsBlockService) deleteBlock(ctx context.Context, doc *model.DocsDocument, blockID, actorID string, check func(map[string]any) error, afterSave func(tx *gorm.DB) error) (*model.DocsContent, error) {
	documentID := doc.ID
	aggregate, err := s.currentAggregate(ctx, documentID)
	if err != nil {
		return nil, err
	}
	next := make([]map[string]any, 0, len(aggregate.Content))
	removed := false
	removedType := ""
	for _, child := range aggregate.Content {
		if aggregateBlockID(child) == blockID {
			if check != nil {
				if err := check(child); err != nil {
					return nil, err
				}
			}
			removed = true
			removedType = asBlockString(child["type"])
			continue
		}
		next = append(next, child)
	}
	if !removed {
		return nil, errCommandNotFound("block")
	}
	aggregate.Content = next
	raw, err := json.Marshal(aggregate)
	if err != nil {
		return nil, fmt.Errorf("encode document %s without block %s: %w", documentID, blockID, err)
	}
	saved, err := s.contentSvc.SaveVersionedThen(ctx, documentID, raw, actorID, aggregate.snapshotVersion, afterSave)
	if err != nil {
		return nil, err
	}
	s.logBlockActivity(ctx, doc, actorID, "block_deleted", map[string]interface{}{
		"block_id":   blockID,
		"block_type": removedType,
	})
	return saved, nil
}

func (s *DocsBlockService) MarkStaleFromSupport(ctx context.Context, workspaceID, documentID, blockID, gapID, reason, sourceSignal string) error {
	doc, err := s.docRepo.GetByID(ctx, documentID)
	if err != nil {
		return err
	}
	if doc == nil || doc.WorkspaceID != workspaceID {
		return errCommandNotFound("document")
	}
	aggregate, err := s.currentAggregate(ctx, documentID)
	if err != nil {
		return err
	}
	targetIndex := -1
	blockID = strings.TrimSpace(blockID)
	if blockID != "" {
		for idx, child := range aggregate.Content {
			if aggregateBlockID(child) == blockID {
				targetIndex = idx
				break
			}
		}
	}
	if targetIndex < 0 && len(aggregate.Content) > 0 {
		targetIndex = 0
	}
	if targetIndex < 0 {
		return nil
	}

	target := aggregate.Content[targetIndex]
	attrs, _ := target["attrs"].(map[string]any)
	if attrs == nil {
		attrs = map[string]any{}
		target["attrs"] = attrs
	}
	if aggregateBlockID(target) == "" && blockID != "" {
		attrs["blockId"] = blockID
	}
	markedAt := time.Now().UTC().Format(time.RFC3339)
	attrs["staleState"] = "support_gap"
	attrs["staleReason"] = firstNonBlank(reason, "Support feedback indicates this content may be stale.")
	attrs["staleSource"] = firstNonBlank(sourceSignal, "support")
	attrs["staleGapId"] = strings.TrimSpace(gapID)
	attrs["staleMarkedAt"] = markedAt

	raw, _ := json.Marshal(aggregate)
	if _, err := s.contentSvc.SaveVersioned(ctx, documentID, raw, "", aggregate.snapshotVersion); err != nil {
		return err
	}
	s.logBlockActivity(ctx, doc, "", "block_marked_stale", map[string]interface{}{
		"block_id":          aggregateBlockID(target),
		"block_type":        asBlockString(target["type"]),
		"gap_id":            strings.TrimSpace(gapID),
		"reason":            attrs["staleReason"],
		"source_signal":     attrs["staleSource"],
		"stale_marked_at":   markedAt,
		"fallback_to_first": blockID == "",
	})
	return nil
}

func (s *DocsBlockService) checkEditable(ctx context.Context, documentID string) error {
	_, err := s.loadEditableDocument(ctx, documentID)
	return err
}

func (s *DocsBlockService) loadEditableDocument(ctx context.Context, documentID string) (*model.DocsDocument, error) {
	doc, err := s.docRepo.GetByID(ctx, documentID)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, errCommandNotFound("document")
	}
	if err := checkLocked(doc); err != nil {
		return nil, err
	}
	return doc, nil
}

func (s *DocsBlockService) currentAggregate(ctx context.Context, documentID string) (*aggregateDoc, error) {
	content, err := s.contentSvc.Get(ctx, documentID)
	if err != nil {
		return nil, err
	}
	if content == nil || len(content.Content) == 0 {
		var raw json.RawMessage
		if content != nil {
			raw = content.Content
		}
		return &aggregateDoc{Type: "doc", Content: []map[string]any{}, snapshotVersion: tiptap.DocumentVersion(raw)}, nil
	}
	var aggregate aggregateDoc
	if err := json.Unmarshal(content.Content, &aggregate); err != nil || aggregate.Type != "doc" {
		return nil, fmt.Errorf("document content is not block-editable")
	}
	if aggregate.Content == nil {
		aggregate.Content = []map[string]any{}
	}
	aggregate.snapshotVersion = tiptap.DocumentVersion(content.Content)
	return &aggregate, nil
}

type aggregateDoc struct {
	snapshotVersion string
	Type            string           `json:"type"`
	Content         []map[string]any `json:"content,omitempty"`
}

func decodeBlockNode(raw json.RawMessage) (map[string]any, error) {
	raw = tiptap.NormalizeImageNodes(raw)
	var node map[string]any
	if err := json.Unmarshal(raw, &node); err != nil {
		return nil, fmt.Errorf("invalid block content: %w", err)
	}
	if strings.TrimSpace(asBlockString(node["type"])) == "" {
		return nil, errCommandInput("block content must include type")
	}
	// Reject structurally invalid nodes here rather than storing them: a bad
	// shape (for example "content" as a string) survives the round trip and
	// then breaks every reader of the document.
	if err := tiptap.ValidateBlockNode(raw); err != nil {
		return nil, err
	}
	return node, nil
}

func aggregateBlockID(node map[string]any) string {
	attrs, _ := node["attrs"].(map[string]any)
	if attrs == nil {
		return ""
	}
	return strings.TrimSpace(asBlockString(attrs["blockId"]))
}

func aggregateHasAnyBlock(aggregate *aggregateDoc, blockIDs []string) bool {
	want := make(map[string]struct{}, len(blockIDs))
	for _, id := range blockIDs {
		want[strings.TrimSpace(id)] = struct{}{}
	}
	for _, child := range aggregate.Content {
		if _, ok := want[aggregateBlockID(child)]; ok {
			return true
		}
	}
	return false
}

func setAggregateBlockID(node map[string]any, id string) {
	attrs, _ := node["attrs"].(map[string]any)
	if attrs == nil {
		attrs = map[string]any{}
		node["attrs"] = attrs
	}
	if strings.TrimSpace(id) == "" {
		delete(attrs, "blockId")
		return
	}
	attrs["blockId"] = strings.TrimSpace(id)
}

func aggregateBlockAt(raw json.RawMessage, index int) (string, string) {
	if index < 0 {
		return "", ""
	}
	var aggregate aggregateDoc
	if err := json.Unmarshal(raw, &aggregate); err != nil || index >= len(aggregate.Content) {
		return "", ""
	}
	block := aggregate.Content[index]
	return aggregateBlockID(block), asBlockString(block["type"])
}

func (s *DocsBlockService) logBlockActivity(ctx context.Context, doc *model.DocsDocument, actorID, action string, metadata map[string]interface{}) {
	if s.activity == nil || doc == nil {
		return
	}
	if err := s.activity.Log(ctx, doc.WorkspaceID, "doc", doc.ID, optionalActor(actorID), action, nil, nil, nil, metadata); err != nil {
		slog.WarnContext(ctx, "failed to log docs block activity", "error", err, "document_id", doc.ID, "action", action)
	}
}

func asBlockString(v any) string {
	s, _ := v.(string)
	return s
}
