package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/aipolicy"
	"github.com/helpin-ai/helpin/server/internal/llm"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

const (
	coverageMergeSettleLimit              = 300
	coverageClusterEmbeddingSuggest       = 0.72
	coverageClusterEmbeddingResurface     = 0.88
	coverageClusterCreationDedupeLimit    = 200
	coverageClusterDecisionResurfaceDelta = 0.05
)

var errCoverageRebuildEmbeddings = errors.New("coverage duplicate check could not prepare embeddings")

type SupportCoverageClusterRebuildService struct {
	coverageRepo   *repository.SupportCoverageRepository
	embedder       llm.EmbeddingProvider
	embeddingModel string
	judge          *coverageNeedJudge
}

type CoveragePairProgress struct {
	Attempted int `json:"attempted"`
	Decided   int `json:"decided"`
	Deferred  int `json:"deferred"`
	Stale     int `json:"stale"`
	Failed    int `json:"failed"`
	Eligible  int `json:"eligible"`
}
type SupportCoverageClusterRebuildResult struct {
	Progress           *repository.CoverageRebuildProgress `json:"progress,omitempty"`
	Queue              CoveragePairProgress                `json:"queue"`
	RunID              string                              `json:"run_id"`
	Status             string                              `json:"status"`
	GapsScanned        int                                 `json:"gaps_scanned"`
	ClustersFound      int                                 `json:"clusters_found"`
	AutoMerged         int                                 `json:"auto_merged"`
	KeptSeparate       int                                 `json:"kept_separate"`
	SuggestionsCreated int                                 `json:"suggestions_created"`
	Skipped            int                                 `json:"skipped"`
	EmbeddingStatus    string                              `json:"embedding_status"`
	EmbeddingError     string                              `json:"embedding_error,omitempty"`
	EmbeddingsCreated  int                                 `json:"embeddings_created"`
	MissingEmbeddings  int                                 `json:"missing_embeddings"`
	StartedAt          time.Time                           `json:"started_at"`
	CompletedAt        *time.Time                          `json:"completed_at,omitempty"`
}

type coverageClusterCandidate struct {
	Gap            model.SupportCoverageGapListItem
	Text           string
	Embedding      []float32
	NeedsSave      bool
	NormalizedNeed string
}

type coverageClusterScoredPair struct {
	left    int
	right   int
	score   float64
	pairKey string
}

type coverageClusterEmbeddingSummary struct {
	status         string
	errMessage     string
	created        int
	missing        int
	candidatesUsed int
	progress       *repository.CoverageRebuildProgress
}

func NewSupportCoverageClusterRebuildService(coverageRepo *repository.SupportCoverageRepository, embedder llm.EmbeddingProvider, embeddingModel string) *SupportCoverageClusterRebuildService {
	return &SupportCoverageClusterRebuildService{
		coverageRepo:   coverageRepo,
		embedder:       embedder,
		embeddingModel: strings.TrimSpace(embeddingModel),
	}
}

// SetNeedJudge enables a bounded pass over pending suggestions. A positive
// model verdict always requires review before any existing records are moved.
func (s *SupportCoverageClusterRebuildService) SetNeedJudge(llmProvider llm.Provider) *SupportCoverageClusterRebuildService {
	if s != nil && llmProvider != nil {
		s.judge = &coverageNeedJudge{llmProvider: llmProvider}
	}
	return s
}

func (s *SupportCoverageClusterRebuildService) rebuildPolicy() repository.CoverageRebuildPolicy {
	return repository.CoverageRebuildPolicy{
		Version:           "coverage-matches-v1/" + coverageEmbeddingProviderName + "/" + coverageEmbeddingModel(s.embeddingModel) + "/" + coverageGapEmbeddingVersion,
		MinimumSimilarity: coverageClusterEmbeddingSuggest,
	}
}

func (s *SupportCoverageClusterRebuildService) RebuildWorkspace(ctx context.Context, workspaceID string) (*SupportCoverageClusterRebuildResult, error) {
	return s.rebuildWorkspace(ctx, workspaceID, true, true)
}

func (s *SupportCoverageClusterRebuildService) RebuildScheduled(ctx context.Context, workspaceID string, start bool) (*SupportCoverageClusterRebuildResult, error) {
	return s.rebuildWorkspace(ctx, workspaceID, start, false)
}

func (s *SupportCoverageClusterRebuildService) rebuildWorkspace(ctx context.Context, workspaceID string, start, manual bool) (_ *SupportCoverageClusterRebuildResult, runErr error) {
	if s == nil || s.coverageRepo == nil {
		return nil, fmt.Errorf("coverage cluster rebuild service is not configured")
	}
	if strings.TrimSpace(workspaceID) == "" {
		return nil, fmt.Errorf("workspace_id is required")
	}
	now := time.Now().UTC()
	job, err := s.coverageRepo.ClaimCoverageRebuild(ctx, workspaceID, start, manual, now, s.rebuildPolicy())
	if err != nil {
		return nil, err
	}
	if job == nil {
		return s.ProcessPendingPairs(ctx, workspaceID)
	}
	run := &model.SupportCoverageClusterRebuildRun{
		WorkspaceID: workspaceID,
		Status:      model.SupportCoverageClusterRebuildStatusRunning,
		StartedAt:   now,
		Metadata:    []byte("{}"),
	}
	summary := coverageClusterEmbeddingSummary{status: "complete"}
	// A cancelled request must release its lease too. A crashed worker's
	// position is recoverable after the lease expires.
	defer func() {
		if runErr == nil || summary.progress != nil {
			return
		}
		clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		progress, err := s.coverageRepo.FinishCoverageRebuild(clean, job, true, nil)
		if err == nil {
			summary.progress = &progress
			summary.candidatesUsed = progress.Checked
			summary.missing = progress.Waiting + progress.Exhausted
		} else {
			runErr = errors.Join(runErr, err)
		}
		if run.ID != "" {
			if err := s.coverageRepo.FailClusterRebuildRunWithMetadata(clean, run.ID, runErr, coverageClusterRunMetadata(summary)); err != nil {
				runErr = errors.Join(runErr, err)
			}
		}
	}()
	if err := s.coverageRepo.CreateClusterRebuildRun(ctx, run); err != nil {
		return nil, err
	}

	result := &SupportCoverageClusterRebuildResult{
		RunID:           run.ID,
		Status:          model.SupportCoverageClusterRebuildStatusRunning,
		EmbeddingStatus: "unavailable",
		StartedAt:       now,
	}

	clusters, err := s.rebuildBlocks(ctx, job, run, &summary)
	if err != nil && !errors.Is(err, errCoverageRebuildEmbeddings) {
		return nil, err
	}
	result.ClustersFound = clusters
	if err == nil {
		processed, queueErr := s.ProcessPendingPairs(ctx, workspaceID)
		if queueErr != nil {
			return nil, queueErr
		}
		result.Queue = processed.Queue
		result.KeptSeparate = processed.KeptSeparate
		pending, countErr := s.coverageRepo.CountPendingMergeSuggestions(ctx, workspaceID)
		if countErr != nil {
			return nil, countErr
		}
		result.SuggestionsCreated = int(pending)
	}
	progress, finishErr := s.coverageRepo.FinishCoverageRebuild(ctx, job, false, func(repo *repository.SupportCoverageRepository, p repository.CoverageRebuildProgress) error {
		receipt := summary
		receipt.progress = &p
		receipt.candidatesUsed = p.Checked
		receipt.missing = p.Waiting + p.Exhausted
		if err != nil {
			receipt.status = "failed"
			return repo.FailClusterRebuildRunWithMetadata(ctx, run.ID, err, coverageClusterRunMetadata(receipt))
		}
		if receipt.missing > 0 {
			receipt.status = "partial"
		}
		result.Progress = &p
		result.GapsScanned = p.Checked + receipt.missing
		result.Skipped = receipt.missing
		result.EmbeddingStatus = receipt.status
		result.EmbeddingsCreated = receipt.created
		result.MissingEmbeddings = receipt.missing
		completedAt := time.Now().UTC()
		result.CompletedAt = &completedAt
		result.Status = model.SupportCoverageClusterRebuildStatusCompleted
		metadata := coverageClusterRunMetadata(receipt, result.Queue)
		return repo.CompleteClusterRebuildRun(ctx, run.ID, result.GapsScanned, result.ClustersFound, result.AutoMerged, result.SuggestionsCreated, result.Skipped, metadata)
	})
	if finishErr != nil {
		return nil, finishErr
	}
	summary.progress = &progress
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ProcessPendingPairs runs independently of extraction and embedding success.
// A slow provider cannot turn a daily run into an unbounded queue drain.
func (s *SupportCoverageClusterRebuildService) ProcessPendingPairs(ctx context.Context, workspaceID string) (*SupportCoverageClusterRebuildResult, error) {
	result := &SupportCoverageClusterRebuildResult{}
	if s == nil || s.coverageRepo == nil || workspaceID == "" {
		return result, fmt.Errorf("coverage queue is not configured")
	}
	stale, err := s.coverageRepo.RetireStalePairs(ctx, workspaceID)
	if err != nil {
		return result, err
	}
	result.Queue.Stale = int(stale)
	budget, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	for s.judge.available() && result.Queue.Attempted < coverageMergeSettleLimit && budget.Err() == nil {
		pair, err := s.coverageRepo.ClaimCoveragePair(budget, workspaceID, time.Now().UTC())
		if err != nil {
			return result, err
		}
		if pair == nil {
			break
		}
		result.Queue.Attempted++
		verdict, err := s.judgePair(budget, workspaceID, pair)
		if err != nil || !verdict.Decided || verdict.MatchID != "" {
			technical := err != nil
			if technical {
				result.Queue.Failed++
			} else {
				result.Queue.Deferred++
			}
			if err := s.coverageRepo.DeferCoveragePair(ctx, *pair, technical); err != nil && !errors.Is(err, repository.ErrCoveragePairLeaseLost) {
				return result, err
			}
			if technical && result.Queue.Failed >= 3 {
				break
			}
			continue
		}
		if err := s.coverageRepo.ResolveCoveragePair(ctx, workspaceID, pair.ID, "", pair, false); err != nil {
			if errors.Is(err, repository.ErrCoveragePairLeaseLost) {
				result.Queue.Stale++
				continue
			}
			return result, err
		}
		result.Queue.Decided++
		result.KeptSeparate++
	}
	remaining, err := s.coverageRepo.CountReadyPairs(ctx, workspaceID)
	if err != nil {
		return result, err
	}
	result.Queue.Eligible = int(remaining)
	return result, nil
}

func (s *SupportCoverageClusterRebuildService) judgePair(ctx context.Context, workspaceID string, pair *model.SupportCoverageGapMergeSuggestion) (coverageNeedVerdict, error) {
	items, err := s.coverageRepo.OpenGapsForPairs(ctx, workspaceID, []string{pair.SourceGapID, pair.TargetGapID})
	if err != nil || len(items) != 2 || items[0].PairAudience != items[1].PairAudience {
		return coverageNeedVerdict{}, err
	}
	src, dst := items[0], items[1]
	if src.ID != pair.SourceGapID {
		src, dst = dst, src
	}
	pair.SourceGap, pair.TargetGap = &src.SupportCoverageGap, &dst.SupportCoverageGap
	return s.judge.Match(ctx, workspaceID, pair.ID, coverageGapNeedText(src), []coverageNeedCandidate{{ID: dst.ID, Need: coverageGapNeedText(dst)}})
}

func (s *SupportCoverageClusterRebuildService) LatestRun(ctx context.Context, workspaceID string) (*model.SupportCoverageClusterRebuildRun, error) {
	if s == nil || s.coverageRepo == nil {
		return nil, fmt.Errorf("coverage cluster rebuild service is not configured")
	}
	return s.coverageRepo.LatestClusterRebuildRun(ctx, workspaceID)
}

func (s *SupportCoverageClusterRebuildService) ListMergeSuggestionsForGap(ctx context.Context, workspaceID, gapID string) ([]model.SupportCoverageGapMergeSuggestion, error) {
	if s == nil || s.coverageRepo == nil {
		return nil, fmt.Errorf("coverage cluster rebuild service is not configured")
	}
	return s.coverageRepo.ListMergeSuggestionsForGap(ctx, workspaceID, gapID)
}

func (s *SupportCoverageClusterRebuildService) ApplyMergeSuggestion(ctx context.Context, workspaceID, suggestionID, userID string) error {
	if s == nil || s.coverageRepo == nil {
		return fmt.Errorf("coverage cluster rebuild service is not configured")
	}
	return s.coverageRepo.ResolveCoveragePair(ctx, workspaceID, suggestionID, userID, nil, true)
}

func (s *SupportCoverageClusterRebuildService) DismissMergeSuggestion(ctx context.Context, workspaceID, suggestionID, userID string) error {
	if s == nil || s.coverageRepo == nil {
		return fmt.Errorf("coverage cluster rebuild service is not configured")
	}
	return s.coverageRepo.ResolveCoveragePair(ctx, workspaceID, suggestionID, userID, nil, false)
}

func (s *SupportCoverageClusterRebuildService) ensureGapEmbeddings(ctx context.Context, candidates []coverageClusterCandidate) (coverageClusterEmbeddingSummary, error) {
	summary := coverageClusterEmbeddingSummary{
		status:         "complete",
		candidatesUsed: len(candidates),
	}
	if len(candidates) == 0 {
		return summary, nil
	}
	modelName := coverageEmbeddingModel(s.embeddingModel)
	type pendingGapEmbedding struct {
		index int
		text  string
		hash  string
	}
	pending := []pendingGapEmbedding{}
	for idx := range candidates {
		textHash := coverageEmbeddingTextHash(candidates[idx].Text)
		if textHash == "" {
			candidates[idx].Embedding = nil
			summary.missing++
			continue
		}
		if candidates[idx].hasCurrentEmbedding(modelName, textHash) {
			continue
		}
		candidates[idx].Embedding = nil
		pending = append(pending, pendingGapEmbedding{index: idx, text: candidates[idx].Text, hash: textHash})
	}
	if len(pending) == 0 {
		return summary, nil
	}
	if s == nil || s.embedder == nil {
		summary.status = "failed"
		summary.missing = len(pending)
		summary.errMessage = "embedding provider is not configured"
		return summary, errors.New(summary.errMessage)
	}
	inputs := make([]string, 0, len(pending))
	for _, item := range pending {
		inputs = append(inputs, item.text)
	}
	workspaceID := candidates[pending[0].index].Gap.WorkspaceID
	embedCtx := WithAIUsageMetering(ctx, AIUsageMeteringContext{
		WorkspaceID: workspaceID, ActionKey: aipolicy.ActionSupportCoverageEmbed,
		FeatureKey:     BillingFeatureCoverageGapAnalysis,
		IdempotencyKey: aiUsageIdempotencyKey(workspaceID, "coverage_cluster_rebuild_embed", aiUsageStableHash(strings.Join(inputs, "\n"))),
		Metadata:       map[string]interface{}{"surface": "coverage_cluster_rebuild"},
	})
	resp, err := s.embedder.CreateEmbeddings(embedCtx, llm.EmbeddingRequest{
		Provider: coverageEmbeddingProviderName,
		Model:    modelName,
		Inputs:   inputs,
	})
	if err != nil {
		summary.status = "failed"
		summary.missing = len(pending)
		summary.errMessage = err.Error()
		return summary, fmt.Errorf("embed coverage gaps for cluster rebuild: %w", err)
	}
	if resp == nil || len(resp.Vectors) != len(pending) {
		summary.status = "failed"
		summary.missing = len(pending)
		summary.errMessage = "embedding response did not match candidate count"
		return summary, errors.New(summary.errMessage)
	}
	now := time.Now().UTC()
	for idx, item := range pending {
		vector := resp.Vectors[idx]
		if !validCoverageEmbedding(vector) {
			summary.missing++
			continue
		}
		candidates[item.index].NeedsSave = true
		candidates[item.index].Embedding = vector
		candidates[item.index].Gap.Embedding = coverageVectorLiteral(vector)
		candidates[item.index].Gap.EmbeddingProvider = coverageEmbeddingProviderName
		candidates[item.index].Gap.EmbeddingModel = modelName
		candidates[item.index].Gap.EmbeddingVersion = coverageGapEmbeddingVersion
		candidates[item.index].Gap.EmbeddingDimensions = len(vector)
		candidates[item.index].Gap.EmbeddingTextHash = item.hash
		candidates[item.index].Gap.EmbeddingUpdatedAt = &now
		summary.created++
	}
	return summary, nil
}

func coverageClusterDecisionIsStale(decision model.SupportCoverageGapPairDecision, a, b coverageClusterCandidate, score float64) bool {
	currentHashes := map[string]string{
		a.Gap.ID: a.Gap.EmbeddingTextHash,
		b.Gap.ID: b.Gap.EmbeddingTextHash,
	}
	leftChanged := currentHashes[decision.GapAID] != decision.GapATextHash
	rightChanged := currentHashes[decision.GapBID] != decision.GapBTextHash
	if !leftChanged && !rightChanged {
		return false
	}
	if score >= decision.SimilarityAtDecision+coverageClusterDecisionResurfaceDelta {
		return true
	}
	resurfaceThreshold := coverageClusterResurfaceThresholdFor(a, b)
	return score >= resurfaceThreshold && decision.SimilarityAtDecision < resurfaceThreshold
}

func coverageClusterAddCannotLink(cannotLink map[string]map[string]bool, leftID, rightID string) {
	if cannotLink[leftID] == nil {
		cannotLink[leftID] = map[string]bool{}
	}
	if cannotLink[rightID] == nil {
		cannotLink[rightID] = map[string]bool{}
	}
	cannotLink[leftID][rightID] = true
	cannotLink[rightID][leftID] = true
}

func (c coverageClusterCandidate) hasCurrentEmbedding(modelName, hash string) bool {
	g := c.Gap
	return hash != "" && g.EmbeddingProvider == coverageEmbeddingProviderName && g.EmbeddingModel == modelName &&
		g.EmbeddingVersion == coverageGapEmbeddingVersion && g.EmbeddingTextHash == hash &&
		g.EmbeddingDimensions == coverageEmbeddingDimensions && validCoverageEmbedding(c.Embedding)
}

func coverageDisplayGapKind(kind string) string {
	if kind == "policy" {
		return "action"
	}
	if strings.TrimSpace(kind) == "" {
		return "content"
	}
	return strings.TrimSpace(kind)
}

func coverageClusterSimilarity(a, b coverageClusterCandidate) float64 {
	if a.NormalizedNeed != "" && a.NormalizedNeed == b.NormalizedNeed {
		return 1
	}
	if len(a.Embedding) > 0 && len(a.Embedding) == len(b.Embedding) {
		return coverageCosineSimilarity(a.Embedding, b.Embedding)
	}
	return 0
}

func coverageClusterSuggestThresholdFor(a, b coverageClusterCandidate) float64 {
	if coverageClusterUsesEmbeddings(a, b) {
		return coverageClusterEmbeddingSuggest
	}
	return 1.01
}

func coverageClusterResurfaceThresholdFor(a, b coverageClusterCandidate) float64 {
	if coverageClusterUsesEmbeddings(a, b) {
		return coverageClusterEmbeddingResurface
	}
	return 1.01
}

func coverageClusterUsesEmbeddings(a, b coverageClusterCandidate) bool {
	return len(a.Embedding) > 0 && len(a.Embedding) == len(b.Embedding)
}

func coverageClusterRunMetadata(summary coverageClusterEmbeddingSummary, progress ...CoveragePairProgress) json.RawMessage {
	if summary.status == "" {
		summary.status = "complete"
	}
	payload := map[string]any{
		"embedding_status":          summary.status,
		"embeddings_created":        summary.created,
		"missing_embeddings":        summary.missing,
		"vector_candidates_scanned": summary.candidatesUsed,
		"auto_merge_policy":         "review-required",
	}
	if summary.progress != nil {
		payload["progress"] = summary.progress
	}
	if len(progress) > 0 {
		payload["queue"] = progress[0]
	}
	if summary.errMessage != "" {
		payload["embedding_error"] = summary.errMessage
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return data
}

func chooseCoverageClusterPrimary(a, b model.SupportCoverageGapListItem) (model.SupportCoverageGapListItem, model.SupportCoverageGapListItem) {
	if b.EvidenceCount > a.EvidenceCount {
		return b, a
	}
	if b.EvidenceCount == a.EvidenceCount && b.LastSeenAt.After(a.LastSeenAt) {
		return b, a
	}
	return a, b
}

func coverageClusterReason(score float64, a, b model.SupportCoverageGapListItem) string {
	parts := []string{fmt.Sprintf("%.0f%% similar customer need", score*100)}
	if coverageDisplayGapKind(a.GapKind) == coverageDisplayGapKind(b.GapKind) {
		parts = append(parts, "same gap type")
	}
	if a.RelatedArticleID != nil && b.RelatedArticleID != nil && *a.RelatedArticleID == *b.RelatedArticleID {
		parts = append(parts, "same related article")
	}
	sort.Strings(parts[1:])
	return strings.Join(parts, "; ")
}
