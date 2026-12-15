package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestCoverageRevisionsShareOneObservation(t *testing.T) {
	for _, tc := range []struct {
		name                                string
		batch, reverse, sameThread, sameFix bool
		wantGaps, wantEvidence              int64
	}{
		{name: "together", batch: true, sameThread: true, sameFix: true, wantGaps: 1, wantEvidence: 1},
		{name: "separate", sameThread: true, sameFix: true, wantGaps: 1, wantEvidence: 1},
		{name: "reverse", batch: true, reverse: true, sameThread: true, sameFix: true, wantGaps: 1, wantEvidence: 1},
		{name: "distinct requests in one thread", batch: true, sameThread: true, wantGaps: 2, wantEvidence: 2},
		{name: "different customers", batch: true, sameFix: true, wantGaps: 1, wantEvidence: 2},
		{name: "identical titles but negative verdict", batch: true, wantGaps: 2, wantEvidence: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupCoverageFindingUpsertTestDB(t)
			r := repository.NewSupportCoverageAnalysisRepository(db)
			judge := &needMatchLLM{match: tc.sameFix}
			analyzer := NewSupportCoverageDailyAnalyzer(judge, "", "").
				SetCoverageRepositories(repository.NewSupportCoverageRepository(db), r).
				SetEmbeddingProvider(&sequentialCoverageEmbeddings{vectors: [][]float32{{1, 0, 0}, {.8, .6, 0}}}, "")
			ctx := context.Background()
			process := func() {
				t.Helper()
				if _, err := analyzer.materializePendingFindings(ctx, "ws-1"); err != nil {
					t.Fatal(err)
				}
			}
			now := time.Now()
			thread, first, second := "thread", "How do I stop automatic payments for this plan?", "How can I turn off renewal for this plan?"
			if !tc.sameThread {
				thread = "other"
			}
			if !tc.sameFix {
				second = "How can I request a refund?"
			}
			if tc.name == "identical titles but negative verdict" {
				second = first
			}
			if tc.reverse {
				first, second = second, first
			}
			seedMaterializerAnalysis(t, r, "v1", "one", "thread", first, first, now)
			if !tc.batch {
				process()
			}
			seedMaterializerAnalysis(t, r, "v2", "two", thread, second, second, now.Add(time.Hour))
			process()
			process()
			var revisions, observations int64
			if err := db.Table("support_coverage_observation_revisions").Count(&revisions).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Table("support_coverage_observation_revisions").Distinct("evidence_id").Count(&observations).Error; err != nil {
				t.Fatal(err)
			}
			if revisions != 2 || observations != tc.wantEvidence {
				t.Fatalf("got %d revisions and %d observations", revisions, observations)
			}
			var gaps, evidence, linked int64
			var total int
			if err := db.Model(&model.SupportCoverageGap{}).Count(&gaps).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&model.SupportGapEvidence{}).Count(&evidence).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&model.SupportCoverageGap{}).Select("SUM(evidence_count)").Scan(&total).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&model.SupportCoverageConversationAnalysis{}).Where("gap_id IS NOT NULL").Count(&linked).Error; err != nil {
				t.Fatal(err)
			}
			if gaps != tc.wantGaps || evidence != tc.wantEvidence || int64(total) != tc.wantEvidence || linked != 2 {
				t.Fatalf("got %d gaps, %d evidence (sum %d), %d analyses linked, want %d/%d/2", gaps, evidence, total, linked, tc.wantGaps, tc.wantEvidence)
			}
		})
	}
}

func TestCoverageQueueSkipsStalePairsBeforeLimit(t *testing.T) {
	_, _, db := setupCoverageTestEnv(t)
	r := repository.NewSupportCoverageRepository(db)
	ctx := context.Background()
	for _, id := range []string{"a", "b"} {
		seedCoverageGapForRebuild(t, db, model.SupportCoverageGap{ID: id, WorkspaceID: "ws-1", DedupeKey: id, Title: "Stop renewal", Status: "open"})
	}
	for i := 0; i <= coverageMergeSettleLimit; i++ {
		id := fmt.Sprintf("old%d", i)
		score := .95
		if i == coverageMergeSettleLimit {
			id = "b"
			score = .81
		} else {
			seedCoverageGapForRebuild(t, db, model.SupportCoverageGap{ID: id, WorkspaceID: "ws-1", DedupeKey: id, Title: "Old", Status: "merged"})
		}
		if err := db.Exec("INSERT INTO support_coverage_gap_merge_suggestions(id,workspace_id,source_gap_id,target_gap_id,pair_key,status,similarity_score,metadata) VALUES(?,?,?,?,?,?,?,?)", id, "ws-1", id, "a", "a:"+id, "pending", score, []byte("{}")).Error; err != nil {
			t.Fatal(err)
		}
	}
	list, err := r.ListPendingMergeSuggestions(ctx, "ws-1", coverageMergeSettleLimit)
	if err != nil {
		t.Fatal(err)
	}
	count, err := r.CountPendingMergeSuggestions(ctx, "ws-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != "b" || count != 1 {
		t.Fatalf("got %d rows, total %d, want the one eligible pair", len(list), count)
	}
	judge := &needMatchLLM{}
	checker := NewSupportCoverageClusterRebuildService(r, nil, "").SetNeedJudge(judge)
	result, err := checker.ProcessPendingPairs(ctx, "ws-1")
	if err != nil {
		t.Fatal(err)
	}
	if judge.calls != 1 || result.Queue.Stale != coverageMergeSettleLimit || result.Queue.Attempted != 1 || result.Queue.Decided != 1 || result.Queue.Eligible != 0 {
		t.Fatalf("judge %d queue %+v", judge.calls, result.Queue)
	}
}

func TestCoverageObservationRollbackAndRetry(t *testing.T) {
	db := setupCoverageFindingUpsertTestDB(t)
	ctx := context.Background()
	r := repository.NewSupportCoverageAnalysisRepository(db)
	analyzer := NewSupportCoverageDailyAnalyzer(nil, "", "").SetCoverageRepositories(repository.NewSupportCoverageRepository(db), r)
	now := time.Now()
	seedMaterializerAnalysis(t, r, "primary", "one", "thread", "Stop renewal", "Stop renewal", now)
	if err := db.Exec(`CREATE TRIGGER revision_fail BEFORE INSERT ON support_coverage_observation_revisions
    BEGIN SELECT RAISE(FAIL,'interrupted'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := analyzer.materializePendingFindings(ctx, "ws-1"); err == nil {
		t.Fatal("expected interrupted write")
	}
	for _, table := range []string{"support_coverage_gaps", "support_gap_evidence", "support_coverage_observation_revisions"} {
		var n int64
		if err := db.Table(table).Count(&n).Error; err != nil || n != 0 {
			t.Fatalf("%s leaked partial write (%d): %v", table, n, err)
		}
	}
	if err := db.Exec("DROP TRIGGER revision_fail").Error; err != nil {
		t.Fatal(err)
	}
	result, err := analyzer.materializePendingFindings(ctx, "ws-1")
	if err != nil || result.EvidenceInserted != 1 || result.NewGapsCreated != 1 {
		t.Fatalf("retry: %+v %v", result, err)
	}
	seedMaterializerAnalysis(t, r, "restated", "two", "thread", "Stop renewal", "Updated title", now.Add(time.Hour))
	result, err = analyzer.materializePendingFindings(ctx, "ws-1")
	if err != nil || result.EvidenceInserted != 0 || result.NewGapsCreated != 0 {
		t.Fatalf("same request without embeddings: %+v %v", result, err)
	}
}
