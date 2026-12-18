package service

import (
	"context"
	"errors"
	"log/slog"
)

// coverageDuplicateChecker groups near-duplicate gaps.
type coverageDuplicateChecker interface {
	ProcessPendingPairs(ctx context.Context, workspaceID string) (*SupportCoverageClusterRebuildResult, error)
	RebuildScheduled(ctx context.Context, workspaceID string, start bool) (*SupportCoverageClusterRebuildResult, error)
}

// SetDuplicateChecker runs the duplicate check after each analysis that adds
// gaps and drains queued pairs independently of new findings.
func (s *SupportCoverageDailyAnalyzer) SetDuplicateChecker(checker coverageDuplicateChecker) *SupportCoverageDailyAnalyzer {
	if s != nil {
		s.duplicateChecker = checker
	}
	return s
}

// checkDuplicatesAfterRun never fails the analysis run; a failed check is
// retried after the next run or by a manual check.
func (s *SupportCoverageDailyAnalyzer) checkDuplicatesAfterRun(ctx context.Context, workspaceID string, materialized *CoverageMaterializationResult) {
	if s.duplicateChecker == nil || materialized == nil {
		return
	}
	start := materialized.FindingsScanned > 0 || materialized.NewGapsCreated > 0 || materialized.EvidenceInserted > 0 || coverageReanalysisRequest(ctx) != ""
	result, err := s.duplicateChecker.RebuildScheduled(ctx, workspaceID, start)
	// Already queued candidates do not require new embeddings.
	if errors.Is(err, errCoverageRebuildEmbeddings) && ctx.Err() == nil {
		slog.WarnContext(ctx, "coverage embedding check failed, processing queued pairs", "workspace_id", workspaceID)
		result, err = s.duplicateChecker.ProcessPendingPairs(ctx, workspaceID)
	}
	if err != nil {
		slog.WarnContext(ctx, "coverage duplicate check after analysis failed", "workspace_id", workspaceID, "error", err)
		return
	}
	slog.InfoContext(ctx, "coverage duplicate check after analysis", "workspace_id", workspaceID,
		"queue", result.Queue, "merged", result.AutoMerged, "kept_separate", result.KeptSeparate, "left_for_review", result.SuggestionsCreated)
}
