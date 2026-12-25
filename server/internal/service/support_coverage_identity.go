package service

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// One primary finding is generated per public lifecycle segment. A rebuild
// can propose a different remedy for that same finding. Only use this shortcut
// for a unique, preserved open item with its original evidence still attached.
// A secondary report must never change the scope of the original decision.
func (s *SupportCoverageDailyAnalyzer) preservedObservation(ctx context.Context, ws string, a model.SupportCoverageConversationAnalysis, candidates []model.SupportCoverageGapListItem) (*model.SupportCoverageGapListItem, error) {
	byID := make(map[string]*model.SupportCoverageGapListItem)
	var ids []string
	for i := range candidates {
		g := &candidates[i]
		var meta struct {
			Split bool `json:"split_review_needed"`
		}
		if g.WorkspaceID != ws || g.Status != model.SupportCoverageGapStatusOpen || json.Unmarshal(g.Metadata, &meta) != nil || meta.Split {
			continue
		}
		ids = append(ids, g.ID)
		byID[g.ID] = g
	}
	if len(ids) == 0 {
		return nil, nil
	}
	origins, err := s.coverageRepo.ObservationOrigins(ctx, ws, ids)
	if err != nil {
		return nil, err
	}
	var match *model.SupportCoverageGapListItem
	var changed []coverageNeedCandidate
	for _, original := range origins {
		if !samePrimaryExchange(a, original) {
			// A paraphrased need and a changed article recommendation
			// otherwise fall outside the normal same-type shortlist.
			if a.PrimaryRecommendationType != original.PrimaryRecommendationType &&
				coverageFixTargetTypes[a.PrimaryRecommendationType] == "docs" &&
				coverageFixTargetTypes[original.PrimaryRecommendationType] == "docs" &&
				comparablePrimaryExchange(a, original) {
				changed = append(changed, coverageNeedCandidate{ID: derefString(original.GapID), Need: coverageFixDescription(original)})
			}
			continue
		}
		if match != nil {
			return nil, nil
		}
		match = byID[derefString(original.GapID)]
	}
	if match == nil && len(changed) == 1 {
		decision, err := s.needJudge().Match(ctx, ws, a.ID, coverageFixDescription(a), changed)
		if err != nil {
			return nil, err
		}
		if decision.Decided && decision.MatchID == changed[0].ID {
			return byID[decision.MatchID], nil
		}
	}
	return match, nil
}

func comparablePrimaryExchange(a, b model.SupportCoverageConversationAnalysis) bool {
	return a.ConversationID != "" && a.ConversationID == b.ConversationID && a.TranscriptHash != "" && a.TranscriptHash == b.TranscriptHash &&
		coverageGapSemanticFamily(a.GapKind, a.GapCategory) == coverageGapSemanticFamily(b.GapKind, b.GapCategory) &&
		!conflictingCoverageGoals(a, b) && !independentCoverageCorrection(a, b)
}

func samePrimaryExchange(a, b model.SupportCoverageConversationAnalysis) bool {
	if !comparablePrimaryExchange(a, b) {
		return false
	}
	need := coverageNormalizeEmbeddingText(a.CustomerNeed)
	old := coverageNormalizeEmbeddingText(b.CustomerNeed)
	if need == "" || old == "" {
		return false
	}
	if need == old {
		return true
	}
	title := coverageNormalizeEmbeddingText(a.CanonicalTitle)
	if title != "" && title == coverageNormalizeEmbeddingText(b.CanonicalTitle) && similarExchangeText(need, old, 0.5) {
		return true
	}
	return similarExchangeText(need, old, 0.8) && similarExchangeText(title, b.CanonicalTitle, 0.5)
}

// Keep non-Latin words when measuring overlap. Require at least two
// meaningful terms so a shared product name cannot decide a match.
func similarExchangeText(a, b string, minimum float64) bool {
	left, right := coverageSearchObjectTokens(a).strong, coverageSearchObjectTokens(b).strong
	shared := 0
	for token := range left {
		if right[token] {
			shared++
		}
	}
	return shared >= 2 && float64(shared) >= minimum*float64(len(left)+len(right)-shared)
}

func independentCoverageCorrection(a, b model.SupportCoverageConversationAnalysis) bool {
	if conflictingCoverageCauses(a, b) {
		return true
	}
	_, left := ignoredIssueDetails(a)
	_, right := ignoredIssueDetails(b)
	if len(left) > 1 || len(right) > 1 {
		return !compatibleOpenCoverageFixes(a, b)
	}
	if len(left) == 0 || len(right) == 0 {
		return false
	}
	x, y := left[0], right[0]
	if x.surface != y.surface {
		return true
	}
	if x.id != "" && y.id != "" {
		return x.id != y.id
	}
	return x.url != "" && y.url != "" && !sameCoverageTarget(x, y)
}

// Different failures can have the same customer goal and affect exactly the
// same tool. Granting access, correcting its use and repairing execution
// require separate work. Unknown classifications still go to the judge.
func conflictingCoverageCauses(a, b model.SupportCoverageConversationAnalysis) bool {
	x, y := a.GapCategory, b.GapCategory
	if x == y || x == "" || y == "" || x == model.SupportCoverageGapCategoryUnknown || y == model.SupportCoverageGapCategoryUnknown {
		return false
	}
	for _, kind := range []string{model.SupportCoverageGapCategoryActionFailed, model.SupportCoverageGapCategoryIncorrectData, model.SupportCoverageGapCategoryEvaluation} {
		if x == kind || y == kind {
			return true
		}
	}
	return false
}

// Goals describe the customer's requested outcome. They are distinct from
// the recommended internal change (e.g. granting the AI access to a tool).
var coverageCustomerGoals = []string{"", "explain", "diagnose", "verify", "recover", "create", "change", "cancel", "delete", "refund", "purchase", "request_access", "other"}

func coverageGoal(a model.SupportCoverageConversationAnalysis) string {
	var meta struct {
		Goal string `json:"customer_goal"`
	}
	if json.Unmarshal(a.RawOutput, &meta) != nil || meta.Goal == "other" || !slices.Contains(coverageCustomerGoals, meta.Goal) {
		return ""
	}
	return meta.Goal
}

func conflictingCoverageGoals(a, b model.SupportCoverageConversationAnalysis) bool {
	x, y := coverageGoal(a), coverageGoal(b)
	return x != "" && y != "" && x != y
}
