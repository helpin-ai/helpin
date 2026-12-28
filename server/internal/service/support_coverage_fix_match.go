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
	return issue.Corrections[primaryCorrectionIndex(targets)]
}

func primaryCorrectionIndex(targets []ignoredTarget) int {
	primary := slices.IndexFunc(targets, func(t ignoredTarget) bool {
		return t.priority == model.SupportCoverageRecommendationPriorityPrimary
	})
	return max(0, primary)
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
	issue, targets := ignoredIssueDetails(a)
	if len(targets) == 0 {
		return improvementExcerpt(need, 275) + " | " + improvementExcerpt(a.AIFailure, 155)
	}
	idx := primaryCorrectionIndex(targets)
	fix := issue.Corrections[idx]
	var additional []string
	for i, other := range issue.Corrections {
		if i != idx {
			additional = append(additional, improvementExcerpt(other.Change, 42))
		}
	}
	change := improvementExcerpt(fix.Change, 165)
	if len(additional) > 0 {
		change = improvementExcerpt(fix.Change, 100) + " | Also: " + strings.Join(additional, ", ")
	}
	goal := ""
	if outcome := coverageGoal(a); outcome != "" {
		goal = " [" + outcome + "]"
	}
	target := ""
	if fix.Target != "" {
		target = " " + improvementExcerpt(fix.Target, 32)
	}
	return improvementExcerpt(a.CanonicalTitle, 36) + goal + " | " + improvementExcerpt(need, 65) +
		" | Failure: " + improvementExcerpt(a.AIFailure, 56) +
		" | Response: " + improvementExcerpt(a.HumanResolution, 40) + " | " + fix.Type + target + ": " + change
}

func sameCoverageTarget(x, y ignoredTarget) bool {
	if x.kind != y.kind || x.surface != y.surface {
		return false
	}
	if x.id != "" || y.id != "" {
		return x.id == y.id
	}
	return strings.TrimSuffix(x.url, "/") == strings.TrimSuffix(y.url, "/")
}

// For open work, an extra step on the same target can be part of the same
// change. Never drop a second primary, a different operation or another
// named target. Resolutions and ignores retain their stricter comparisons.
func compatibleOpenCoverageFixes(a, b model.SupportCoverageConversationAnalysis) bool {
	if conflictingCoverageGoals(a, b) || conflictingCoverageCauses(a, b) {
		return false
	}
	if compatibleCoverageTargets(a, b) {
		return true
	}
	primary := func(a model.SupportCoverageConversationAnalysis) (ignoredTarget, bool) {
		issue, targets := ignoredIssueDetails(a)
		i := slices.IndexFunc(targets, func(t ignoredTarget) bool { return t.priority == "primary" })
		if i < 0 {
			return ignoredTarget{}, false
		}
		for j, t := range targets {
			if i == j {
				continue
			}
			if t.priority != "secondary" || !sameCoverageTarget(t, targets[i]) {
				return ignoredTarget{}, false
			}
			if t.id == "" && t.url == "" && (issue.Corrections[j].Target == "" ||
				!strings.EqualFold(issue.Corrections[j].Target, issue.Corrections[i].Target)) {
				return ignoredTarget{}, false
			}
		}
		return targets[i], true
	}
	x, ok := primary(a)
	y, valid := primary(b)
	return ok && valid && sameCoverageTarget(x, y)
}

// Open reports may describe the same article using different URLs or list
// secondary fixes in another order. Distinct actions or named targets stay
// separate. Ignore decisions continue to use their own stricter comparison.
func compatibleCoverageFixes(a, b model.SupportCoverageConversationAnalysis) bool {
	return !conflictingCoverageGoals(a, b) && !conflictingCoverageCauses(a, b) && compatibleCoverageTargets(a, b)
}

func compatibleCoverageTargets(a, b model.SupportCoverageConversationAnalysis) bool {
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
			return x.priority == y.priority && sameCoverageTarget(x, y)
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
func (s *SupportCoverageDailyAnalyzer) coverageFixCandidates(ctx context.Context, ws string, a model.SupportCoverageConversationAnalysis, near []scoredCoverageGap, open bool) ([]coverageNeedCandidate, error) {
	compatible := compatibleCoverageFixes
	if open {
		compatible = compatibleOpenCoverageFixes
	}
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
			if !compatible(a, origin) {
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
