package service

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/tiptap"
	"gorm.io/gorm"
)

// Paths describe the indices in both immutable trees. For insertions/deletions,
// the absent side is the gap before that index. Never accept client-authored content.
type ProposalDecision struct {
	Action string `json:"action"`
	Kind   string `json:"kind"`
	Before []int  `json:"before"`
	After  []int  `json:"after"`
}
type ProposalDecisionResult struct {
	Proposal  *model.DocsChangeProposal   `json:"proposal"`
	Remaining []*model.DocsChangeProposal `json:"remaining"`
	Content   *model.DocsContent          `json:"content,omitempty"`
}

var ErrProposalSelection = errors.New("invalid proposal selection")

type reviewNode = map[string]any

func reviewChildren(n reviewNode) []any { v, _ := n["content"].([]any); return v }
func reviewChild(nodes []any, i int) reviewNode {
	if i < 0 || i >= len(nodes) {
		return nil
	}
	n, _ := nodes[i].(reviewNode)
	return n
}

// Copy one changed unit onto the opposite side. Accept advances the draft,
// reject removes the change from the pending target without touching the draft.
func mergeDecision(base, target json.RawMessage, d ProposalDecision) (json.RawMessage, error) {
	var a, b reviewNode
	if json.Unmarshal(base, &a) != nil || json.Unmarshal(target, &b) != nil || a == nil || b == nil {
		return nil, ErrProposalSelection
	}
	root := a
	if d.Action == "reject" {
		root = b
	}
	for depth, i := range d.Before {
		j := d.After[depth]
		if a == nil || b == nil || a["type"] != b["type"] {
			return nil, ErrProposalSelection
		}
		l, r := reviewChildren(a), reviewChildren(b)
		if i < 0 || j < 0 || i > len(l) || j > len(r) {
			return nil, ErrProposalSelection
		}
		x, y := reviewChild(l, i), reviewChild(r, j)
		if depth+1 < len(d.Before) {
			if a["type"] != "doc" {
				return nil, ErrProposalSelection
			}
			a, b = x, y
			continue
		}
		switch a["type"] {
		case "doc", "table", "bulletList", "orderedList", "taskList":
		default:
			return nil, ErrProposalSelection
		}
		if d.Kind == "add" {
			x = nil
		} else if d.Kind == "remove" {
			y = nil
		} else if d.Kind != "replace" {
			return nil, ErrProposalSelection
		}
		if d.Kind != "add" && x == nil || d.Kind != "remove" && y == nil {
			return nil, ErrProposalSelection
		}
		if d.Action == "accept" && a["type"] == "doc" && x != nil && y != nil {
			// Keep references and other pending proposals attached to the edited block.
			setAggregateBlockID(y, aggregateBlockID(x))
		}
		if d.Action == "reject" {
			a, l, i, x, y = b, r, j, y, x
		}
		end := i
		if x != nil {
			end++
		}
		if y == nil {
			l = slices.Delete(l, i, end)
		} else {
			l = slices.Replace(l, i, end, any(y))
		}
		if len(l) == 0 && a["type"] != "doc" {
			return nil, ErrProposalSelection
		}
		a["content"] = l
	}
	raw, err := json.Marshal(root)
	if err != nil {
		return nil, err
	}
	if root["type"] == "doc" {
		err = tiptap.ValidateDocument(raw)
	} else {
		err = tiptap.ValidateBlockNode(raw)
	}
	if err != nil {
		return nil, ErrProposalSelection
	}
	return raw, nil
}

func reviewMarkdown(raw json.RawMessage, block bool) string {
	if block {
		raw = json.RawMessage(`{"type":"doc","content":[` + string(raw) + `]}`)
	}
	return docsMarkdownFromTiptap(raw, "")
}

// Normalization assigns IDs to top-level blocks after a save. These are
// identity metadata, not content that needs another editorial decision.
func sameReviewContent(a, b json.RawMessage) bool {
	normalize := func(raw json.RawMessage) json.RawMessage {
		var root reviewNode
		if json.Unmarshal(raw, &root) != nil || root == nil {
			return raw
		}
		strip := func(n reviewNode) {
			attrs, _ := n["attrs"].(reviewNode)
			delete(attrs, "blockId")
			if len(attrs) == 0 {
				delete(n, "attrs")
			}
		}
		strip(root)
		if root["type"] == "doc" {
			for _, child := range reviewChildren(root) {
				if n, ok := child.(reviewNode); ok {
					strip(n)
				}
			}
		}
		value, _ := json.Marshal(root)
		return value
	}
	return string(normalize(a)) == string(normalize(b))
}

// Each decision consumes its immutable ID. A stale browser cannot apply the old
// proposal over a sibling's choice. Remaining changes receive fresh pending IDs
// in the same transaction, anchored to the actual normalized content.
func (s *DocsChangeProposalService) Decide(ctx context.Context, ws, doc, id, actor string, d ProposalDecision) (*ProposalDecisionResult, error) {
	if (d.Action != "accept" && d.Action != "reject") || len(d.Before) != len(d.After) || len(d.Before) < 1 || len(d.Before) > 2 {
		return nil, ErrProposalSelection
	}
	p, err := s.loadPending(ctx, ws, id)
	if err != nil {
		return nil, err
	}
	if p.DocumentID != doc {
		return nil, ErrDocsChangeProposalNotFound
	}
	accept := d.Action == "accept"
	block := p.Scope == "block"
	insert := p.Scope == "insert_after"
	base, target := p.BaseContent, p.Content
	var suffix json.RawMessage
	if block || insert {
		if p.BlockID == nil {
			return nil, ErrProposalSelection
		}
		b, e := s.blockSvc.Get(ctx, doc, *p.BlockID)
		if e != nil || (!insert && b.Revision != p.Revision) {
			return nil, ErrDocsStaleBlockRevision
		}
		base = b.Content
	} else if p.Scope != "document" || len(base) == 0 {
		return nil, ErrProposalSelection
	}
	if insert {
		var n reviewNode
		if json.Unmarshal(target, &n) != nil || len(d.After) != 1 || d.Before[0] != 0 || d.Kind != "add" {
			return nil, ErrProposalSelection
		}
		all := reviewChildren(n)
		k := d.After[0]
		if reviewChild(all, k) == nil {
			return nil, ErrProposalSelection
		}
		subset := func(nodes []any) json.RawMessage {
			if len(nodes) == 0 {
				return nil
			}
			raw, _ := json.Marshal(reviewNode{"type": "doc", "content": nodes})
			return raw
		}
		if accept {
			p.Content = subset(all[k : k+1])
			target = subset(all[:k])
			suffix = subset(all[k+1:])
		} else {
			target = subset(slices.Delete(all, k, k+1))
		}
	} else {
		merged, e := mergeDecision(base, target, d)
		if e != nil {
			return nil, e
		}
		if accept {
			p.Content = merged
		} else {
			target = merged
		}
	}
	if accept {
		p.ContentMarkdown = reviewMarkdown(p.Content, block)
	}
	result := &ProposalDecisionResult{Proposal: p, Remaining: []*model.DocsChangeProposal{}}
	finish := func(tx *gorm.DB) error {
		status := model.DocsChangeProposalStatusDiscarded
		if accept {
			status = model.DocsChangeProposalStatusApplied
		}
		if err := s.proposalRepo.ResolveTx(ctx, tx, ws, p.ID, status, actor); err != nil {
			return err
		}
		if accept {
			if err := tx.Model(&model.DocsChangeProposal{}).Where("id = ?", p.ID).Updates(map[string]any{"content": p.Content, "content_markdown": p.ContentMarkdown}).Error; err != nil {
				return err
			}
		}
		add := func(raw, original json.RawMessage, anchor *string, revision int) error {
			if len(raw) == 0 {
				return nil
			}
			q := *p
			q.ID = ""
			q.CreatedAt = time.Time{}
			q.UpdatedAt = time.Time{}
			q.Content = raw
			q.ContentMarkdown = reviewMarkdown(raw, block)
			q.BaseContent = original
			q.BaseMarkdown = reviewMarkdown(original, block || insert)
			q.BlockID = anchor
			q.Revision = revision
			if err := tx.Create(&q).Error; err != nil {
				return err
			}
			result.Remaining = append(result.Remaining, &q)
			return nil
		}
		if insert {
			if err := add(target, base, p.BlockID, p.Revision); err != nil {
				return err
			}
			if len(suffix) > 0 {
				var saved model.DocsContent
				if err := tx.Where("document_id = ?", doc).First(&saved).Error; err != nil {
					return err
				}
				var n reviewNode
				if err := json.Unmarshal(saved.Content, &n); err != nil {
					return err
				}
				for i := range reviewChildren(n) {
					anchor := aggregateBlockID(reviewChild(reviewChildren(n), i))
					if anchor != *p.BlockID {
						continue
					}
					next, _ := aggregateBlockAt(saved.Content, i+1)
					var b model.DocsBlock
					if err := tx.Where("id = ? AND document_id = ?", next, doc).First(&b).Error; err != nil {
						return err
					}
					return add(suffix, b.Content, &next, b.Revision)
				}
				return ErrDocsProposalAnchorRemoved
			}
			return nil
		}
		if accept {
			base = p.Content
		}
		if sameReviewContent(base, target) {
			return nil
		}
		revision := p.Revision
		if block {
			var b model.DocsBlock
			if err := tx.Where("id = ? AND document_id = ? AND deleted_at IS NULL", *p.BlockID, doc).First(&b).Error; err != nil {
				return err
			}
			if !accept && b.Revision != p.Revision {
				return ErrDocsStaleBlockRevision
			}
			base, revision = b.Content, b.Revision
		} else {
			var saved model.DocsContent
			if err := tx.Where("document_id = ?", doc).First(&saved).Error; err != nil {
				return err
			}
			if !accept && tiptap.DocumentVersion(saved.Content) != tiptap.DocumentVersion(base) {
				return ErrDocsContentConflict
			}
			base = saved.Content
		}
		return add(target, base, p.BlockID, revision)
	}
	if accept {
		result.Content, err = s.applyPending(ctx, p, actor, finish)
	} else {
		err = s.proposalRepo.Transaction(ctx, finish)
		if err == nil {
			p.Status = model.DocsChangeProposalStatusDiscarded
			p.ResolvedBy = &actor
			s.publishProposalEvent("updated", p, actor)
		}
	}
	if err != nil {
		return nil, err
	}
	for _, q := range result.Remaining {
		s.publishProposalEvent("created", q, actor)
	}
	return result, nil
}
