package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestCoverageCustomerOutcomes(t *testing.T) {
	makeFinding := func(goal string) model.SupportCoverageConversationAnalysis {
		fix := CoverageRecommendedFix{Type: "add_data", TargetType: "data_source", SuggestedChange: "Retrieve account and transaction details", Priority: "primary"}
		raw, _ := json.Marshal(CoverageConversationAnalysisResult{CustomerGoal: goal, RecommendedFixes: []CoverageRecommendedFix{fix}})
		return model.SupportCoverageConversationAnalysis{ConversationID: "c", TranscriptHash: "same", CanonicalTitle: "Check transaction details", CustomerNeed: "Check an unexpected renewal charge", AIFailure: "Could not see payment history", GapKind: "data", GapCategory: "context", PrimaryRecommendationType: fix.Type, RawOutput: raw}
	}
	original := makeFinding("verify")
	for _, causes := range [][2]string{{"action", "action_failed"}, {"context", "incorrect_data"}, {"knowledge", "evaluation"}} {
		a, b := original, original
		a.GapCategory, b.GapCategory = causes[0], causes[1]
		if compatibleOpenCoverageFixes(a, b) || compatibleCoverageFixes(a, b) || samePrimaryExchange(a, b) {
			t.Errorf("different causes merged %v", causes)
		}
	}
	for _, goal := range []string{"refund", "cancel", "change"} {
		other := makeFinding(goal)
		if compatibleOpenCoverageFixes(original, other) || compatibleCoverageFixes(original, other) || samePrimaryExchange(original, other) {
			t.Errorf("different goal %s collapsed into verification", goal)
		}
	}
	for _, goal := range []string{"verify", "", "other"} {
		other := makeFinding(goal)
		if !compatibleOpenCoverageFixes(original, other) || !samePrimaryExchange(original, other) {
			t.Errorf("same outcome blocked for %s", goal)
		}
	}
	if !strings.Contains(coverageFixDescription(original), "verify") {
		t.Error("missing outcome in judge input")
	}
	for _, change := range []func(*model.SupportCoverageConversationAnalysis){
		func(a *model.SupportCoverageConversationAnalysis) { a.ConversationID = "another" },
		func(a *model.SupportCoverageConversationAnalysis) { a.TranscriptHash = "reopened" },
		func(a *model.SupportCoverageConversationAnalysis) { a.TranscriptHash = "" },
		func(a *model.SupportCoverageConversationAnalysis) { a.CustomerNeed = "Cancel all upcoming renewals" },
		func(a *model.SupportCoverageConversationAnalysis) { a.GapCategory = "bug" },
	} {
		a := original
		change(&a)
		if samePrimaryExchange(a, original) {
			t.Errorf("distinct primary exchange matched %+v", a)
		}
	}
}

func TestCoverageVerifiedArticleReachesQueue(t *testing.T) {
	const title = "Delivery failure notifications"
	for _, tc := range []struct {
		name, id, want string
		refine         bool
	}{
		{"validate existing target", "public", "public", false},
		{"refined selection", "public", "public", true},
		{"unpublished document", "unpublished", "", true},
		{"different workspace", "foreign", "", false},
		{"earlier subject", "layout", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupCoverageFindingUpsertTestDB(t)
			ctx := context.Background()
			seedMaterializerDocsSpace(t, db, "help", "ws-1")
			seedMaterializerDocsSpace(t, db, "other", "ws-2")
			for _, doc := range []struct{ id, ws, space, title string }{
				{"public", "ws-1", "help", title},
				{"layout", "ws-1", "help", "Import contact columns"},
				{"unpublished", "ws-1", "help", title},
				{"foreign", "ws-2", "other", title},
			} {
				if err := db.Exec("INSERT INTO docs_documents(id,workspace_id,space_id,title,status) VALUES (?,?,?,?,'published')", doc.id, doc.ws, doc.space, doc.title).Error; err != nil {
					t.Fatal(err)
				}
				if doc.id != "unpublished" {
					if err := db.Exec("INSERT INTO docs_helpcenter_articles(document_id,public_published_at) VALUES (?,CURRENT_TIMESTAMP)", doc.id).Error; err != nil {
						t.Fatal(err)
					}
				}
				if err := db.Create(&model.DocsChunk{ID: "chunk-" + doc.id, WorkspaceID: doc.ws, SpaceID: doc.space, DocumentID: doc.id, Title: doc.title, Content: doc.title, UpdatedAt: time.Now()}).Error; err != nil {
					t.Fatal(err)
				}
			}
			fix := CoverageRecommendedFix{Type: "update_article", TargetID: tc.id, TargetType: "docs", Priority: "primary", SuggestedChange: "Explain where to enable alerts", Rationale: "The setting is missing."}
			response, _ := json.Marshal(CoverageFixBundleDecision{RecommendedFixes: []CoverageRecommendedFix{fix}, Confidence: 0.91})
			provider := &fakeCoverageEnrichmentLLM{resp: string(response)}
			store := repository.NewSupportCoverageAnalysisRepository(db)
			a := NewSupportCoverageDailyAnalyzer(provider, "", "").SetCoverageRepositories(repository.NewSupportCoverageRepository(db), store).
				SetKnowledgeMatcher(NewCoverageKnowledgeMatcher(repository.NewDocsChunkRepository(db), nil, nil, ""), repository.NewDocsSpaceRepository(db), nil)
			input := CoverageConversationAnalysisInput{WorkspaceID: "ws-1", ConversationID: "c", TranscriptHash: "hash"}
			result := CoverageConversationAnalysisResult{IsSupportQuery: true, ConversationType: "support_query", HasGap: true, GapKind: "content", GapCategory: "knowledge", CanonicalTitle: title, CustomerNeed: "Import contact columns and receive failure notifications", AIFailure: "Answered the import question only", ShouldRunRetrieval: tc.refine, RecommendedFixes: []CoverageRecommendedFix{fix}, Confidence: 0.91}
			analysis, err := a.buildCoverageAnalysis(ctx, "run", input, &result, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if (tc.refine && provider.calls != 1) || (!tc.refine && provider.calls != 0) {
				t.Fatalf("unexpected refinement calls %d", provider.calls)
			}
			if got := derefString(coverageAnalysisTargetDocumentID(*analysis)); got != tc.want {
				t.Fatalf("got target %q want %q", got, tc.want)
			}
			analysis.ID = "id"
			if err := store.RecordConversationAnalysis(ctx, analysis); err != nil {
				t.Fatal(err)
			}
			if _, err := a.materializePendingFindings(ctx, "ws-1"); err != nil {
				t.Fatal(err)
			}
			var gap model.SupportCoverageGap
			if err := db.First(&gap).Error; err != nil {
				t.Fatal(err)
			}
			if got := derefString(gap.NearestContentDocumentID); got != tc.want {
				t.Fatalf("linked %q want %q", got, tc.want)
			}
		})
	}
}

func TestCoverageArticleGrounding(t *testing.T) {
	wrong := CoverageKnowledgeCandidate{DocumentID: "layout", TargetType: "docs", Title: "Import file layout", Excerpt: "Supported columns and file size for importing contacts", CombinedScore: 0.034}
	right := CoverageKnowledgeCandidate{DocumentID: "notifications", TargetType: "docs", Title: "Delivery failure notifications", Excerpt: "Manage email notifications when delivery fails", CombinedScore: 0.018}
	weak := right
	weak.CombinedScore = 0.005
	duplicate := right
	duplicate.DocumentID = "other"
	for _, tc := range []struct {
		name, kind, id, title, want string
		docs                        []CoverageKnowledgeCandidate
	}{
		{"second result", "update_article", right.DocumentID, "guessed title", right.DocumentID, []CoverageKnowledgeCandidate{wrong, right}},
		{"exact title", "update_article", "", right.Title, right.DocumentID, []CoverageKnowledgeCandidate{wrong, right}},
		{"earlier question", "update_article", wrong.DocumentID, wrong.Title, "", []CoverageKnowledgeCandidate{wrong, right}},
		{"invented id", "update_article", "not-in-results", right.Title, "", []CoverageKnowledgeCandidate{right}},
		{"ambiguous title", "update_article", "", right.Title, "", []CoverageKnowledgeCandidate{right, duplicate}},
		{"below threshold", "update_article", right.DocumentID, right.Title, "", []CoverageKnowledgeCandidate{weak}},
		{"new content", "create_article", right.DocumentID, "New article", "", []CoverageKnowledgeCandidate{right}},
		{"different surface", "improve_workflow", "", "", "", []CoverageKnowledgeCandidate{right}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := CoverageConversationAnalysisResult{CanonicalTitle: "Email notifications for delivery failures", CustomerNeed: "Import file layout and email alerts", AIFailure: "AI answered the layout question but omitted failure notifications", RecommendedFixes: []CoverageRecommendedFix{{Type: tc.kind, TargetID: tc.id, TargetTitle: tc.title, TargetType: coverageFixTargetTypes[tc.kind], Priority: "primary"}}}
			groundCoverageArticles(&result, tc.docs)
			f := result.RecommendedFixes[0]
			if f.TargetID != tc.want || (tc.want != "" && f.TargetTitle != right.Title) || (tc.want == "" && tc.kind == "update_article" && f.TargetTitle != "") {
				t.Fatalf("unverified recommendation %+v", f)
			}
			raw, _ := json.Marshal(result)
			a := model.SupportCoverageConversationAnalysis{RawOutput: raw, CanonicalTitle: result.CanonicalTitle, CustomerNeed: result.CustomerNeed, GapKind: "content", PrimaryRecommendationType: f.Type}
			got := coverageKnowledgeMatch(a, tc.docs, time.Now())
			if derefString(got.document) != tc.want || (tc.want == "" && got.title != "") {
				t.Fatalf("unverified link %+v", got)
			}
		})
	}
}
