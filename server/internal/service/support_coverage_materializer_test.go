package service

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/llm"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"gorm.io/gorm"
)

type fakeCoverageEmbeddingProvider struct {
	vectors [][]float32
}

// Pad compact test coordinates to the real database dimensions without
// changing their cosine similarity. Preserve a missing provider result.
func coverageTestVector(values ...float32) []float32 {
	if len(values) == 0 {
		return nil
	}
	vector := make([]float32, coverageEmbeddingDimensions)
	copy(vector, values)
	return vector
}

func (f *fakeCoverageEmbeddingProvider) CreateEmbeddings(ctx context.Context, req llm.EmbeddingRequest) (*llm.EmbeddingResponse, error) {
	vectors := make([][]float32, 0, len(req.Inputs))
	for idx := range req.Inputs {
		if idx < len(f.vectors) {
			vectors = append(vectors, coverageTestVector(f.vectors[idx]...))
			continue
		}
		vectors = append(vectors, coverageTestVector(1))
	}
	return &llm.EmbeddingResponse{Vectors: vectors}, nil
}

func TestCoverageMaterializerClustersSameRunFindingsIntoOneGap(t *testing.T) {
	db := setupCoverageFindingUpsertTestDB(t)
	analysisRepo := repository.NewSupportCoverageAnalysisRepository(db)
	coverageRepo := repository.NewSupportCoverageRepository(db)
	analyzer := NewSupportCoverageDailyAnalyzer(&needMatchLLM{match: true}, "", "").
		SetCoverageRepositories(coverageRepo, analysisRepo).
		SetEmbeddingProvider(&fakeCoverageEmbeddingProvider{vectors: [][]float32{{1, 0, 0}, {0.99, 0.01, 0}}}, "")
	ctx := context.Background()
	now := time.Now()

	seedMaterializerAnalysis(t, analysisRepo, "analysis-1", "run-1", "conversation-1", "Customers need reset emails that arrive.", "Password reset email delivery", now)
	seedMaterializerAnalysis(t, analysisRepo, "analysis-2", "run-1", "conversation-2", "Customers need reset emails that arrive.", "Reset emails are not delivered", now.Add(time.Minute))

	result, err := analyzer.materializePendingFindings(ctx, "ws-1")
	if err != nil {
		t.Fatalf("materializePendingFindings: %v", err)
	}
	if result.NewGapsCreated != 1 {
		t.Fatalf("NewGapsCreated=%d, want 1", result.NewGapsCreated)
	}
	if result.EvidenceInserted != 2 {
		t.Fatalf("EvidenceInserted=%d, want 2", result.EvidenceInserted)
	}

	var gaps []model.SupportCoverageGap
	if err := db.Find(&gaps).Error; err != nil {
		t.Fatalf("list gaps: %v", err)
	}
	if len(gaps) != 1 {
		t.Fatalf("gaps=%d, want 1", len(gaps))
	}
	if gaps[0].EvidenceCount != 2 {
		t.Fatalf("EvidenceCount=%d, want 2", gaps[0].EvidenceCount)
	}
	var analyses []model.SupportCoverageConversationAnalysis
	if err := db.Order("id ASC").Find(&analyses).Error; err != nil {
		t.Fatalf("list analyses: %v", err)
	}
	for _, analysis := range analyses {
		if analysis.GapID == nil || *analysis.GapID != gaps[0].ID {
			t.Fatalf("analysis %s gap_id=%v, want %s", analysis.ID, analysis.GapID, gaps[0].ID)
		}
	}
}

func TestCoverageMaterializerRetryDoesNotDuplicateEvidenceOrCount(t *testing.T) {
	db := setupCoverageFindingUpsertTestDB(t)
	analysisRepo := repository.NewSupportCoverageAnalysisRepository(db)
	coverageRepo := repository.NewSupportCoverageRepository(db)
	analyzer := NewSupportCoverageDailyAnalyzer(nil, "", "").
		SetCoverageRepositories(coverageRepo, analysisRepo).
		SetEmbeddingProvider(&fakeCoverageEmbeddingProvider{vectors: [][]float32{{1, 0, 0}}}, "")
	ctx := context.Background()
	now := time.Now()

	seedMaterializerAnalysis(t, analysisRepo, "analysis-1", "run-1", "conversation-1", "Customers need refund exception rules.", "Refund exception criteria", now)
	if _, err := analyzer.materializePendingFindings(ctx, "ws-1"); err != nil {
		t.Fatalf("first materializePendingFindings: %v", err)
	}
	if _, err := analyzer.materializePendingFindings(ctx, "ws-1"); err != nil {
		t.Fatalf("second materializePendingFindings: %v", err)
	}

	var gap model.SupportCoverageGap
	if err := db.First(&gap).Error; err != nil {
		t.Fatalf("load gap: %v", err)
	}
	if gap.EvidenceCount != 1 {
		t.Fatalf("EvidenceCount=%d, want 1", gap.EvidenceCount)
	}
	var evidenceCount int64
	if err := db.Model(&model.SupportGapEvidence{}).Count(&evidenceCount).Error; err != nil {
		t.Fatalf("count evidence: %v", err)
	}
	if evidenceCount != 1 {
		t.Fatalf("evidence rows=%d, want 1", evidenceCount)
	}
}

func TestCoverageMaterializerAttachesHighConfidenceFindingToExistingGap(t *testing.T) {
	db := setupCoverageFindingUpsertTestDB(t)
	analysisRepo := repository.NewSupportCoverageAnalysisRepository(db)
	coverageRepo := repository.NewSupportCoverageRepository(db)
	analyzer := NewSupportCoverageDailyAnalyzer(&needMatchLLM{match: true}, "", "").
		SetCoverageRepositories(coverageRepo, analysisRepo).
		SetEmbeddingProvider(&fakeCoverageEmbeddingProvider{vectors: [][]float32{{1, 0, 0}}}, "")
	ctx := context.Background()
	now := time.Now()

	existing, _, err := coverageRepo.UpsertOpenGapByDedupeKeyNoBump(ctx, &model.SupportCoverageGap{
		ID:                  "gap-existing",
		WorkspaceID:         "ws-1",
		DedupeKey:           "semantic:existing",
		Title:               "Refund exception criteria",
		Status:              model.SupportCoverageGapStatusOpen,
		GapKind:             "content",
		GapCategory:         model.SupportCoverageGapCategoryKnowledge,
		FirstSeenAt:         now.Add(-time.Hour),
		LastSeenAt:          now.Add(-time.Hour),
		Embedding:           coverageVectorLiteral(coverageTestVector(1)),
		EmbeddingProvider:   coverageEmbeddingProviderName,
		EmbeddingModel:      coverageDefaultEmbeddingModel,
		EmbeddingVersion:    coverageGapEmbeddingVersion,
		EmbeddingDimensions: coverageEmbeddingDimensions,
		EmbeddingTextHash:   "existing-hash",
		EmbeddingUpdatedAt:  &now,
	})
	if err != nil {
		t.Fatalf("seed existing gap: %v", err)
	}
	seedMaterializerAnalysis(t, analysisRepo, "analysis-1", "run-1", "conversation-1", "Customers need refund exception criteria.", "Refund exception criteria", now)

	result, err := analyzer.materializePendingFindings(ctx, "ws-1")
	if err != nil {
		t.Fatalf("materializePendingFindings: %v", err)
	}
	if result.ExistingGapAttached != 1 {
		t.Fatalf("ExistingGapAttached=%d, want 1", result.ExistingGapAttached)
	}
	if result.NewGapsCreated != 0 {
		t.Fatalf("NewGapsCreated=%d, want 0", result.NewGapsCreated)
	}

	var gapCount int64
	if err := db.Model(&model.SupportCoverageGap{}).Count(&gapCount).Error; err != nil {
		t.Fatalf("count gaps: %v", err)
	}
	if gapCount != 1 {
		t.Fatalf("gap count=%d, want 1", gapCount)
	}
	var analysis model.SupportCoverageConversationAnalysis
	if err := db.First(&analysis, "id = ?", "analysis-1").Error; err != nil {
		t.Fatalf("load analysis: %v", err)
	}
	if analysis.GapID == nil || *analysis.GapID != existing.ID {
		t.Fatalf("analysis gap_id=%v, want %s", analysis.GapID, existing.ID)
	}
}

func TestCoverageMaterializerSkipsIncompatibleNearestGap(t *testing.T) {
	db := setupCoverageFindingUpsertTestDB(t)
	analysisRepo := repository.NewSupportCoverageAnalysisRepository(db)
	coverageRepo := repository.NewSupportCoverageRepository(db)
	analyzer := NewSupportCoverageDailyAnalyzer(&needMatchLLM{match: true}, "", "").
		SetCoverageRepositories(coverageRepo, analysisRepo).
		SetEmbeddingProvider(&fakeCoverageEmbeddingProvider{vectors: [][]float32{{1, 0, 0}}}, "")
	ctx := context.Background()
	now := time.Now()

	for _, gap := range []model.SupportCoverageGap{
		{
			ID:                  "gap-action",
			WorkspaceID:         "ws-1",
			DedupeKey:           "semantic:action",
			Title:               "Refund action is unavailable",
			Status:              model.SupportCoverageGapStatusOpen,
			GapKind:             "action",
			GapCategory:         model.SupportCoverageGapCategoryAction,
			EvidenceCount:       10,
			FirstSeenAt:         now.Add(-2 * time.Hour),
			LastSeenAt:          now.Add(-2 * time.Hour),
			Embedding:           coverageVectorLiteral(coverageTestVector(1)),
			EmbeddingProvider:   coverageEmbeddingProviderName,
			EmbeddingModel:      coverageDefaultEmbeddingModel,
			EmbeddingVersion:    coverageGapEmbeddingVersion,
			EmbeddingDimensions: coverageEmbeddingDimensions,
			EmbeddingTextHash:   "action-hash",
			EmbeddingUpdatedAt:  &now,
		},
		{
			ID:                  "gap-content",
			WorkspaceID:         "ws-1",
			DedupeKey:           "semantic:content",
			Title:               "Refund criteria documentation",
			Status:              model.SupportCoverageGapStatusOpen,
			GapKind:             "content",
			GapCategory:         model.SupportCoverageGapCategoryKnowledge,
			EvidenceCount:       5,
			FirstSeenAt:         now.Add(-time.Hour),
			LastSeenAt:          now.Add(-time.Hour),
			Embedding:           coverageVectorLiteral(coverageTestVector(.95, .3122499)),
			EmbeddingProvider:   coverageEmbeddingProviderName,
			EmbeddingModel:      coverageDefaultEmbeddingModel,
			EmbeddingVersion:    coverageGapEmbeddingVersion,
			EmbeddingDimensions: coverageEmbeddingDimensions,
			EmbeddingTextHash:   "content-hash",
			EmbeddingUpdatedAt:  &now,
		},
	} {
		if _, _, err := coverageRepo.UpsertOpenGapByDedupeKeyNoBump(ctx, &gap); err != nil {
			t.Fatalf("seed gap %s: %v", gap.ID, err)
		}
	}
	seedMaterializerAnalysis(t, analysisRepo, "analysis-1", "run-1", "conversation-1", "Customers need documented refund exception criteria.", "Refund exception criteria", now)

	result, err := analyzer.materializePendingFindings(ctx, "ws-1")
	if err != nil {
		t.Fatalf("materializePendingFindings: %v", err)
	}
	if result.ExistingGapAttached != 1 || result.NewGapsCreated != 0 {
		t.Fatalf("result=%+v, want attachment to compatible existing gap", result)
	}
	var analysis model.SupportCoverageConversationAnalysis
	if err := db.First(&analysis, "id = ?", "analysis-1").Error; err != nil {
		t.Fatalf("load analysis: %v", err)
	}
	if analysis.GapID == nil || *analysis.GapID != "gap-content" {
		t.Fatalf("analysis gap_id=%v, want gap-content", analysis.GapID)
	}
}

func TestCoverageMaterializerDoesNotAttachAcrossConflictingTargetDocuments(t *testing.T) {
	db := setupCoverageFindingUpsertTestDB(t)
	analysisRepo := repository.NewSupportCoverageAnalysisRepository(db)
	coverageRepo := repository.NewSupportCoverageRepository(db)
	analyzer := NewSupportCoverageDailyAnalyzer(nil, "", "").
		SetCoverageRepositories(coverageRepo, analysisRepo).
		SetEmbeddingProvider(&fakeCoverageEmbeddingProvider{vectors: [][]float32{{1, 0, 0}}}, "")
	ctx := context.Background()
	now := time.Now()

	existing, _, err := coverageRepo.UpsertOpenGapByDedupeKeyNoBump(ctx, &model.SupportCoverageGap{
		ID:                  "gap-existing",
		WorkspaceID:         "ws-1",
		DedupeKey:           "semantic:existing-doc",
		Title:               "Refund exception documentation",
		Status:              model.SupportCoverageGapStatusOpen,
		GapKind:             "content",
		GapCategory:         model.SupportCoverageGapCategoryKnowledge,
		EvidenceCount:       3,
		FirstSeenAt:         now.Add(-time.Hour),
		LastSeenAt:          now.Add(-time.Hour),
		Embedding:           coverageVectorLiteral(coverageTestVector(1)),
		EmbeddingProvider:   coverageEmbeddingProviderName,
		EmbeddingModel:      coverageDefaultEmbeddingModel,
		EmbeddingVersion:    coverageGapEmbeddingVersion,
		EmbeddingDimensions: coverageEmbeddingDimensions,
		EmbeddingTextHash:   "existing-doc-hash",
		EmbeddingUpdatedAt:  &now,
	})
	if err != nil {
		t.Fatalf("seed existing gap: %v", err)
	}
	if err := db.Create(&model.SupportCoverageGapArticle{
		ID:          "gap-article-a",
		GapID:       existing.ID,
		DocumentID:  "doc-a",
		WorkspaceID: "ws-1",
		CreatedAt:   now,
	}).Error; err != nil {
		t.Fatalf("link existing gap article: %v", err)
	}
	seedMaterializerAnalysis(t, analysisRepo, "analysis-1", "run-1", "conversation-1", "Customers need refund exception criteria.", "Refund exception criteria", now)
	raw, _ := json.Marshal(CoverageConversationAnalysisResult{
		HasGap:         true,
		GapKind:        "content",
		GapCategory:    model.SupportCoverageGapCategoryKnowledge,
		CanonicalTitle: "Refund exception criteria",
		CustomerNeed:   "Customers need refund exception criteria.",
		RecommendedFixes: []CoverageRecommendedFix{{
			Type:       model.SupportCoverageFixUpdateArticle,
			TargetType: "docs",
			TargetID:   "doc-b",
			Priority:   model.SupportCoverageRecommendationPriorityPrimary,
		}},
	})
	if err := db.Model(&model.SupportCoverageConversationAnalysis{}).
		Where("id = ?", "analysis-1").
		Update("raw_output", raw).Error; err != nil {
		t.Fatalf("update analysis raw output: %v", err)
	}

	result, err := analyzer.materializePendingFindings(ctx, "ws-1")
	if err != nil {
		t.Fatalf("materializePendingFindings: %v", err)
	}
	if result.ExistingGapAttached != 0 || result.NewGapsCreated != 1 {
		t.Fatalf("result=%+v, want a new gap for conflicting target documents", result)
	}
	var analysis model.SupportCoverageConversationAnalysis
	if err := db.First(&analysis, "id = ?", "analysis-1").Error; err != nil {
		t.Fatalf("load analysis: %v", err)
	}
	if analysis.GapID == nil || *analysis.GapID == existing.ID {
		t.Fatalf("analysis gap_id=%v, want a new gap instead of %s", analysis.GapID, existing.ID)
	}
}

func TestCoverageMaterializerCompleteLinkPreventsTransitiveCluster(t *testing.T) {
	db := setupCoverageFindingUpsertTestDB(t)
	analysisRepo := repository.NewSupportCoverageAnalysisRepository(db)
	coverageRepo := repository.NewSupportCoverageRepository(db)
	analyzer := NewSupportCoverageDailyAnalyzer(&needMatchLLM{match: true}, "", "").
		SetCoverageRepositories(coverageRepo, analysisRepo).
		SetEmbeddingProvider(&fakeCoverageEmbeddingProvider{vectors: [][]float32{
			{1, 0, 0},
			{0.9063078, 0.4226183, 0},
			{0.6427876, 0.7660444, 0},
		}}, "")
	ctx := context.Background()
	now := time.Now()

	seedMaterializerAnalysis(t, analysisRepo, "analysis-a", "run-1", "conversation-a", "Reset password email is missing.", "Reset password email", now)
	seedMaterializerAnalysis(t, analysisRepo, "analysis-b", "run-1", "conversation-b", "Password login recovery instructions are missing.", "Password login recovery", now.Add(time.Minute))
	seedMaterializerAnalysis(t, analysisRepo, "analysis-c", "run-1", "conversation-c", "Login access documentation is missing.", "Login access documentation", now.Add(2*time.Minute))

	result, err := analyzer.materializePendingFindings(ctx, "ws-1")
	if err != nil {
		t.Fatalf("materializePendingFindings: %v", err)
	}
	if result.NewGapsCreated != 2 || result.SameRunFindingsMerged != 1 {
		t.Fatalf("result=%+v, want two complete-link clusters", result)
	}
	var gaps []model.SupportCoverageGap
	if err := db.Order("id ASC").Find(&gaps).Error; err != nil {
		t.Fatalf("list gaps: %v", err)
	}
	if len(gaps) != 2 {
		t.Fatalf("gaps=%d, want 2", len(gaps))
	}
	counts := []int{gaps[0].EvidenceCount, gaps[1].EvidenceCount}
	sort.Ints(counts)
	if counts[0] != 1 || counts[1] != 2 {
		t.Fatalf("evidence counts=%v, want [1 2]", counts)
	}
}

func TestCoverageMaterializerReclassifiesStrongKBMatchAsRetrievalFailure(t *testing.T) {
	db := setupCoverageFindingUpsertTestDB(t)
	analysisRepo := repository.NewSupportCoverageAnalysisRepository(db)
	coverageRepo := repository.NewSupportCoverageRepository(db)
	seedMaterializerDocsSpace(t, db, "space-public", "ws-1")
	if err := db.Exec(`INSERT INTO docs_documents (id, workspace_id, space_id, title, status)
		VALUES (?, ?, ?, ?, ?)`, "doc-reset", "ws-1", "space-public", "Password reset email troubleshooting", model.DocStatusPublished).Error; err != nil {
		t.Fatalf("seed docs document: %v", err)
	}
	if err := db.Exec(`INSERT INTO docs_helpcenter_articles (document_id, public_published_at)
		VALUES (?, CURRENT_TIMESTAMP)`, "doc-reset").Error; err != nil {
		t.Fatalf("seed public docs article: %v", err)
	}
	if err := db.Create(&model.DocsChunk{
		ID:          "doc-chunk-reset",
		WorkspaceID: "ws-1",
		SpaceID:     "space-public",
		DocumentID:  "doc-reset",
		ChunkIndex:  0,
		Title:       "Password reset email troubleshooting",
		Content:     "Customers can resend password reset emails from account settings and should check spam folders.",
		UpdatedAt:   time.Now(),
	}).Error; err != nil {
		t.Fatalf("seed docs chunk: %v", err)
	}
	analyzer := NewSupportCoverageDailyAnalyzer(nil, "", "").
		SetCoverageRepositories(coverageRepo, analysisRepo).
		SetEmbeddingProvider(&fakeCoverageEmbeddingProvider{vectors: [][]float32{{1, 0, 0}}}, "").
		SetKnowledgeMatcher(
			NewCoverageKnowledgeMatcher(repository.NewDocsChunkRepository(db), nil, nil, ""),
			repository.NewDocsSpaceRepository(db),
			nil,
		)
	ctx := context.Background()
	now := time.Now()

	seedMaterializerAnalysis(t, analysisRepo, "analysis-1", "run-1", "conversation-1", "Customers need password reset emails that arrive.", "Password reset email troubleshooting", now)

	result, err := analyzer.materializePendingFindings(ctx, "ws-1")
	if err != nil {
		t.Fatalf("materializePendingFindings: %v", err)
	}
	if result.NewGapsCreated != 1 {
		t.Fatalf("NewGapsCreated=%d, want 1", result.NewGapsCreated)
	}
	var gap model.SupportCoverageGap
	if err := db.First(&gap).Error; err != nil {
		t.Fatalf("load gap: %v", err)
	}
	if gap.FailureMode != model.SupportCoverageFailureNoRetrieval {
		t.Fatalf("FailureMode=%q, want %q", gap.FailureMode, model.SupportCoverageFailureNoRetrieval)
	}
	if gap.NearestContentScore <= 0 || gap.NearestContentDocumentID == nil || *gap.NearestContentDocumentID != "doc-reset" {
		t.Fatalf("nearest content not persisted: score=%f document=%v title=%q", gap.NearestContentScore, gap.NearestContentDocumentID, gap.NearestContentTitle)
	}
}

func TestCoverageMaterializerMarksMissingContentWhenKBHasNoMatch(t *testing.T) {
	db := setupCoverageFindingUpsertTestDB(t)
	analysisRepo := repository.NewSupportCoverageAnalysisRepository(db)
	coverageRepo := repository.NewSupportCoverageRepository(db)
	seedMaterializerDocsSpace(t, db, "space-public", "ws-1")
	analyzer := NewSupportCoverageDailyAnalyzer(nil, "", "").
		SetCoverageRepositories(coverageRepo, analysisRepo).
		SetEmbeddingProvider(&fakeCoverageEmbeddingProvider{vectors: [][]float32{{1, 0, 0}}}, "").
		SetKnowledgeMatcher(
			NewCoverageKnowledgeMatcher(repository.NewDocsChunkRepository(db), nil, nil, ""),
			repository.NewDocsSpaceRepository(db),
			nil,
		)
	ctx := context.Background()
	now := time.Now()

	seedMaterializerAnalysis(t, analysisRepo, "analysis-1", "run-1", "conversation-1", "Customers need tax exemption certificate upload steps.", "Tax exemption certificate uploads", now)

	if _, err := analyzer.materializePendingFindings(ctx, "ws-1"); err != nil {
		t.Fatalf("materializePendingFindings: %v", err)
	}
	var gap model.SupportCoverageGap
	if err := db.First(&gap).Error; err != nil {
		t.Fatalf("load gap: %v", err)
	}
	if gap.FailureMode != model.SupportCoverageFailureMissingContent {
		t.Fatalf("FailureMode=%q, want %q", gap.FailureMode, model.SupportCoverageFailureMissingContent)
	}
	if gap.NearestContentScore != 0 || gap.NearestContentDocumentID != nil {
		t.Fatalf("nearest content should be empty for missing content: score=%f document=%v", gap.NearestContentScore, gap.NearestContentDocumentID)
	}
}

func TestCoverageMaterializerFlagsRecurrenceAfterDoneGap(t *testing.T) {
	db := setupCoverageFindingUpsertTestDB(t)
	analysisRepo := repository.NewSupportCoverageAnalysisRepository(db)
	coverageRepo := repository.NewSupportCoverageRepository(db)
	analyzer := NewSupportCoverageDailyAnalyzer(&needMatchLLM{match: true}, "", "").
		SetCoverageRepositories(coverageRepo, analysisRepo).
		SetEmbeddingProvider(&fakeCoverageEmbeddingProvider{vectors: [][]float32{{1, 0, 0}}}, "")
	ctx := context.Background()
	now := time.Now()
	closedAt := now.Add(-24 * time.Hour)

	seedCoverageGapForRebuild(t, db, model.SupportCoverageGap{
		ID:                  "gap-done",
		WorkspaceID:         "ws-1",
		DedupeKey:           "done",
		GapKind:             "content",
		GapCategory:         model.SupportCoverageGapCategoryKnowledge,
		Title:               "Password reset email troubleshooting",
		Status:              model.SupportCoverageGapStatusDone,
		Confidence:          0.9,
		EvidenceCount:       3,
		ClosedAt:            &closedAt,
		Metadata:            json.RawMessage(`{}`),
		FirstSeenAt:         now.Add(-48 * time.Hour),
		LastSeenAt:          closedAt,
		Embedding:           coverageVectorLiteral(coverageTestVector(1)),
		EmbeddingProvider:   coverageEmbeddingProviderName,
		EmbeddingModel:      coverageDefaultEmbeddingModel,
		EmbeddingVersion:    coverageGapEmbeddingVersion,
		EmbeddingDimensions: coverageEmbeddingDimensions,
		EmbeddingTextHash:   "done-hash",
		EmbeddingUpdatedAt:  &closedAt,
	})
	// Pass the former three-report reopening threshold on a legacy row
	// without an issue_resolved flag, across separate analysis runs.
	const reports = 5
	for i := range reports {
		seedMaterializerAnalysis(t, analysisRepo, fmt.Sprintf("analysis-%d", i), fmt.Sprintf("run-%d", i),
			fmt.Sprintf("conversation-%d", i), "Customers need password reset emails that arrive.",
			"Password reset email troubleshooting", now.Add(time.Duration(i)*time.Minute))
		result, err := analyzer.materializePendingFindings(ctx, "ws-1")
		if err != nil {
			t.Fatalf("materializePendingFindings: %v", err)
		}
		if result.NewGapsCreated != 0 || result.ExistingGapAttached != 1 {
			t.Fatalf("report %d: result=%+v, want recurrence evidence attached without new gap", i, result)
		}
	}
	var gap model.SupportCoverageGap
	if err := db.First(&gap, "id = ?", "gap-done").Error; err != nil {
		t.Fatalf("load done gap: %v", err)
	}
	if gap.Status != model.SupportCoverageGapStatusDone || gap.IssueResolved == nil || !*gap.IssueResolved || gap.ClosedAt == nil || !gap.ClosedAt.Equal(closedAt) {
		t.Fatalf("repeated reports changed the decision: status=%q resolved=%v closed_at=%v", gap.Status, gap.IssueResolved, gap.ClosedAt)
	}
	var metadata map[string]any
	if err := json.Unmarshal(gap.Metadata, &metadata); err != nil {
		t.Fatalf("unmarshal gap metadata: %v", err)
	}
	if metadata["recurrence_watch"] != true || metadata["post_close_evidence_count"] != float64(reports) || metadata["recurrence_reopened"] != nil {
		t.Fatalf("recurrence metadata missing: %+v", metadata)
	}
	var evidenceCount int64
	if err := db.Model(&model.SupportGapEvidence{}).Where("gap_id = ?", "gap-done").Count(&evidenceCount).Error; err != nil {
		t.Fatalf("count evidence: %v", err)
	}
	if evidenceCount != reports {
		t.Fatalf("evidenceCount=%d, want %d", evidenceCount, reports)
	}
}

func TestCoverageMaterializerRanksAcrossPagesBeforeAskingOnce(t *testing.T) {
	db := setupCoverageFindingUpsertTestDB(t)
	ctx := context.Background()
	// A long tail of popular, weaker matches used to hide a rare exact
	// need outside the rebuild window. IDs break ties across pages.
	if err := db.Exec(`WITH RECURSIVE seq(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM seq WHERE i<1001)
		INSERT INTO support_coverage_gaps (id,workspace_id,dedupe_key,title,evidence_count,metadata,
			embedding,embedding_provider,embedding_model,embedding_version,embedding_dimensions)
		SELECT printf('gap-%04d',i),'ws-1',i,'Account help',50,CAST('{}' AS BLOB),
			CASE WHEN i IN (1,65,129) THEN '[0.96,0.28]' ELSE '[0.8,0.6]' END,?,?,?,2 FROM seq`,
		coverageEmbeddingProviderName, coverageDefaultEmbeddingModel, coverageGapEmbeddingVersion).Error; err != nil {
		t.Fatal(err)
	}
	seedCoverageGapForRebuild(t, db, model.SupportCoverageGap{
		ID: "rare", WorkspaceID: "ws-1", DedupeKey: "rare", Title: "Membership",
	})
	seedCoverageEvidenceForRebuild(t, db, model.SupportGapEvidence{
		ID: "e", WorkspaceID: "ws-1", GapID: "rare", EvidenceType: model.SupportCoverageGapSourceDailyConversationAnalysis,
		Metadata: json.RawMessage(`{"customer_need":"Cambiar   mi dirección"}`),
	})
	finding := coverageMaterializedFinding{Analysis: model.SupportCoverageConversationAnalysis{
		ID: "new", WorkspaceID: "ws-1", ConversationID: "new-thread", GapKind: "content", CustomerNeed: "CAMBIAR mi DIRECCIÓN",
	}, Vector: []float32{1, 0}}
	for _, tt := range []struct{ name, reply, want string }{
		{"confirmed", `{"match_id":"rare","confidence":0.95}`, "rare"},
		{"below confidence", `{"match_id":"rare","confidence":0.69}`, ""},
		{"outside shortlist", `{"match_id":"gap-0129","confidence":1}`, ""},
		{"unknown ID", `{"match_id":"other","confidence":0.99}`, ""},
		{"invalid confidence", `{"match_id":"rare","confidence":1.1}`, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			judge := &scriptedSupportPlannerLLM{responses: []llm.ChatResponse{{Content: tt.reply}}}
			analyzer := NewSupportCoverageDailyAnalyzer(judge, "", "").
				SetCoverageRepositories(repository.NewSupportCoverageRepository(db), repository.NewSupportCoverageAnalysisRepository(db))
			got, err := analyzer.matchExistingMaterializedGap(ctx, "ws-1", finding)
			if err != nil {
				t.Fatal(err)
			}
			var id string
			if got != nil {
				id = got.ID
			}
			if id != tt.want || len(judge.requests) != 1 {
				t.Fatalf("matched %q after %d requests, want %q after one request", id, len(judge.requests), tt.want)
			}
			var input struct {
				Candidates []struct {
					ID string `json:"id"`
				} `json:"candidates"`
			}
			if err := json.Unmarshal([]byte(judge.requests[0].Messages[0].Content), &input); err != nil {
				t.Fatal(err)
			}
			if len(input.Candidates) != 3 || input.Candidates[0].ID != "rare" || input.Candidates[1].ID != "gap-0001" || input.Candidates[2].ID != "gap-0065" {
				t.Fatalf("unexpected shortlist: %+v", input.Candidates)
			}
		})
	}
}

func TestCoverageMaterializerRecurrenceWithoutVectors(t *testing.T) {
	for _, tt := range []struct {
		name            string
		match           bool
		age             time.Duration
		calls, attached int
	}{
		{"confirmed", true, time.Hour, 1, 1},
		{"rejected", false, time.Hour, 1, 0},
		{"outside recurrence window", true, 91 * 24 * time.Hour, 0, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			db := setupCoverageFindingUpsertTestDB(t)
			analyses := repository.NewSupportCoverageAnalysisRepository(db)
			judge := &needMatchLLM{match: tt.match}
			analyzer := NewSupportCoverageDailyAnalyzer(judge, "", "").
				SetCoverageRepositories(repository.NewSupportCoverageRepository(db), analyses)
			now := time.Now()
			closed := now.Add(-tt.age)
			seedMaterializerAnalysis(t, analyses, "original", "first", "a", "Reprogramar mi cita", "Opciones de reserva", closed.Add(-time.Hour))
			if _, err := analyzer.materializePendingFindings(ctx, "ws-1"); err != nil {
				t.Fatal(err)
			}
			var gap model.SupportCoverageGap
			if err := db.First(&gap).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&gap).Updates(map[string]any{"status": model.SupportCoverageGapStatusDone, "closed_at": closed}).Error; err != nil {
				t.Fatal(err)
			}
			seedMaterializerAnalysis(t, analyses, "another", "second", "b", "REPROGRAMAR   mi cita", "Cambiar la fecha", now)
			result, err := analyzer.materializePendingFindings(ctx, "ws-1")
			if err != nil {
				t.Fatal(err)
			}
			if result.ExistingGapAttached != tt.attached || result.NewGapsCreated != 1-tt.attached || judge.calls != tt.calls {
				t.Fatalf("got %+v and %d judge calls, want %d attached and %d calls", result, judge.calls, tt.attached, tt.calls)
			}
			if _, err := analyzer.materializePendingFindings(ctx, "ws-1"); err != nil {
				t.Fatal(err)
			}
			var count int64
			if err := db.Model(&model.SupportGapEvidence{}).Where("gap_id = ?", gap.ID).Count(&count).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.First(&gap, "id = ?", gap.ID).Error; err != nil {
				t.Fatal(err)
			}
			if count != int64(1+tt.attached) || gap.Status != model.SupportCoverageGapStatusDone || judge.calls != tt.calls {
				t.Fatalf("after retry evidence=%d status=%q calls=%d", count, gap.Status, judge.calls)
			}
		})
	}
}

func TestCoverageMaterializerFlagsPotentialOverAttachment(t *testing.T) {
	db := setupCoverageFindingUpsertTestDB(t)
	analysisRepo := repository.NewSupportCoverageAnalysisRepository(db)
	coverageRepo := repository.NewSupportCoverageRepository(db)
	analyzer := NewSupportCoverageDailyAnalyzer(&needMatchLLM{match: true}, "", "").
		SetCoverageRepositories(coverageRepo, analysisRepo).
		SetEmbeddingProvider(&fakeCoverageEmbeddingProvider{vectors: [][]float32{{1, 0, 0}}}, "")
	ctx := context.Background()
	now := time.Now()

	existing, _, err := coverageRepo.UpsertOpenGapByDedupeKeyNoBump(ctx, &model.SupportCoverageGap{
		ID:                  "gap-existing",
		WorkspaceID:         "ws-1",
		DedupeKey:           "semantic:existing",
		Title:               "Account access problems",
		Status:              model.SupportCoverageGapStatusOpen,
		GapKind:             "content",
		GapCategory:         model.SupportCoverageGapCategoryKnowledge,
		Metadata:            json.RawMessage(`{}`),
		FirstSeenAt:         now.Add(-time.Hour),
		LastSeenAt:          now.Add(-time.Hour),
		Embedding:           coverageVectorLiteral(coverageTestVector(1)),
		EmbeddingProvider:   coverageEmbeddingProviderName,
		EmbeddingModel:      coverageDefaultEmbeddingModel,
		EmbeddingVersion:    coverageGapEmbeddingVersion,
		EmbeddingDimensions: coverageEmbeddingDimensions,
		EmbeddingTextHash:   "existing-hash",
		EmbeddingUpdatedAt:  &now,
	})
	if err != nil {
		t.Fatalf("seed existing gap: %v", err)
	}
	for i, vector := range [][]float32{{1, 0}, {.99, .01}, {.98, .02}, {0, 1}, {.01, .99}, {.02, .98}} {
		gapID := existing.ID
		analysis := model.SupportCoverageConversationAnalysis{
			ID:                      fmt.Sprintf("seed-analysis-%d", i),
			WorkspaceID:             "ws-1",
			RunID:                   "old-run",
			ConversationID:          fmt.Sprintf("old-conversation-%d", i),
			Status:                  model.SupportCoverageConversationAnalysisStatusAnalyzed,
			HasGap:                  true,
			GapID:                   &gapID,
			TranscriptHash:          fmt.Sprintf("old-hash-%d", i),
			AnalyzerVersion:         coverageAnalyzerVersion,
			CanonicalTitle:          "Account access problems",
			CustomerNeed:            "Customers need account access help.",
			Confidence:              0.9,
			RawOutput:               json.RawMessage(`{}`),
			MaterializationMetadata: json.RawMessage(`{}`),
			Embedding:               coverageVectorLiteral(coverageTestVector(vector...)),
			EmbeddingProvider:       coverageEmbeddingProviderName,
			EmbeddingModel:          coverageDefaultEmbeddingModel,
			EmbeddingVersion:        coverageFindingEmbeddingVersion,
			EmbeddingDimensions:     coverageEmbeddingDimensions,
			EmbeddingTextHash:       fmt.Sprintf("hash-%d", i),
			EmbeddingUpdatedAt:      &now,
		}
		if err := analysisRepo.RecordConversationAnalysis(ctx, &analysis); err != nil {
			t.Fatalf("seed analysis %d: %v", i, err)
		}
	}
	seedMaterializerAnalysis(t, analysisRepo, "analysis-new", "run-1", "conversation-new", "Customers need account access help.", "Account access problems", now)

	if _, err := analyzer.materializePendingFindings(ctx, "ws-1"); err != nil {
		t.Fatalf("materializePendingFindings: %v", err)
	}
	var gap model.SupportCoverageGap
	if err := db.First(&gap, "id = ?", existing.ID).Error; err != nil {
		t.Fatalf("load gap: %v", err)
	}
	var metadata map[string]any
	if err := json.Unmarshal(gap.Metadata, &metadata); err != nil {
		t.Fatalf("unmarshal metadata: %v", err)
	}
	if metadata["split_review_needed"] != true {
		t.Fatalf("split review not flagged: %+v", metadata)
	}
}

func seedMaterializerAnalysis(t *testing.T, repo *repository.SupportCoverageAnalysisRepository, id, runID, conversationID, customerNeed, canonicalTitle string, createdAt time.Time) {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"has_gap": true, "customer_need": customerNeed, "canonical_title": canonicalTitle})
	if err := repo.RecordConversationAnalysis(context.Background(), &model.SupportCoverageConversationAnalysis{
		ID:              id,
		WorkspaceID:     "ws-1",
		RunID:           runID,
		ConversationID:  conversationID,
		Status:          model.SupportCoverageConversationAnalysisStatusAnalyzed,
		HasGap:          true,
		GapKind:         "content",
		GapCategory:     model.SupportCoverageGapCategoryKnowledge,
		TranscriptHash:  id + "-hash",
		AnalyzerVersion: coverageAnalyzerVersion,
		CanonicalTitle:  canonicalTitle,
		CustomerNeed:    customerNeed,
		DecisionReason:  "The answer should be materialized as a coverage gap.",
		Confidence:      0.86,
		RawOutput:       raw,
		CreatedAt:       createdAt,
		UpdatedAt:       createdAt,
	}); err != nil {
		t.Fatalf("seed analysis %s: %v", id, err)
	}
}

func TestCoverageMaterializationPreservesFindingsWhenEmbeddingUnavailable(t *testing.T) {
	analyzer := NewSupportCoverageDailyAnalyzer(nil, "", "")
	result := &CoverageMaterializationResult{}
	analysis := model.SupportCoverageConversationAnalysis{ID: "analysis-1", WorkspaceID: "ws-1", CustomerNeed: "Reset password", AIFailure: "Missing steps"}
	findings, err := analyzer.embedMaterializationFindings(context.Background(), []model.SupportCoverageConversationAnalysis{analysis}, result)
	if err != nil {
		t.Fatalf("embedding degradation should not fail materialization: %v", err)
	}
	if len(findings) != 1 || result.MissingEmbeddings != 1 {
		t.Fatalf("degraded findings/result = %+v/%+v", findings, result)
	}
}

func seedMaterializerDocsSpace(t *testing.T, db *gorm.DB, id, workspaceID string) {
	t.Helper()
	if err := db.Exec(`CREATE TABLE IF NOT EXISTS docs_spaces (
		helpcenter_audience TEXT NOT NULL DEFAULT 'public',
		id TEXT PRIMARY KEY,
		workspace_id TEXT NOT NULL,
		team_id TEXT,
		name TEXT NOT NULL,
		slug TEXT NOT NULL,
		icon TEXT,
		visibility TEXT NOT NULL DEFAULT 'workspace_wide',
		type TEXT NOT NULL DEFAULT 'external',
		default_review_days INTEGER,
		is_system BOOLEAN NOT NULL DEFAULT false,
		position INTEGER NOT NULL DEFAULT 0,
		created_by TEXT NOT NULL DEFAULT '',
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		deleted_at DATETIME
	)`).Error; err != nil {
		t.Fatalf("create docs_spaces: %v", err)
	}
	if err := db.Exec(`CREATE TABLE IF NOT EXISTS docs_chunks (
		id TEXT PRIMARY KEY,
		workspace_id TEXT NOT NULL,
		space_id TEXT NOT NULL,
		document_id TEXT NOT NULL,
		block_id TEXT,
		chunk_index INTEGER NOT NULL,
		section_key TEXT NOT NULL DEFAULT '',
		heading_path TEXT NOT NULL DEFAULT '',
		block_range TEXT,
		title TEXT NOT NULL,
		content TEXT NOT NULL,
		search_content TEXT NOT NULL DEFAULT '',
		previous_chunk_index INTEGER,
		next_chunk_index INTEGER,
		content_hash TEXT NOT NULL DEFAULT '',
		embedding TEXT NOT NULL DEFAULT '',
		embedding_provider TEXT NOT NULL DEFAULT 'openai',
		embedding_model TEXT NOT NULL DEFAULT 'text-embedding-3-small',
		embedding_version TEXT NOT NULL DEFAULT 'content-chunk-v1',
		embedding_dimensions INTEGER NOT NULL DEFAULT 1536,
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`).Error; err != nil {
		t.Fatalf("create docs_chunks: %v", err)
	}
	if err := db.Exec(`CREATE TABLE IF NOT EXISTS docs_documents (
		id TEXT PRIMARY KEY,
		workspace_id TEXT NOT NULL,
		space_id TEXT NOT NULL,
		title TEXT NOT NULL,
		status TEXT NOT NULL,
		deleted_at DATETIME
	)`).Error; err != nil {
		t.Fatalf("create docs_documents: %v", err)
	}
	if err := db.Exec(`CREATE TABLE IF NOT EXISTS docs_helpcenter_articles (
		customer_published_at DATETIME,
		document_id TEXT PRIMARY KEY,
		public_published_at DATETIME
	)`).Error; err != nil {
		t.Fatalf("create docs_helpcenter_articles: %v", err)
	}
	if err := db.Create(&model.DocsSpace{
		ID:          id,
		WorkspaceID: workspaceID,
		Name:        "Help center",
		Slug:        "help-center",
		Type:        model.SpaceTypeExternalCapable,
		CreatedBy:   "user-1",
	}).Error; err != nil {
		t.Fatalf("seed docs space: %v", err)
	}
}

func TestCoverageManualReanalysisDoesNotCreateAnotherGapForExistingEvidence(t *testing.T) {
	db := setupCoverageFindingUpsertTestDB(t)
	repo := repository.NewSupportCoverageAnalysisRepository(db)
	analyzer := NewSupportCoverageDailyAnalyzer(nil, "", "").SetCoverageRepositories(repository.NewSupportCoverageRepository(db), repo).SetEmbeddingProvider(&fakeCoverageEmbeddingProvider{}, "")
	ctx := context.Background()
	seedMaterializerAnalysis(t, repo, "analysis", "run-1", "c", "Reset password instructions", "Password reset", time.Now())
	if _, err := analyzer.materializePendingFindings(ctx, "ws-1"); err != nil {
		t.Fatal(err)
	}
	var analysis model.SupportCoverageConversationAnalysis
	if err := db.First(&analysis, "id = ?", "analysis").Error; err != nil {
		t.Fatal(err)
	}
	oldGap := *analysis.GapID
	analysis.RunID = "manual-run"
	analysis.GapID = nil
	analysis.GapKind = "context"
	analysis.GapCategory = model.SupportCoverageGapCategoryContext
	analysis.CustomerNeed = "Account verification context"
	analysis.CanonicalTitle = "Account verification"
	if err := repo.RefreshConversationAnalysis(ctx, &analysis); err != nil {
		t.Fatal(err)
	}
	result, err := analyzer.materializePendingFindings(withCoverageReanalysis(ctx, "request"), "ws-1")
	if err != nil {
		t.Fatal(err)
	}
	if result.NewGapsCreated != 0 || result.EvidenceInserted != 0 {
		t.Fatalf("duplicate gap/evidence: %+v", result)
	}
	var refreshed model.SupportCoverageConversationAnalysis
	if err := db.First(&refreshed, "id = ?", "analysis").Error; err != nil {
		t.Fatal(err)
	}
	if refreshed.GapID == nil || *refreshed.GapID != oldGap {
		t.Fatal("lost original reviewed gap")
	}
}
