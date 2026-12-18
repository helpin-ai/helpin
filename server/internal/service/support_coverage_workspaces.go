package service

import (
	"context"
	"slices"
	"time"

	"github.com/helpin-ai/helpin/server/internal/temporalapp"
)

// ListWorkspacesForDailyAnalysis returns the full list for direct callers.
// The scheduled workflow walks these pages separately to bound its history.
func (s *SupportCoverageDailyAnalyzer) ListWorkspacesForDailyAnalysis(ctx context.Context) ([]string, error) {
	var ids []string
	end := time.Now().UTC()
	for after := ""; ; {
		page, err := s.ListCoverageWorkspacePage(ctx, end, after)
		if err != nil {
			return nil, err
		}
		ids = append(ids, page.IDs...)
		if page.Next == "" {
			return ids, nil
		}
		after = page.Next
	}
}

// ListCoverageWorkspacePage merges ID-ordered sources before applying
// the page boundary. Recent activity must not crowd pending work out.
func (s *SupportCoverageDailyAnalyzer) ListCoverageWorkspacePage(ctx context.Context, end time.Time, after string) (temporalapp.CoverageWorkspacePage, error) {
	var page temporalapp.CoverageWorkspacePage
	if s == nil {
		return page, nil
	}
	const take = coverageAnalysisWorkspaceLimit + 1
	var ids []string
	if s.conversationRepo != nil {
		until := end.Add(-coverageAnalysisSettleDelay)
		recent, err := s.conversationRepo.ListWorkspacesForCoverageAnalysisCandidates(
			ctx, until.Add(-coverageAnalysisBootstrapWindow), until, after, take,
		)
		if err != nil {
			return page, err
		}
		ids = recent
	}
	if s.coverageV2Repo != nil {
		queued, err := s.coverageV2Repo.ListQueuedWorkspacesAfter(ctx, after, end, take)
		if err != nil {
			return page, err
		}
		ids = append(ids, queued...)
	}
	if s.analysisRepo != nil && s.coverageRepo != nil {
		unlinked, err := s.analysisRepo.ListUnmaterializedWorkspacesAfter(ctx, after, coverageGapMinConfidence, take)
		if err != nil {
			return page, err
		}
		ids = append(ids, unlinked...)
	}
	if s.coverageRepo != nil && s.duplicateChecker != nil {
		pairs, err := s.coverageRepo.ListDuePairWorkspacesAfter(ctx, after, end, take)
		if err != nil {
			return page, err
		}
		ids = append(ids, pairs...)
		rebuilds, err := s.coverageRepo.ListDueRebuildWorkspacesAfter(ctx, after, end, take)
		if err != nil {
			return page, err
		}
		ids = append(ids, rebuilds...)
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	// Advance over the raw page even if every workspace opted out.
	if len(ids) > coverageAnalysisWorkspaceLimit {
		ids = ids[:coverageAnalysisWorkspaceLimit]
		page.Next = ids[len(ids)-1]
	}
	for _, id := range ids {
		if id != "" && (s.rolloutPolicy == nil || s.rolloutPolicy.CaptureEnabled(id)) {
			page.IDs = append(page.IDs, id)
		}
	}
	return page, nil
}
