package service

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

const (
	coverageRebuildPageSize   = 128
	coverageRebuildSliceSize  = 6 * coverageRebuildPageSize
	coverageRebuildBlockLimit = 40
)

// Bound both new embeddings and cross-page comparisons. An interrupted
// cross-page pass continues from its last committed earlier ID.
func (s *SupportCoverageClusterRebuildService) rebuildBlocks(ctx context.Context, job *repository.CoverageRebuildJob, run *model.SupportCoverageClusterRebuildRun, summary *coverageClusterEmbeddingSummary) (int, error) {
	forest, err := s.rebuildForest(ctx, job.WorkspaceID)
	if err != nil {
		return 0, err
	}
	started := 0
	for range coverageRebuildBlockLimit {
		if time.Since(run.StartedAt) >= 90*time.Second {
			break
		}
		block, err := s.coverageRepo.NextCoverageRebuildBlock(ctx, job, run.StartedAt, coverageRebuildPageSize)
		if err != nil {
			return 0, err
		}
		if len(block.IDs) == 0 || (!block.Cross && started >= coverageRebuildSliceSize) {
			break
		}
		if !block.Cross {
			started += len(block.IDs)
		}
		if err := s.rebuildBlock(ctx, job, run.ID, block, forest, summary); err != nil {
			return 0, err
		}
	}
	if summary.missing > 0 && summary.candidatesUsed == 0 {
		summary.errMessage = "no usable embeddings for duplicate comparison"
		return 0, fmt.Errorf("%w: %s", errCoverageRebuildEmbeddings, summary.errMessage)
	}
	return forest.clusters(), nil
}

func (s *SupportCoverageClusterRebuildService) rebuildBlock(ctx context.Context, job *repository.CoverageRebuildJob, runID string, block repository.CoverageRebuildBlock, forest *coverageRebuildForest, summary *coverageClusterEmbeddingSummary) error {
	ids := append(block.IDs, block.Earlier...)
	items, err := s.coverageRepo.OpenGapsForPairs(ctx, job.WorkspaceID, ids)
	if err != nil {
		return err
	}
	live := make(map[string]coverageClusterCandidate, len(items))
	candidates := make([]coverageClusterCandidate, 0, len(items))
	for _, item := range items {
		candidate := coverageClusterCandidate{Gap: item, Text: coverageGapEmbeddingText(item), Embedding: coverageParseVectorLiteral(item.Embedding), NormalizedNeed: normalizeForCluster(item.CustomerNeedText)}
		live[item.ID] = candidate
		candidates = append(candidates, candidate)
	}
	var obsolete, missing []string
	for _, id := range ids {
		if _, ok := live[id]; !ok {
			obsolete = append(obsolete, id)
		}
	}
	var prepared coverageClusterEmbeddingSummary
	var providerErr error
	if !block.Cross {
		prepared, providerErr = s.ensureGapEmbeddings(ctx, candidates)
	}
	earlier := make(map[string]bool, len(block.Earlier))
	for _, id := range block.Earlier {
		earlier[id] = true
	}
	var left, right []coverageClusterCandidate
	for _, candidate := range candidates {
		if len(candidate.Embedding) == 0 || (block.Cross && !candidate.hasCurrentEmbedding(coverageEmbeddingModel(s.embeddingModel), coverageEmbeddingTextHash(candidate.Text))) {
			missing = append(missing, candidate.Gap.ID)
			continue
		}
		if earlier[candidate.Gap.ID] {
			right = append(right, candidate)
		} else {
			left = append(left, candidate)
		}
	}
	suggestions := forest.suggestions(job.WorkspaceID, runID, left, right, block.Cross)
	err = s.coverageRepo.WithRebuildLease(ctx, job, func(repo *repository.SupportCoverageRepository) error {
		// Recheck the live inbox, text and version after remote calls and before
		// writing any results. A changed page retries from its previous position.
		if prepared.created > 0 || len(suggestions) > 0 {
			current, err := repo.OpenGapsForPairs(ctx, job.WorkspaceID, ids)
			if err != nil {
				return err
			}
			if len(current) != len(live) {
				return fmt.Errorf("coverage rebuild eligibility changed")
			}
			for _, item := range current {
				before, ok := live[item.ID]
				if !ok || before.Gap.PairAudience != item.PairAudience || !before.Gap.UpdatedAt.Equal(item.UpdatedAt) ||
					before.Text != coverageGapEmbeddingText(item) || !sameOptionalString(before.Gap.RelatedArticleID, item.RelatedArticleID) ||
					before.Gap.GapKind != item.GapKind || before.Gap.GapCategory != item.GapCategory {
					return fmt.Errorf("coverage rebuild candidate changed")
				}
			}
		}
		for _, c := range candidates {
			if !c.NeedsSave {
				continue
			}
			g := c.Gap
			if err := repo.UpdateGapEmbedding(ctx, g.ID, g.Embedding, g.EmbeddingProvider, g.EmbeddingModel, g.EmbeddingVersion, g.EmbeddingDimensions, g.EmbeddingTextHash, *g.EmbeddingUpdatedAt); err != nil {
				return err
			}
		}
		if !block.Cross {
			keys := make([]repository.CoverageRebuildKey, 0, len(candidates))
			for _, candidate := range candidates {
				keys = append(keys, job.Policy.Key(candidate.Gap, candidate.NormalizedNeed))
			}
			if err := repo.StoreCoverageRebuildKeys(ctx, keys); err != nil {
				return err
			}
		}
		for i := range suggestions {
			if _, err := repo.UpsertMergeSuggestion(ctx, &suggestions[i]); err != nil {
				return err
			}
		}
		return repo.AdvanceCoverageRebuild(ctx, job, block, missing, obsolete, time.Now().UTC())
	})
	if err != nil {
		return err
	}
	summary.created += prepared.created
	if providerErr != nil {
		summary.errMessage = prepared.errMessage
		return fmt.Errorf("%w: %w", errCoverageRebuildEmbeddings, providerErr)
	}
	// Malformed vectors on one page do not block healthy later pages.
	if !block.Cross {
		summary.missing += len(missing)
		summary.candidatesUsed += len(left)
	}
	return nil
}

// The forest carries only IDs and decisions across blocks. Reconstruct it
// from live pending links on resume, including links awaiting human review.
type coverageRebuildForest struct {
	roots     map[string]string
	members   map[string][]string
	decisions map[string]model.SupportCoverageGapPairDecision
	blocked   map[string]map[string]bool
}

func (s *SupportCoverageClusterRebuildService) rebuildForest(ctx context.Context, ws string) (*coverageRebuildForest, error) {
	decisions, err := s.coverageRepo.ListKeepSeparatePairDecisions(ctx, ws)
	if err != nil {
		return nil, err
	}
	edges, err := s.coverageRepo.ListCoverageRebuildEdges(ctx, ws)
	if err != nil {
		return nil, err
	}
	f := &coverageRebuildForest{roots: map[string]string{}, members: map[string][]string{}, decisions: map[string]model.SupportCoverageGapPairDecision{}, blocked: map[string]map[string]bool{}}
	for _, edge := range edges {
		f.join(edge.SourceGapID, edge.TargetGapID)
	}
	for _, d := range decisions {
		f.decisions[d.PairKey] = d
		coverageClusterAddCannotLink(f.blocked, d.GapAID, d.GapBID)
	}
	return f, nil
}

func (f *coverageRebuildForest) join(left, right string) bool {
	for _, id := range []string{left, right} {
		if f.roots[id] == "" {
			f.roots[id] = id
			f.members[id] = []string{id}
		}
	}
	a, b := f.roots[left], f.roots[right]
	if a == b {
		return false
	}
	if len(f.members[a]) < len(f.members[b]) {
		a, b = b, a
	}
	for _, member := range f.members[b] {
		for blocked := range f.blocked[member] {
			if f.roots[blocked] == a {
				return false
			}
		}
	}
	for _, member := range f.members[b] {
		f.roots[member] = a
	}
	f.members[a] = append(f.members[a], f.members[b]...)
	delete(f.members, b)
	return true
}

func (f *coverageRebuildForest) clusters() int {
	count := 0
	for _, members := range f.members {
		if len(members) > 1 {
			count++
		}
	}
	return count
}

// Score each unordered pair exactly once in a stable sweep. For each
// block prefer the strongest direct links without inferring a match
// between two items that merely share a neighbor.
func (f *coverageRebuildForest) suggestions(ws, runID string, left, right []coverageClusterCandidate, cross bool) []model.SupportCoverageGapMergeSuggestion {
	if !cross {
		right = left
	}
	var pairs []coverageClusterScoredPair
	for i, a := range left {
		first := 0
		if !cross {
			first = i + 1
		}
		for j := first; j < len(right); j++ {
			b := right[j]
			if a.Gap.PairAudience != b.Gap.PairAudience || !coverageClusterCompatible(a.Gap, b.Gap) {
				continue
			}
			score := coverageClusterSimilarity(a, b)
			if score < coverageClusterSuggestThresholdFor(a, b) {
				continue
			}
			key := repository.CoverageGapPairKey(a.Gap.ID, b.Gap.ID)
			if d, ok := f.decisions[key]; ok {
				if d.DecidedBy != nil || !coverageClusterDecisionIsStale(d, a, b, score) {
					continue
				}
				delete(f.blocked[a.Gap.ID], b.Gap.ID)
				delete(f.blocked[b.Gap.ID], a.Gap.ID)
			}
			pairs = append(pairs, coverageClusterScoredPair{left: i, right: j, score: score, pairKey: key})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].score == pairs[j].score {
			return pairs[i].pairKey < pairs[j].pairKey
		}
		return pairs[i].score > pairs[j].score
	})
	var out []model.SupportCoverageGapMergeSuggestion
	for _, pair := range pairs {
		a, b := left[pair.left].Gap, right[pair.right].Gap
		if !f.join(a.ID, b.ID) {
			continue
		}
		target, source := chooseCoverageClusterPrimary(a, b)
		metadata, _ := json.Marshal(map[string]any{"left_title": a.Title, "right_title": b.Title, "similarity_basis": "direct_pair"})
		out = append(out, model.SupportCoverageGapMergeSuggestion{
			WorkspaceID: ws, RunID: &runID, SourceGapID: source.ID, TargetGapID: target.ID,
			Status: model.SupportCoverageMergeSuggestionStatusPending, SimilarityScore: pair.score,
			Reason: coverageClusterReason(pair.score, target, source), CombinedEvidenceCount: a.EvidenceCount + b.EvidenceCount, Metadata: metadata,
		})
	}
	return out
}
