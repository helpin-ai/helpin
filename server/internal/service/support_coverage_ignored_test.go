package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

const ignoredRepeatAnswer = `{"decisions":[{"id":"c1","verdict":"same","confidence":0.97,"scope":"Custom quotes","reason":"Sales handles these requests.","change":"Route custom quotes to sales.","same_failure":true,"reason_applies":true}]}`

func ignoredFinding(t *testing.T, ws, thread string) model.SupportCoverageConversationAnalysis {
	t.Helper()
	result := CoverageConversationAnalysisResult{
		IsSupportQuery: true, ConversationType: "support_query", HasGap: true,
		GapKind: "policy", GapCategory: model.SupportCoverageGapCategoryPolicy,
		CanonicalTitle: "Custom pricing", CustomerNeed: "Can I get a custom quote?",
		AIFailure: "AI referred the customer to sales for a quote.", HumanResolution: "Sales prepared a quote.",
		RecommendedFixes: []CoverageRecommendedFix{{
			Type: model.SupportCoverageFixDefinePolicy, TargetType: "policy", TargetTitle: "Quote policy",
			Priority: model.SupportCoverageRecommendationPriorityPrimary, Rationale: "Sales prepares custom quotes.",
			SuggestedChange: "Route custom quote requests to sales.",
		}},
		Confidence: .96,
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	return model.SupportCoverageConversationAnalysis{
		ID: uuid.NewString(), WorkspaceID: ws, RunID: uuid.NewString(), ConversationID: thread,
		TranscriptHash: uuid.NewString(), AnalyzerVersion: coverageAnalyzerVersion,
		Status: model.SupportCoverageConversationAnalysisStatusAnalyzed, HasGap: true,
		GapKind: result.GapKind, GapCategory: result.GapCategory, PrimaryRecommendationType: result.RecommendedFixes[0].Type,
		CanonicalTitle: result.CanonicalTitle, CustomerNeed: result.CustomerNeed, AIFailure: result.AIFailure,
		HumanResolution: result.HumanResolution, Confidence: result.Confidence, RawOutput: raw,
	}
}

func recordIgnoredFinding(t *testing.T, s *SupportCoverageDailyAnalyzer, a model.SupportCoverageConversationAnalysis) *CoverageMaterializationResult {
	t.Helper()
	ctx := context.Background()
	if err := s.analysisRepo.RecordConversationAnalysis(ctx, &a); err != nil {
		t.Fatal(err)
	}
	result, err := s.materializePendingFindings(ctx, a.WorkspaceID)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func seedIgnoredImprovement(t *testing.T, db *gorm.DB, s *SupportCoverageDailyAnalyzer, a model.SupportCoverageConversationAnalysis, reason string) model.SupportCoverageGap {
	t.Helper()
	if result := recordIgnoredFinding(t, s, a); result.NewGapsCreated != 1 {
		t.Fatalf("first report: %+v", result)
	}
	var gap model.SupportCoverageGap
	if err := db.Where("workspace_id=? AND dedupe_key=?", a.WorkspaceID, "semantic:"+a.ID).Take(&gap).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.coverageRepo.MarkGapRejected(context.Background(), a.WorkspaceID, gap.ID, uuid.NewString(), &reason); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&gap).Error; err != nil {
		t.Fatal(err)
	}
	return gap
}

func newIgnoredAnalyzer(t *testing.T, db *gorm.DB, judge *scriptedImprovementJudge) *SupportCoverageDailyAnalyzer {
	t.Helper()
	return NewSupportCoverageDailyAnalyzer(judge, "", "").SetCoverageRepositories(repository.NewSupportCoverageRepository(db), repository.NewSupportCoverageAnalysisRepository(db))
}

func TestCoverageIgnoredRepeatsPreserveDecision(t *testing.T) {
	ctx := context.Background()
	db := setupCoverageFindingUpsertTestDB(t)
	judge := &scriptedImprovementJudge{answers: []string{ignoredRepeatAnswer, ignoredRepeatAnswer}}
	s := newIgnoredAnalyzer(t, db, judge).SetEmbeddingProvider(&fakeCoverageEmbeddingProvider{}, "")
	// SQLite orders timestamps as text. Use one offset for all three reports,
	// including the older report that arrives after the most recent one.
	now := time.Now().UTC().Truncate(time.Second)
	old := now.AddDate(-1, 0, 0)
	first := ignoredFinding(t, "workspace-a", "first")
	first.CreatedAt = old.Add(-time.Hour)
	reason := "Only sales approves custom quotes. Contact private@example.org"
	gap := seedIgnoredImprovement(t, db, s, first, reason)
	if err := db.Model(&gap).Update("closed_at", old).Error; err != nil {
		t.Fatal(err)
	}
	second := ignoredFinding(t, first.WorkspaceID, "second")
	second.CustomerNeed = "¿Puedo solicitar un presupuesto personalizado?"
	second.CreatedAt = now
	if got := recordIgnoredFinding(t, s, second); got.ExistingGapAttached != 1 || got.EvidenceInserted != 1 || got.NewGapsCreated != 0 {
		t.Fatalf("repeat: %+v", got)
	}
	if got, err := s.materializeAnalyses(ctx, first.WorkspaceID, []model.SupportCoverageConversationAnalysis{second}); err != nil || got.AlreadyMaterialized != 1 || got.EvidenceInserted != 0 {
		t.Fatalf("retry: %+v %v", got, err)
	}
	third := ignoredFinding(t, first.WorkspaceID, "third")
	third.CreatedAt = now.Add(-time.Hour)
	if got := recordIgnoredFinding(t, s, third); got.ExistingGapAttached != 1 {
		t.Fatalf("third: %+v", got)
	}
	if len(judge.requests) != 2 {
		t.Fatalf("model calls = %d, want one per new observation", len(judge.requests))
	}
	for _, req := range judge.requests {
		body := req.Messages[0].Content
		for _, secret := range []string{"private@example.org", gap.ID, first.WorkspaceID, first.ID} {
			if strings.Contains(body, secret) {
				t.Error("identity leaked into comparison")
			}
		}
		var q ignoredQuestion
		if err := json.Unmarshal([]byte(body), &q); err != nil {
			t.Fatal(err)
		}
		if len(q.Candidates) != 1 || q.Candidates[0].Issue.Request != first.CustomerNeed || q.Candidates[0].Issue.Failure != first.AIFailure || !strings.Contains(q.Candidates[0].Reason, "Only sales approves") || len(q.Source.Corrections) != 1 {
			t.Fatalf("comparison lost original failure, correction or decision: %+v", q)
		}
	}
	var stored model.SupportCoverageGap
	if err := db.First(&stored, "id = ?", gap.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !stored.LastSeenAt.Equal(second.CreatedAt) {
		t.Errorf("last seen = %v, want latest report at %v", stored.LastSeenAt, second.CreatedAt)
	}
	if stored.Status != model.SupportCoverageGapStatusRejected || stored.EvidenceCount != 3 || stored.ClosedAt == nil || !stored.ClosedAt.Equal(old) || stored.ClosedEvidenceCount == nil || *stored.ClosedEvidenceCount != 1 || derefString(stored.StatusChangedBy) != derefString(gap.StatusChangedBy) || derefString(stored.RejectionReason) != reason || stored.IssueResolved == nil || *stored.IssueResolved {
		t.Fatalf("ignored decision or evidence changed incorrectly: %+v", stored)
	}
	if err := s.coverageRepo.RestoreImprovement(ctx, first.WorkspaceID, "editor", gap.ID, model.SupportCoverageGapStatusRejected); err != nil {
		t.Fatal(err)
	}
	var restored model.SupportCoverageGap
	if err := db.First(&restored, "id = ?", gap.ID).Error; err != nil {
		t.Fatal(err)
	}
	if restored.Status != model.SupportCoverageGapStatusOpen || restored.EvidenceCount != 3 || restored.RejectionReason != nil {
		t.Fatalf("restored: %+v", restored)
	}
}

func TestCoverageIgnoredUncertainReportsStayActionable(t *testing.T) {
	for _, tc := range []struct{ name, answer string }{
		{"different failure", strings.Replace(ignoredRepeatAnswer, `"same_failure":true`, `"same_failure":false`, 1)},
		{"reason no longer applies", strings.Replace(ignoredRepeatAnswer, `"reason_applies":true`, `"reason_applies":false`, 1)},
		{"weak match", strings.Replace(ignoredRepeatAnswer, "0.97", "0.91", 1)},
		{"related", strings.Replace(ignoredRepeatAnswer, `"same"`, `"related"`, 1)},
		{"different", strings.Replace(ignoredRepeatAnswer, `"same"`, `"different"`, 1)},
		{"partial", strings.Replace(ignoredRepeatAnswer, `"same"`, `"partial"`, 1)},
		{"uncertain", strings.Replace(ignoredRepeatAnswer, `"same"`, `"uncertain"`, 1)},
		{"incomplete", strings.Replace(ignoredRepeatAnswer, `,"reason_applies":true`, "", 1)},
		{"wrong candidate", strings.Replace(ignoredRepeatAnswer, "c1", "c2", 1)},
		{"malformed", "invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupCoverageFindingUpsertTestDB(t)
			judge := &scriptedImprovementJudge{answers: []string{tc.answer, tc.answer}}
			s := newIgnoredAnalyzer(t, db, judge)
			gap := seedIgnoredImprovement(t, db, s, ignoredFinding(t, "ws", "first"), "Only sales can approve quotes")
			next := ignoredFinding(t, "ws", "second")
			next.AIFailure = "AI invented a discount before transferring to sales."
			if got := recordIgnoredFinding(t, s, next); got.NewGapsCreated != 1 || got.ExistingGapAttached != 0 {
				t.Fatalf("different problem silently ignored: %+v", got)
			}
			if len(judge.requests) == 0 || !strings.Contains(judge.requests[0].Messages[0].Content, next.AIFailure) {
				t.Fatal("the actual AI behavior was not compared")
			}
			var stored model.SupportCoverageGap
			if err := db.Where("workspace_id=? AND status=?", "ws", model.SupportCoverageGapStatusOpen).Take(&stored).Error; err != nil {
				t.Fatal(err)
			}
			if stored.ID == gap.ID || stored.EvidenceCount != 1 {
				t.Fatal("incorrect open improvement")
			}
		})
	}
}

func TestCoverageIgnoredDifferentCorrectionsStayVisible(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*model.SupportCoverageConversationAnalysis)
	}{
		{"workspace", func(a *model.SupportCoverageConversationAnalysis) { a.WorkspaceID = "another" }},
		{"different failure category", func(a *model.SupportCoverageConversationAnalysis) {
			a.GapCategory = model.SupportCoverageGapCategoryWorkflow
		}},
		{"different correction", func(a *model.SupportCoverageConversationAnalysis) {
			a.PrimaryRecommendationType = model.SupportCoverageFixImproveWorkflow
		}},
		{"changed target", func(a *model.SupportCoverageConversationAnalysis) {
			a.RawOutput = []byte(strings.Replace(string(a.RawOutput), `"target_id":""`, `"target_id":"other"`, 1))
		}},
		{"extra action", func(a *model.SupportCoverageConversationAnalysis) {
			a.RawOutput = []byte(strings.Replace(string(a.RawOutput), `"recommended_fixes":[`, `"recommended_fixes":[{"type":"add_action","target_type":"tool_action","suggested_change":"Repair handoff."},`, 1))
		}},
		{"missing evidence", func(a *model.SupportCoverageConversationAnalysis) { a.AIFailure = "" }},
		{"missing correction", func(a *model.SupportCoverageConversationAnalysis) { a.RawOutput = []byte("{}") }},
		{"different need without embeddings", func(a *model.SupportCoverageConversationAnalysis) { a.CustomerNeed = "Report a broken quote form" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupCoverageFindingUpsertTestDB(t)
			judge := &scriptedImprovementJudge{answers: []string{ignoredRepeatAnswer}}
			s := newIgnoredAnalyzer(t, db, judge)
			seedIgnoredImprovement(t, db, s, ignoredFinding(t, "ws", "first"), "")
			next := ignoredFinding(t, "ws", "second")
			tc.change(&next)
			if got := recordIgnoredFinding(t, s, next); got.NewGapsCreated != 1 || len(judge.requests) != 0 {
				t.Fatalf("incompatible problem reached a comparison: %+v calls=%d", got, len(judge.requests))
			}
		})
	}
}

func TestCoverageIgnoredReassessmentChecksChangedFailure(t *testing.T) {
	db := setupCoverageFindingUpsertTestDB(t)
	judge := &scriptedImprovementJudge{failure: errors.New("offline")}
	s := newIgnoredAnalyzer(t, db, judge)
	first := ignoredFinding(t, "ws", "first")
	gap := seedIgnoredImprovement(t, db, s, first, "Quotes need approval")
	if got := recordIgnoredFinding(t, s, ignoredFinding(t, "ws", "other")); got.NewGapsCreated != 1 || len(judge.requests) == 0 {
		t.Fatalf("unavailable judge: %+v", got)
	}
	first.AIFailure = "AI promised the wrong price."
	first.RunID = uuid.NewString()
	first.GapID = nil
	if err := s.analysisRepo.RefreshConversationAnalysis(context.Background(), &first); err != nil {
		t.Fatal(err)
	}
	result, err := s.materializePendingFindings(context.Background(), first.WorkspaceID)
	if err != nil || result.NewGapsCreated != 1 {
		t.Fatalf("reassessment: %+v %v", result, err)
	}
	var updated model.SupportCoverageConversationAnalysis
	if err := db.First(&updated, "id=?", first.ID).Error; err != nil {
		t.Fatal(err)
	}
	if updated.GapID == nil || *updated.GapID == gap.ID {
		t.Fatal("changed finding inherited the old ignore decision")
	}
}

func TestCoverageIgnoredSameThreadRequiresConfirmation(t *testing.T) {
	db := setupCoverageFindingUpsertTestDB(t)
	judge := &scriptedImprovementJudge{answers: []string{
		ignoredRepeatAnswer, strings.Replace(ignoredRepeatAnswer, `"same_failure":true`, `"same_failure":false`, 1),
	}}
	s := newIgnoredAnalyzer(t, db, judge)
	gap := seedIgnoredImprovement(t, db, s, ignoredFinding(t, "ws", "thread"), "")
	if got := recordIgnoredFinding(t, s, ignoredFinding(t, "ws", "thread")); got.AlreadyMaterialized != 1 || got.EvidenceInserted != 0 {
		t.Fatalf("counted the conversation twice: %+v", got)
	}
	next := ignoredFinding(t, "ws", "thread")
	next.AIFailure = "The handoff failed."
	if got := recordIgnoredFinding(t, s, next); got.NewGapsCreated != 1 || len(judge.requests) != 2 {
		t.Fatalf("changed issue in same thread: %+v calls=%d", got, len(judge.requests))
	}
	if err := db.First(&gap).Error; err != nil || gap.EvidenceCount != 1 || gap.Status != model.SupportCoverageGapStatusRejected {
		t.Fatalf("original ignored report changed: %v count=%d status=%s", err, gap.EvidenceCount, gap.Status)
	}
}

func TestCoverageIgnoredCompetingMatchesStayVisible(t *testing.T) {
	db := setupCoverageFindingUpsertTestDB(t)
	s := NewSupportCoverageDailyAnalyzer(nil, "", "").SetCoverageRepositories(
		repository.NewSupportCoverageRepository(db), repository.NewSupportCoverageAnalysisRepository(db))
	seedIgnoredImprovement(t, db, s, ignoredFinding(t, "ws", "first"), "Sales decides")
	seedIgnoredImprovement(t, db, s, ignoredFinding(t, "ws", "second"), "Requires approval")
	another := strings.Replace(ignoredRepeatAnswer, "c1", "c2", 1)
	both := strings.TrimSuffix(ignoredRepeatAnswer, "]}") + "," + strings.TrimPrefix(another, `{"decisions":[`)
	judge := &scriptedImprovementJudge{answers: []string{both}}
	got := recordIgnoredFinding(t, newIgnoredAnalyzer(t, db, judge), ignoredFinding(t, "ws", "third"))
	if got.NewGapsCreated != 1 || len(judge.requests) != 1 {
		t.Fatalf("expected a single comparison and a new visible issue: %+v calls=%d", got, len(judge.requests))
	}
}

func TestCoverageIgnoredStaleDecisionCannotHideNewReport(t *testing.T) {
	db := setupCoverageFindingUpsertTestDB(t)
	s := newIgnoredAnalyzer(t, db, &scriptedImprovementJudge{})
	gap := seedIgnoredImprovement(t, db, s, ignoredFinding(t, "ws", "first"), "Sales decides")
	ctx := context.Background()
	next := ignoredFinding(t, "ws", "second")
	if err := s.analysisRepo.RecordConversationAnalysis(ctx, &next); err != nil {
		t.Fatal(err)
	}
	evidence, err := materializedEvidence("ws", coverageMaterializedFinding{Analysis: next}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	version, err := s.coverageRepo.ObservationVersion(ctx, "ws")
	if err != nil {
		t.Fatal(err)
	}
	write := repository.CoverageObservationWrite{
		Version: version, Analysis: next, Evidence: *evidence, Target: gap, Fingerprint: "new report", IssueKey: "primary",
	}
	if _, err := s.coverageRepo.LinkObservation(ctx, write); !errors.Is(err, repository.ErrCoverageCandidatesChanged) {
		t.Fatalf("allowed an unconfirmed match: %v", err)
	}
	write.IgnoredMatch = true
	if err := s.coverageRepo.RestoreImprovement(ctx, "ws", "editor", gap.ID, gap.Status); err != nil {
		t.Fatal(err)
	}
	if _, err := s.coverageRepo.LinkObservation(ctx, write); !errors.Is(err, repository.ErrCoverageCandidatesChanged) {
		t.Fatalf("accepted stale decision after restore: %v", err)
	}
	if current, err := s.coverageRepo.ObservationVersion(ctx, "ws"); err != nil || current != version {
		t.Fatalf("stale comparison wrote evidence: revision=%d err=%v", current, err)
	}
}
