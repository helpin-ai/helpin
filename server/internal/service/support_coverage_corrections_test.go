package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/tiptap"
)

func TestCoverageDraftReplacesOnlyTheReviewedParagraph(t *testing.T) {
	svc, content, db := coverageDraftReviewFixture(t)
	ctx := context.Background()
	if err := db.Exec("UPDATE support_coverage_gaps SET v1_gap_type = 'outdated_or_conflicting_article'").Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.ApplySuggestion(ctx, "ws", "proposal", "user"); !errors.Is(err, ErrCoverageDraftReview) {
		t.Fatalf("outdated guidance was appended: %v", err)
	}
	if _, err := content.Save(ctx, "doc", tiptap.MarkdownToJSON("Keep this.\n\n14 days.\n\n14 days."), "user"); err != nil {
		t.Fatal(err)
	}
	blocks := repository.NewDocsBlockRepository(db)
	before, err := blocks.ListByDocument(ctx, "doc", false)
	if err != nil || len(before) != 3 {
		t.Fatalf("expected three paragraphs: %v, %d", err, len(before))
	}
	review := CoverageSuggestionReview{Route: "replace_block", TargetDocumentID: "doc", BlockID: before[1].ID, Revision: before[1].Revision, Content: tiptap.MarkdownToJSON("30 days.")}
	if err := svc.ApplyReviewedSuggestion(ctx, "ws", "proposal", "user", review); err != nil {
		t.Fatal(err)
	}
	after, err := blocks.ListByDocument(ctx, "doc", false)
	if err != nil || len(after) != 3 {
		t.Fatalf("expected same number of paragraphs: %v, %d", err, len(after))
	}
	for i, b := range after {
		if b.ID != before[i].ID || (i != 1 && (b.Revision != before[i].Revision || string(b.Content) != string(before[i].Content))) {
			t.Fatalf("changed another paragraph or its identity at %d", i)
		}
	}
	current, err := content.Get(ctx, "doc")
	if err != nil {
		t.Fatal(err)
	}
	rendered := tiptap.RichTextToMarkdown(string(current.Content))
	if strings.Count(rendered, "30 days.") != 1 || strings.Count(rendered, "14 days.") != 1 || strings.Index(rendered, "30 days.") > strings.Index(rendered, "14 days.") {
		t.Fatalf("wrong passage replaced: %s", rendered)
	}
	var saved model.SupportGapSuggestion
	if err := db.Where("id = 'proposal'").Take(&saved).Error; err != nil || saved.Status != "applied" || saved.SuggestionType != "replace_block" || derefString(saved.ResultDocumentID) != "doc" {
		t.Fatalf("correction receipt: %+v %v", saved, err)
	}
	var count int64
	if err := db.Table("support_coverage_gaps").Where("status='open'").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("saving a correction closed the improvement: %v", err)
	}
	if err := svc.ApplyReviewedSuggestion(ctx, "ws", "proposal", "user", review); !errors.Is(err, ErrCoverageDraftReview) {
		t.Fatalf("replayed correction: %v", err)
	}
}

func TestCoverageDraftCorrectionRejectsUnsafeTargets(t *testing.T) {
	for _, tc := range []string{"newer revision", "other document", "no selection", "multiple paragraphs", "same wording", "receipt failure", "conflicting route"} {
		t.Run(tc, func(t *testing.T) {
			ctx := context.Background()
			svc, content, db := coverageDraftReviewFixture(t)
			blocks, err := repository.NewDocsBlockRepository(db).ListByDocument(ctx, "doc", false)
			if err != nil || len(blocks) != 1 {
				t.Fatal(err)
			}
			review := CoverageSuggestionReview{Route: "replace_block", TargetDocumentID: "doc", BlockID: blocks[0].ID, Revision: blocks[0].Revision, Content: tiptap.MarkdownToJSON("Corrected wording.")}
			switch tc {
			case "newer revision":
				_, _, editor := newDocsBlockServiceTestServices(db)
				if _, err := editor.Patch(ctx, "doc", review.BlockID, review.Revision, []byte(`{"type":"paragraph","content":[{"type":"text","text":"A teammate edited this."}]}`), "other"); err != nil {
					t.Fatal(err)
				}
			case "other document":
				insertDocsBlockServiceTestDocument(t, db, "other", "ws", false)
				review.TargetDocumentID = "other"
			case "no selection":
				review.BlockID = ""
			case "multiple paragraphs":
				review.Content = tiptap.MarkdownToJSON("One.\n\nTwo.")
			case "same wording":
				review.Content = tiptap.MarkdownToJSON("Existing guidance.")
			case "receipt failure":
				if err := db.Exec(`CREATE TRIGGER fail_link BEFORE INSERT ON support_coverage_gap_articles BEGIN SELECT RAISE(ABORT, 'fixture failure'); END`).Error; err != nil {
					t.Fatal(err)
				}
			case "conflicting route":
				review.Route = "update_article"
			}
			before, err := content.Get(ctx, "doc")
			if err != nil {
				t.Fatal(err)
			}
			err = svc.ApplyReviewedSuggestion(ctx, "ws", "proposal", "user", review)
			if err == nil || (tc != "receipt failure" && !errors.Is(err, ErrCoverageDraftReview)) {
				t.Fatalf("expected rejected edit: %v", err)
			}
			after, err := content.Get(ctx, "doc")
			if err != nil || string(after.Content) != string(before.Content) {
				t.Fatalf("damaged existing content: %v", err)
			}
			var count int64
			if err := db.Table("support_gap_suggestions").Where("status='draft'").Count(&count).Error; err != nil || count != 1 {
				t.Fatal("failed correction consumed the proposal")
			}
		})
	}
}
