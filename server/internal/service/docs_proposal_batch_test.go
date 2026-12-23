package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestProposalBatch(t *testing.T) {
	for _, test := range []string{"accept", "reject", "stale", "overlap", "already handled", "missing", "duplicate", "insert and delete", "rollback", "new arrival"} {
		t.Run(test, func(t *testing.T) {
			ctx := context.Background()
			s, repo, br, blocks := setupBlockProposalApplyTest(t)
			ids := []string{}
			for i, b := range blocks {
				if i == 1 && test == "overlap" {
					b = blocks[0]
				}
				req := model.CreateDocsChangeProposalRequest{Scope: "block", DocumentID: "doc-1", BlockID: &b.ID, Revision: b.Revision, Summary: "Edit paragraph", ContentMarkdown: "Revised", CreatedBy: "agent-1", Content: json.RawMessage(`{"type":"paragraph","content":[{"type":"text","text":"Revised"}]}`)}
				if test == "insert and delete" {
					req.Scope = "delete_block"
					if i == 0 {
						req.Scope = "insert_after"
						req.Content = json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Added"}]}]}`)
					}
				}
				p, err := s.Create(ctx, "ws-1", req)
				if err != nil {
					t.Fatal(err)
				}
				ids = append(ids, p.ID)
			}
			in := ProposalBatch{Action: "accept", IDs: []string{ids[1], ids[0]}}
			want := []string{"First paragraph", "Second paragraph"}
			status := "pending"
			switch test {
			case "accept":
				want = []string{"Revised", "Revised"}
				status = "applied"
			case "insert and delete":
				want = []string{"First paragraph", "Added"}
				status = "applied"
			case "reject":
				in.Action = "reject"
				status = "discarded"
			case "new arrival":
				added, err := s.Create(ctx, "ws-1", model.CreateDocsChangeProposalRequest{Scope: "delete_block", DocumentID: "doc-1", BlockID: &blocks[1].ID, Revision: blocks[1].Revision, Summary: "Later suggestion", CreatedBy: "agent-1"})
				if err != nil {
					t.Fatal(err)
				}
				in.Action = "reject"
				status = "discarded"
				t.Cleanup(func() {
					newer, err := repo.GetByID(ctx, "ws-1", added.ID)
					if err != nil || newer.Status != "pending" {
						t.Fatal("unreviewed suggestion was affected")
					}
				})
			case "missing":
				in.IDs[0] = "unrelated"
			case "duplicate":
				in.IDs[0] = ids[0]
			case "stale":
				_, err := s.blockSvc.Patch(ctx, "doc-1", blocks[1].ID, blocks[1].Revision, json.RawMessage(`{"type":"paragraph","content":[{"type":"text","text":"Newer"}]}`), "editor")
				if err != nil {
					t.Fatal(err)
				}
				want[1] = "Newer"
			case "already handled":
				if _, err := s.Discard(ctx, "ws-1", "doc-1", ids[1], "other"); err != nil {
					t.Fatal(err)
				}
			case "rollback":
				if err := repo.Transaction(ctx, func(tx *gorm.DB) error {
					return tx.Exec("CREATE TRIGGER stop_review BEFORE UPDATE ON docs_change_proposals WHEN OLD.id = (SELECT max(id) FROM docs_change_proposals) BEGIN SELECT RAISE(ABORT, 'concurrent decision'); END").Error
				}); err != nil {
					t.Fatal(err)
				}
			}
			result, err := s.ResolveBatch(ctx, "ws-1", "doc-1", "editor", in)
			if (err == nil) != (status != "pending") {
				t.Fatalf("unexpected result: %v, %v", result, err)
			}
			if test == "stale" && !errors.Is(err, ErrDocsStaleBlockRevision) {
				t.Fatal(err)
			}
			if err == nil && (result.Content != nil) != (status == "applied") {
				t.Fatal("unexpected saved content")
			}
			after, err := br.ListByDocument(ctx, "doc-1", false)
			if err != nil {
				t.Fatal(err)
			}
			assertBlockTexts(t, after, want)
			for i, id := range ids {
				p, err := repo.GetByID(ctx, "ws-1", id)
				if i == 1 && test == "already handled" {
					status = "discarded"
				}
				if err != nil || p.Status != status {
					t.Fatalf("proposal %v status, expected %s, got %v, %v", i, status, p, err)
				}
			}
		})
	}
}
