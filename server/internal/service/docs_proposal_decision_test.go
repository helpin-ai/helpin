package service

import (
	"context"
	"errors"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/tiptap"
	"strings"
	"testing"
)

func TestProposalRowDecisions(t *testing.T) {
	for _, action := range []string{"accept", "reject"} {
		t.Run(action, func(t *testing.T) {
			ctx := context.Background()
			s, repo, br, _ := setupBlockProposalApplyTest(t)
			md := "| Key | Action |\n| --- | --- |\n| a | First |\n| b | Old |"
			if _, err := s.contentSvc.Save(ctx, "doc-1", tiptap.MarkdownToJSON(md), "user-1"); err != nil {
				t.Fatal(err)
			}
			blocks, err := br.ListByDocument(ctx, "doc-1", false)
			if err != nil {
				t.Fatal(err)
			}
			b := blocks[0]
			md = strings.Replace(md, "Old", "Updated", 1) + "\n| c | Added |"
			raw, err := commandProposalBlockContentFromMarkdown(b.Content, md)
			if err != nil {
				t.Fatal(err)
			}
			p, err := s.Create(ctx, "ws-1", model.CreateDocsChangeProposalRequest{Scope: "block", DocumentID: "doc-1", BlockID: &b.ID, Revision: b.Revision, Content: raw, ContentMarkdown: md, Summary: "Update table", CreatedBy: "agent-1"})
			if err != nil {
				t.Fatal(err)
			}
			decide := func() (*ProposalDecisionResult, error) {
				return s.Decide(ctx, "ws-1", "doc-1", p.ID, "user-1", ProposalDecision{Action: action, Kind: "replace", Before: []int{2}, After: []int{2}})
			}
			failNextProposalStatusUpdate(t, br.GetDB())
			if _, err = decide(); err == nil {
				t.Fatal("expected rollback")
			}
			assertProposalStatus(t, repo, p.ID, "pending")
			result, err := decide()
			if err != nil {
				t.Fatal(err)
			}
			if len(result.Remaining) != 1 {
				t.Fatal("missing continuation")
			}
			if _, err := decide(); !errors.Is(err, ErrDocsChangeProposalResolved) {
				t.Fatal(err)
			}
			saved, err := s.contentSvc.Get(ctx, "doc-1")
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(saved.ContentText, "Updated") != (action == "accept") || strings.Contains(saved.ContentText, "Added") {
				t.Fatal(saved.ContentText)
			}
			_, saved, err = s.Apply(ctx, "ws-1", "doc-1", result.Remaining[0].ID, "user-1")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(saved.ContentText, "Added") || strings.Contains(saved.ContentText, "Updated") != (action == "accept") {
				t.Fatal(saved.ContentText)
			}
		})
	}
}
func TestProposalPartialInsertOrder(t *testing.T) {
	ctx := context.Background()
	s, _, _, blocks := setupBlockProposalApplyTest(t)
	md := "Alpha\n\nBravo\n\nCharlie"
	p, err := s.Create(ctx, "ws-1", model.CreateDocsChangeProposalRequest{Scope: "insert_after", DocumentID: "doc-1", BlockID: &blocks[0].ID, Revision: blocks[0].Revision, Content: tiptap.MarkdownToJSON(md), ContentMarkdown: md, Summary: "Add steps", CreatedBy: "agent-1"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.Decide(ctx, "ws-1", "doc-1", p.ID, "user-1", ProposalDecision{Action: "accept", Kind: "add", Before: []int{0}, After: []int{1}})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Remaining) != 2 {
		t.Fatal("expected changes on both sides")
	}
	for _, q := range r.Remaining {
		if _, _, err = s.Apply(ctx, "ws-1", "doc-1", q.ID, "user-1"); err != nil {
			t.Fatal(err)
		}
	}
	saved, err := s.contentSvc.Get(ctx, "doc-1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(strings.Fields(saved.ContentText), " "), "Alpha Bravo Charlie") {
		t.Fatal(saved.ContentText)
	}
}

func TestProposalIndividualDocumentChanges(t *testing.T) {
	ctx := context.Background()
	s, _, _, _ := setupBlockProposalApplyTest(t)
	md := "First updated\n\nSecond updated"
	p, err := s.Create(ctx, "ws-1", model.CreateDocsChangeProposalRequest{Scope: "document", DocumentID: "doc-1", Content: tiptap.MarkdownToJSON(md), ContentMarkdown: md, Summary: "Update two paragraphs", CreatedBy: "agent-1"})
	if err != nil {
		t.Fatal(err)
	}
	decide := func(id, action string, i int) (*ProposalDecisionResult, error) {
		return s.Decide(ctx, "ws-1", "doc-1", id, "user-1", ProposalDecision{Action: action, Kind: "replace", Before: []int{i}, After: []int{i}})
	}
	if _, err = decide(p.ID, "accept", 9); !errors.Is(err, ErrProposalSelection) {
		t.Fatal(err)
	}
	r, err := decide(p.ID, "accept", 0)
	if err != nil || len(r.Remaining) != 1 {
		t.Fatalf("first decision: %v %v", r, err)
	}
	r, err = decide(r.Remaining[0].ID, "reject", 1)
	if err != nil || len(r.Remaining) != 0 {
		t.Fatalf("last decision: %v %v", r, err)
	}
	saved, err := s.contentSvc.Get(ctx, "doc-1")
	if err != nil || !strings.Contains(strings.Join(strings.Fields(saved.ContentText), " "), "First updated Second paragraph") {
		t.Fatal(saved, err)
	}
}

func TestProposalListChangePreservesOtherItems(t *testing.T) {
	base := tiptap.MarkdownToJSON("- First\n- Second")
	target := tiptap.MarkdownToJSON("- Added\n- First\n- Edited")
	merged, err := mergeDecision(base, target, ProposalDecision{Action: "accept", Kind: "replace", Before: []int{0, 1}, After: []int{0, 2}})
	if err != nil || strings.Contains(string(merged), "Added") || !strings.Contains(string(merged), "Edited") {
		t.Fatal(string(merged), err)
	}
}
