package service

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/model"
)

func primaryCoverageCorrection(a model.SupportCoverageConversationAnalysis) ignoredCorrection {
	issue, targets := ignoredIssueDetails(a)
	if len(targets) == 0 {
		return ignoredCorrection{}
	}
	primary := slices.IndexFunc(targets, func(t ignoredTarget) bool {
		return t.priority == model.SupportCoverageRecommendationPriorityPrimary
	})
	if primary < 0 {
		primary = 0
	}
	return issue.Corrections[primary]
}

// An exact corrective action is a retrieval hint only. The same change can
// be recommended for different issues and must still pass the matching judge.
func coverageCorrectionKey(a model.SupportCoverageConversationAnalysis) string {
	fix := primaryCoverageCorrection(a)
	change := strings.TrimRight(coverageNormalizeEmbeddingText(fix.Change), ".。")
	if change == "" {
		return ""
	}
	return coverageEmbeddingTextHash(fix.Type + "\x00" + change)
}

func sameProposedCorrection(key string, metadata json.RawMessage) bool {
	var data struct {
		CorrectionKey string `json:"correction_key"`
	}
	return key != "" && json.Unmarshal(metadata, &data) == nil && key == data.CorrectionKey
}

// Include the failure and the primary correction in both chronological and
// daily comparisons. Keep the payload within the existing judge's 450 runes.
func coverageFixDescription(a model.SupportCoverageConversationAnalysis) string {
	need := firstNonEmptyCoverageString(a.CustomerNeed, a.CanonicalTitle)
	fix := primaryCoverageCorrection(a)
	if fix.Change == "" {
		return improvementExcerpt(need, 275) + " | " + improvementExcerpt(a.AIFailure, 155)
	}
	return improvementExcerpt(need, 122) + " | Failure: " + improvementExcerpt(a.AIFailure, 98) +
		" | " + fix.Type + ": " + improvementExcerpt(fix.Change, 160)
}

// Open reports may describe the same article using different URLs or list
// secondary fixes in another order. Distinct actions or named targets stay
// separate. Ignore decisions continue to use their own stricter comparison.
func compatibleCoverageFixes(a, b model.SupportCoverageConversationAnalysis) bool {
	if a.PrimaryRecommendationType != b.PrimaryRecommendationType {
		return false
	}
	_, left := ignoredIssueDetails(a)
	_, right := ignoredIssueDetails(b)
	if len(left) == 0 || len(right) == 0 {
		return a.PrimaryRecommendationType == "" && len(left) == len(right)
	}
	if len(left) != len(right) {
		return false
	}
	for _, x := range left {
		index := slices.IndexFunc(right, func(y ignoredTarget) bool {
			if x.kind != y.kind || x.surface != y.surface || x.priority != y.priority {
				return false
			}
			if x.id != "" || y.id != "" {
				return x.id == y.id
			}
			return strings.TrimSuffix(x.url, "/") == strings.TrimSuffix(y.url, "/")
		})
		if index < 0 {
			return false
		}
		right = slices.Delete(right, index, index+1)
	}
	return true
}

// Read the original correction once per shortlist. Older items without a
// recorded primary analysis retain the existing need-based comparison.
func (s *SupportCoverageDailyAnalyzer) coverageFixCandidates(ctx context.Context, ws string, a model.SupportCoverageConversationAnalysis, near []scoredCoverageGap) ([]coverageNeedCandidate, error) {
	var ids []string
	for _, c := range near {
		if a.PrimaryRecommendationType != "" && len(c.gap.Metadata) > 0 {
			ids = append(ids, c.gap.ID)
		}
	}
	byID := make(map[string]model.SupportCoverageConversationAnalysis)
	if len(ids) != 0 {
		origins, err := s.coverageRepo.ObservationOrigins(ctx, ws, ids)
		if err != nil {
			return nil, err
		}
		for _, origin := range origins {
			byID[derefString(origin.GapID)] = origin
		}
	}
	options := make([]coverageNeedCandidate, 0, coverageJudgeMaxCandidates)
	for _, c := range near {
		need := coverageGapNeedText(c.gap)
		if origin, ok := byID[c.gap.ID]; ok {
			if !compatibleCoverageFixes(a, origin) {
				continue
			}
			need = coverageFixDescription(origin)
		}
		options = append(options, coverageNeedCandidate{ID: c.gap.ID, Need: need})
		if len(options) == coverageJudgeMaxCandidates {
			break
		}
	}
	return options, nil
}
