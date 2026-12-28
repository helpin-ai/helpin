package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/helpin-ai/helpin/server/internal/aipolicy"
	"github.com/helpin-ai/helpin/server/internal/llm"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

type CoverageMaterializationResult struct {
	FindingsScanned       int
	EmbeddingsCreated     int
	ExistingGapAttached   int
	NewGapsCreated        int
	SameRunFindingsMerged int
	EvidenceInserted      int
	AlreadyMaterialized   int
	MissingEmbeddings     int
}

type coverageMaterializedFinding struct {
	Analysis model.SupportCoverageConversationAnalysis
	Text     string
	Vector   []float32
}

// materializePendingFindings turns every analysed gap of the workspace that
// has no gap yet into gap evidence, whichever run produced it.
func (s *SupportCoverageDailyAnalyzer) materializePendingFindings(ctx context.Context, workspaceID string) (*CoverageMaterializationResult, error) {
	if s == nil || s.coverageRepo == nil || s.analysisRepo == nil {
		return nil, fmt.Errorf("coverage materializer dependencies are not configured")
	}
	analyses, err := s.analysisRepo.ListUnmaterializedGapAnalyses(ctx, workspaceID, coverageGapMinConfidence, 1000)
	if err != nil {
		return nil, err
	}
	return s.materializeAnalyses(ctx, workspaceID, analyses)
}

func (s *SupportCoverageDailyAnalyzer) materializeAnalyses(ctx context.Context, workspaceID string, analyses []model.SupportCoverageConversationAnalysis) (*CoverageMaterializationResult, error) {
	result := &CoverageMaterializationResult{}
	result.FindingsScanned = len(analyses)
	if len(analyses) == 0 {
		return result, nil
	}
	for _, a := range analyses {
		if a.WorkspaceID != workspaceID || a.ID == "" || a.ConversationID == "" {
			return nil, fmt.Errorf("invalid coverage finding for workspace")
		}
	}
	sort.SliceStable(analyses, func(i, j int) bool {
		if analyses[i].CreatedAt.Equal(analyses[j].CreatedAt) {
			return analyses[i].ID < analyses[j].ID
		}
		return analyses[i].CreatedAt.Before(analyses[j].CreatedAt)
	})
	findings, err := s.embedMaterializationFindings(ctx, analyses, result)
	if err != nil {
		return nil, err
	}
	newIDs := map[string]bool{}
	touched := map[string]bool{}
	now := time.Now().UTC()
	// Commit one observation at a time. The next finding sees exactly the
	// same candidate set it would have seen at the start of the next run.
	for _, finding := range findings {
		var link repository.CoverageObservationLink
		for attempt := 0; attempt < 3; attempt++ {
			link, err = s.materializeFinding(ctx, workspaceID, finding, now)
			if !errors.Is(err, repository.ErrCoverageCandidatesChanged) {
				break
			}
		}
		if err != nil {
			return nil, err
		}
		switch {
		case link.Created:
			newIDs[link.Gap.ID] = true
			result.NewGapsCreated++
		case newIDs[link.Gap.ID]:
			result.SameRunFindingsMerged++
		default:
			result.ExistingGapAttached++
		}
		if link.Inserted {
			result.EvidenceInserted++
		} else {
			result.AlreadyMaterialized++
		}
		if link.Gap.Status == model.SupportCoverageGapStatusOpen {
			if link.Inserted || coverageReanalysisRequest(ctx) != "" {
				if err := s.applyMaterializedGapKnowledgeMatch(ctx, workspaceID, link.Gap.ID, finding, now); err != nil {
					return nil, err
				}
			}
			touched[link.Gap.ID] = true
		}
	}
	for id := range touched {
		if err := s.flagPotentialOverAttachment(ctx, workspaceID, id); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func (s *SupportCoverageDailyAnalyzer) materializeFinding(ctx context.Context, workspaceID string, finding coverageMaterializedFinding, now time.Time) (repository.CoverageObservationLink, error) {
	var none repository.CoverageObservationLink
	a := finding.Analysis
	version, err := s.coverageRepo.ObservationVersion(ctx, workspaceID)
	if err != nil {
		return none, err
	}
	write, err := buildObservationWrite(workspaceID, finding, now)
	if err != nil {
		return none, err
	}
	write.Version = version
	prior, priorFingerprint, err := s.coverageRepo.ObservationTarget(ctx, workspaceID, a.ID, "primary", write.Evidence.SourceKey)
	if err != nil {
		return none, err
	}
	if prior != nil && prior.Status == model.SupportCoverageGapStatusRejected {
		if priorFingerprint == write.Fingerprint {
			write.IgnoredMatch = true
		} else {
			// A reassessment can reuse the analysis ID while identifying a new
			// failure. Preserve the old evidence and compare the new finding.
			prior = nil
			write.Evidence.SourceKey += ":" + write.Fingerprint
		}
	}
	if prior != nil {
		write.Target = *prior
	} else {
		match, err := s.matchObservation(ctx, workspaceID, finding)
		if err != nil {
			return none, err
		}
		if match != nil {
			write.Target = match.SupportCoverageGap
			write.IgnoredMatch = match.Status == model.SupportCoverageGapStatusRejected
		} else {
			seen := a.CreatedAt
			if write.CustomerAt != nil {
				seen = *write.CustomerAt
			}
			if seen.IsZero() {
				seen = now
			}
			write.Target = s.newMaterializedGap(workspaceID, finding, write.Evidence.SourceKey, seen)
			write.Create = true
		}
	}
	return s.coverageRepo.LinkObservation(ctx, write)
}

func buildObservationWrite(workspaceID string, finding coverageMaterializedFinding, now time.Time) (repository.CoverageObservationWrite, error) {
	var none repository.CoverageObservationWrite
	a := finding.Analysis
	var source struct {
		MessageIDs []string   `json:"customer_message_ids"`
		CustomerAt *time.Time `json:"customer_at"`
	}
	if len(a.MaterializationMetadata) > 0 {
		if err := json.Unmarshal(a.MaterializationMetadata, &source); err != nil {
			return none, fmt.Errorf("invalid coverage source: %w", err)
		}
	}
	evidence, err := materializedEvidence(workspaceID, finding, now)
	if err != nil {
		return none, err
	}
	if len(source.MessageIDs) > 0 {
		evidence.MessageID = &source.MessageIDs[0]
	}
	write := repository.CoverageObservationWrite{
		Analysis: a, Evidence: *evidence, IssueKey: "primary", CustomerAt: source.CustomerAt, MessageIDs: source.MessageIDs,
		Fingerprint: coverageEmbeddingTextHash(strings.Join([]string{a.TranscriptHash, a.AnalyzerVersion, string(a.RawOutput), string(evidence.Metadata)}, "\x00")),
	}
	return write, nil
}

// Preserve existing open work and resolution history. Only a finding that
// would otherwise create a new improvement can be a repeat of an ignored one.
func (s *SupportCoverageDailyAnalyzer) matchObservation(ctx context.Context, ws string, finding coverageMaterializedFinding) (*model.SupportCoverageGapListItem, error) {
	match, err := s.matchExistingMaterializedGap(ctx, ws, finding)
	if err != nil || match != nil {
		return match, err
	}
	match, err = s.matchRecentClosedMaterializedGap(ctx, ws, finding)
	if err != nil || match != nil || coverageFixTargetTypes[finding.Analysis.PrimaryRecommendationType] == "" {
		return match, err
	}
	search := coverageObservationSearch(finding, s.embeddingModel)
	search.Ignored = true
	return s.matchMaterializedGap(ctx, ws, finding, search)
}

func (s *SupportCoverageDailyAnalyzer) matchExistingMaterializedGap(ctx context.Context, workspaceID string, finding coverageMaterializedFinding) (*model.SupportCoverageGapListItem, error) {
	search := coverageObservationSearch(finding, s.embeddingModel)
	search.SameThread = true
	previous, err := s.matchMaterializedGap(ctx, workspaceID, finding, search)
	if err != nil || previous != nil {
		return previous, err
	}
	search.SameThread = false
	return s.matchMaterializedGap(ctx, workspaceID, finding, search)
}

func (s *SupportCoverageDailyAnalyzer) matchRecentClosedMaterializedGap(ctx context.Context, workspaceID string, finding coverageMaterializedFinding) (*model.SupportCoverageGapListItem, error) {
	since := time.Now().AddDate(0, 0, -90)
	search := coverageObservationSearch(finding, s.embeddingModel)
	search.ClosedSince = &since
	return s.matchMaterializedGap(ctx, workspaceID, finding, search)
}

func coverageObservationSearch(finding coverageMaterializedFinding, embeddingModel string) repository.CoverageObservationSearch {
	return repository.CoverageObservationSearch{
		ConversationID:    finding.Analysis.ConversationID,
		CustomerGoal:      coverageGoal(finding.Analysis),
		NormalizedNeed:    coverageNormalizeEmbeddingText(finding.Analysis.CustomerNeed),
		NormalizedTitle:   coverageNormalizeEmbeddingText(coverageTruncate(finding.Analysis.CanonicalTitle, 160)),
		CorrectionKey:     coverageCorrectionKey(finding.Analysis),
		FixHints:          coverageFixHints(finding.Analysis),
		Embedding:         coverageVectorLiteral(finding.Vector),
		Dimensions:        len(finding.Vector),
		Provider:          coverageEmbeddingProviderName,
		Model:             coverageEmbeddingModel(embeddingModel),
		Version:           coverageGapEmbeddingVersion,
		MinimumSimilarity: coverageJudgeFloor,
	}
}

type scoredCoverageGap struct {
	gap   model.SupportCoverageGapListItem
	score float64
}

// Only an unchanged observation or a protected primary exchange confirmed
// during rebuild reconciliation can bypass the judge.
// Keep the best usable candidates across pages, including pages that have
// no eligible items. Never ask the judge separately for each page.
func (s *SupportCoverageDailyAnalyzer) matchMaterializedGap(ctx context.Context, workspaceID string, finding coverageMaterializedFinding, search repository.CoverageObservationSearch) (*model.SupportCoverageGapListItem, error) {
	judge := s.needJudge()
	if !search.SameThread && !judge.available() {
		return nil, nil
	}
	incoming := coverageMaterializedFindingCandidate(finding)
	limit := coverageJudgeMaxCandidates
	if !search.Ignored && search.ClosedSince == nil {
		// Check correction compatibility before reducing the shortlist for the model.
		limit = 24
	}
	var near []scoredCoverageGap
	for after := ""; ; {
		candidates, next, err := s.coverageRepo.ListObservationCandidatesPage(ctx, workspaceID, search, after)
		if err != nil {
			return nil, err
		}
		if search.SameThread && search.RebuildID != "" && !search.Ignored && search.ClosedSince == nil &&
			after == "" && next == "" && len(candidates) != 0 && finding.Analysis.TranscriptHash != "" {
			original, err := s.preservedObservation(ctx, workspaceID, finding.Analysis, candidates)
			if err != nil || original != nil {
				return original, err
			}
		}
		for _, candidate := range candidates {
			if candidate.WorkspaceID != workspaceID || !coverageClusterCompatible(incoming, candidate) || coverageGapNeedText(candidate) == "" {
				continue
			}
			if search.Ignored && !compatibleIgnoredIssue(finding.Analysis, candidate) {
				continue
			}
			knownFixes := coverageFixTargetTypes[candidate.V1GapType] != "" &&
				coverageFixTargetTypes[finding.Analysis.PrimaryRecommendationType] != ""
			if (search.RebuildID != "" || knownFixes) && candidate.V1GapType != "" &&
				candidate.V1GapType != finding.Analysis.PrimaryRecommendationType {
				continue
			}
			score := search.MinimumSimilarity
			if search.NormalizedNeed != "" && search.NormalizedNeed == coverageNormalizeEmbeddingText(candidate.CustomerNeedText) {
				if search.SameThread && sameCoverageObservation(finding.Analysis, candidate) {
					return &candidate, nil
				}
				score = 1
			} else if !search.Ignored && search.ClosedSince == nil && search.NormalizedTitle != "" &&
				search.NormalizedTitle == coverageNormalizeEmbeddingText(candidate.Title) {
				score = 0.99
			} else if !search.Ignored && search.ClosedSince == nil && sameProposedCorrection(search.CorrectionKey, candidate.Metadata) {
				score = 0.98
			} else if !search.Ignored && search.ClosedSince == nil && sharesCoverageFixHint(search.FixHints, candidate.Metadata) {
				score = 0.94
			} else if !search.SameThread {
				if search.Dimensions == 0 || candidate.Embedding == "" ||
					candidate.EmbeddingProvider != search.Provider ||
					candidate.EmbeddingModel != search.Model ||
					candidate.EmbeddingVersion != search.Version ||
					candidate.EmbeddingDimensions != search.Dimensions {
					continue
				}
				score = coverageCosineSimilarity(finding.Vector, coverageParseVectorLiteral(candidate.Embedding))
				if !(score >= search.MinimumSimilarity) {
					continue
				}
			}
			near = append(near, scoredCoverageGap{gap: candidate, score: score})
		}
		sort.Slice(near, func(i, j int) bool {
			if near[i].score == near[j].score {
				return near[i].gap.ID < near[j].gap.ID
			}
			return near[i].score > near[j].score
		})
		if len(near) > limit {
			clear(near[limit:])
			near = near[:limit]
		}
		if next == "" {
			break
		}
		after = next
	}
	if len(near) == 0 || !judge.available() {
		return nil, nil
	}
	if search.Ignored {
		return s.confirmIgnoredRepeat(ctx, workspaceID, finding.Analysis, near, search.RebuildID != "")
	}
	options, err := s.coverageFixCandidates(ctx, workspaceID, finding.Analysis, near, search.ClosedSince == nil)
	if err != nil || len(options) == 0 {
		return nil, err
	}
	verdict, err := judge.Match(ctx, workspaceID, finding.Analysis.ID, coverageFixDescription(finding.Analysis), options)
	if err != nil {
		if search.RebuildID != "" {
			return nil, err
		}
		slog.WarnContext(ctx, "coverage gap match deferred to a new gap", "workspace_id", workspaceID, "analysis_id", finding.Analysis.ID)
		return nil, nil
	}
	for _, candidate := range near {
		if verdict.MatchID != "" && candidate.gap.ID == verdict.MatchID {
			matched := candidate.gap
			return &matched, nil
		}
	}
	return nil, nil
}

func (s *SupportCoverageDailyAnalyzer) needJudge() *coverageNeedJudge {
	if s == nil || s.llmProvider == nil {
		return nil
	}
	return &coverageNeedJudge{llmProvider: s.llmProvider}
}

// Only reuse an unchanged issue within its original conversation. The
// signature includes the proposed correction and resolution, not just a title.
func coverageObservationSignature(a model.SupportCoverageConversationAnalysis) string {
	var result CoverageConversationAnalysisResult
	if len(a.RawOutput) > 0 && json.Unmarshal(a.RawOutput, &result) != nil {
		return ""
	}
	if strings.TrimSpace(a.CustomerNeed) == "" {
		return ""
	}
	var segment struct {
		Start string `json:"segment_start_message_id"`
	}
	if len(a.MaterializationMetadata) > 0 && json.Unmarshal(a.MaterializationMetadata, &segment) != nil {
		return ""
	}
	b, err := json.Marshal([]any{a.WorkspaceID, a.ConversationID, segment.Start, a.CustomerNeed, a.AIFailure, a.HumanResolution, a.GapKind, a.GapCategory, a.PrimaryRecommendationType, result.RecommendedFixes})
	if err != nil {
		return ""
	}
	return coverageEmbeddingTextHash(string(b))
}

func sameCoverageObservation(a model.SupportCoverageConversationAnalysis, gap model.SupportCoverageGapListItem) bool {
	var meta struct {
		Signature string `json:"observation_signature"`
		Split     bool   `json:"split_review_needed"`
	}
	if json.Unmarshal(gap.Metadata, &meta) != nil || meta.Split || meta.Signature == "" {
		return false
	}
	return meta.Signature == coverageObservationSignature(a)
}

func coverageGapNeedText(gap model.SupportCoverageGapListItem) string {
	return firstNonEmptyCoverageString(gap.CustomerNeedText, gap.CanonicalTitle, gap.Title)
}

func coverageMaterializedFindingCandidate(finding coverageMaterializedFinding) model.SupportCoverageGapListItem {
	title := firstNonEmptyCoverageString(finding.Analysis.CanonicalTitle, finding.Analysis.CustomerNeed)
	return model.SupportCoverageGapListItem{
		SupportCoverageGap: model.SupportCoverageGap{
			WorkspaceID: finding.Analysis.WorkspaceID,
			GapKind:     finding.Analysis.GapKind,
			GapCategory: finding.Analysis.GapCategory,
			Title:       title,
		},
		CanonicalTitle:   finding.Analysis.CanonicalTitle,
		CustomerNeedText: finding.Analysis.CustomerNeed,
		RelatedArticleID: coverageAnalysisTargetDocumentID(finding.Analysis),
	}
}

func coverageAnalysisTargetDocumentID(analysis model.SupportCoverageConversationAnalysis) *string {
	if len(analysis.RawOutput) == 0 {
		return nil
	}
	var result CoverageConversationAnalysisResult
	if err := json.Unmarshal(analysis.RawOutput, &result); err != nil {
		return nil
	}
	for _, primaryOnly := range []bool{true, false} {
		for _, fix := range result.RecommendedFixes {
			if primaryOnly && fix.Priority != model.SupportCoverageRecommendationPriorityPrimary {
				continue
			}
			if strings.TrimSpace(fix.TargetType) != "docs" || strings.TrimSpace(fix.TargetID) == "" {
				continue
			}
			documentID := strings.TrimSpace(fix.TargetID)
			return &documentID
		}
	}
	return nil
}

func (s *SupportCoverageDailyAnalyzer) embedMaterializationFindings(ctx context.Context, analyses []model.SupportCoverageConversationAnalysis, result *CoverageMaterializationResult) ([]coverageMaterializedFinding, error) {
	return s.embedCoverageFindings(ctx, analyses, result, true)
}

func (s *SupportCoverageDailyAnalyzer) embedCoverageFindings(ctx context.Context, analyses []model.SupportCoverageConversationAnalysis, result *CoverageMaterializationResult, persist bool) ([]coverageMaterializedFinding, error) {
	if s.embeddingProvider == nil {
		result.MissingEmbeddings = len(analyses)
		return degradedCoverageMaterializationFindings(analyses), nil
	}
	modelName := coverageEmbeddingModel(s.embeddingModel)
	inputs := make([]string, 0, len(analyses))
	for _, analysis := range analyses {
		inputs = append(inputs, coverageFindingEmbeddingText(analysis))
	}
	embedCtx := WithAIUsageMetering(ctx, AIUsageMeteringContext{
		WorkspaceID: analyses[0].WorkspaceID, ActionKey: aipolicy.ActionSupportCoverageEmbed,
		FeatureKey:     BillingFeatureCoverageGapAnalysis,
		IdempotencyKey: aiUsageIdempotencyKey(analyses[0].WorkspaceID, "coverage_materialization_embed", analyses[0].RunID),
		Metadata:       map[string]interface{}{"run_id": analyses[0].RunID},
	})
	resp, err := s.embeddingProvider.CreateEmbeddings(embedCtx, llm.EmbeddingRequest{
		Provider: coverageEmbeddingProviderName,
		Model:    modelName,
		Inputs:   inputs,
	})
	if err != nil {
		result.MissingEmbeddings = len(analyses)
		slog.WarnContext(ctx, "coverage embeddings deferred; continuing with lexical grouping", "error", err, "finding_count", len(analyses))
		return degradedCoverageMaterializationFindings(analyses), nil
	}
	if resp == nil || len(resp.Vectors) != len(analyses) {
		result.MissingEmbeddings = len(analyses)
		slog.WarnContext(ctx, "coverage embeddings deferred after response mismatch", "finding_count", len(analyses))
		return degradedCoverageMaterializationFindings(analyses), nil
	}
	findings := make([]coverageMaterializedFinding, 0, len(analyses))
	now := time.Now()
	for idx, analysis := range analyses {
		text := inputs[idx]
		vector := resp.Vectors[idx]
		if !validCoverageEmbedding(vector) {
			result.MissingEmbeddings++
			findings = append(findings, coverageMaterializedFinding{Analysis: analysis, Text: text})
			continue
		}
		vectorLiteral := coverageVectorLiteral(vector)
		textHash := coverageEmbeddingTextHash(text)
		if persist {
			if err := s.analysisRepo.UpdateAnalysisEmbedding(ctx, analysis.WorkspaceID, analysis.ID, vectorLiteral, coverageEmbeddingProviderName, modelName, coverageFindingEmbeddingVersion, len(vector), textHash, now); err != nil {
				return nil, err
			}
		}
		analysis.Embedding = vectorLiteral
		analysis.EmbeddingProvider = coverageEmbeddingProviderName
		analysis.EmbeddingModel = modelName
		analysis.EmbeddingVersion = coverageFindingEmbeddingVersion
		analysis.EmbeddingDimensions = len(vector)
		analysis.EmbeddingTextHash = textHash
		analysis.EmbeddingUpdatedAt = &now
		findings = append(findings, coverageMaterializedFinding{
			Analysis: analysis,
			Text:     text,
			Vector:   vector,
		})
		result.EmbeddingsCreated++
	}
	return findings, nil
}

func degradedCoverageMaterializationFindings(analyses []model.SupportCoverageConversationAnalysis) []coverageMaterializedFinding {
	findings := make([]coverageMaterializedFinding, 0, len(analyses))
	for _, analysis := range analyses {
		findings = append(findings, coverageMaterializedFinding{Analysis: analysis, Text: coverageFindingEmbeddingText(analysis)})
	}
	return findings
}

func (s *SupportCoverageDailyAnalyzer) newMaterializedGap(workspaceID string, primary coverageMaterializedFinding, evidenceKey string, now time.Time) model.SupportCoverageGap {
	title := coverageTruncate(firstNonEmptyCoverageString(primary.Analysis.CanonicalTitle, primary.Analysis.CustomerNeed, "Coverage gap"), 160)
	// Do not collapse a negative or uncertain judgment through a uniqueness
	// constraint on the title. Retries use the analysis identity.
	dedupeKey := "semantic:" + primary.Analysis.ID
	metadata, _ := json.Marshal(map[string]any{
		"observation_signature":      coverageObservationSignature(primary.Analysis),
		"correction_key":             coverageCorrectionKey(primary.Analysis),
		"customer_goal":              coverageGoal(primary.Analysis),
		"fix_hints":                  coverageFixHints(primary.Analysis),
		"source":                     "daily_conversation_analysis",
		"primary_analysis_id":        primary.Analysis.ID,
		"primary_evidence_key":       evidenceKey,
		"representative_analysis_id": primary.Analysis.ID,
	})
	gap := model.SupportCoverageGap{
		ID:           uuid.New().String(),
		WorkspaceID:  workspaceID,
		DedupeKey:    dedupeKey,
		GapKind:      firstNonEmptyCoverageString(primary.Analysis.GapKind, "content"),
		GapCategory:  firstNonEmptyCoverageString(primary.Analysis.GapCategory, model.SupportCoverageGapCategoryUnknown),
		V1GapType:    firstNonEmptyCoverageString(primary.Analysis.PrimaryRecommendationType, model.SupportCoverageV1GapNeedsReview),
		Title:        title,
		IssueKey:     dedupeKey,
		Status:       model.SupportCoverageGapStatusOpen,
		Confidence:   primary.Analysis.Confidence,
		SourceSignal: model.SupportCoverageGapSourceDailyConversationAnalysis,
		Metadata:     metadata,
		FirstSeenAt:  now,
		LastSeenAt:   now,
	}
	if len(primary.Vector) > 0 {
		gap.Embedding = coverageVectorLiteral(primary.Vector)
		gap.EmbeddingProvider = coverageEmbeddingProviderName
		gap.EmbeddingModel = coverageEmbeddingModel(s.embeddingModel)
		gap.EmbeddingVersion = coverageGapEmbeddingVersion
		gap.EmbeddingDimensions = len(primary.Vector)
		gap.EmbeddingTextHash = coverageEmbeddingTextHash(primary.Text)
		gap.EmbeddingUpdatedAt = &now
	}
	return gap
}

func (s *SupportCoverageDailyAnalyzer) applyMaterializedGapKnowledgeMatch(ctx context.Context, workspaceID, gapID string, finding coverageMaterializedFinding, now time.Time) error {
	if s == nil || s.knowledgeMatcher == nil || gapID == "" {
		return nil
	}
	match, err := s.materializedKnowledge(ctx, workspaceID, finding, now)
	if err != nil || match == nil {
		return err
	}
	if err := s.coverageRepo.UpdateGapKnowledgeMatch(ctx, workspaceID, gapID, match.failure, match.score, match.document, match.title, match.checked); err != nil {
		return err
	}
	if match.document != nil {
		return s.coverageRepo.LinkGapArticle(ctx, gapID, *match.document, workspaceID)
	}
	return nil
}

type gapKnowledgeMatch struct {
	failure  string
	score    float64
	document *string
	title    string
	checked  time.Time
}

func (s *SupportCoverageDailyAnalyzer) materializedKnowledge(ctx context.Context, workspaceID string, finding coverageMaterializedFinding, now time.Time) (*gapKnowledgeMatch, error) {
	if s.knowledgeMatcher == nil || workspaceID == "" || finding.Analysis.WorkspaceID != workspaceID {
		return nil, nil
	}
	if finding.Analysis.GapKind != "content" && coverageAnalysisTargetDocumentID(finding.Analysis) == nil {
		return nil, nil
	}
	// Reuse the public, workspace-scoped retrieval used for refinement.
	// Historical chat retrieval traces do not carry this marker.
	var saved struct {
		Current    bool                         `json:"current_knowledge_checked"`
		Candidates []CoverageKnowledgeCandidate `json:"matched_knowledge_candidates"`
	}
	if json.Unmarshal(finding.Analysis.MaterializationMetadata, &saved) == nil && saved.Current {
		return coverageKnowledgeMatch(finding.Analysis, saved.Candidates, now), nil
	}
	spaceIDs, err := s.externalDocsSpaceIDs(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	contentSourceIDs, err := s.supportContentSourceIDs(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	if len(spaceIDs) == 0 && len(contentSourceIDs) == 0 {
		return nil, nil
	}
	query := firstNonEmptyCoverageString(finding.Analysis.CanonicalTitle, finding.Text, finding.Analysis.CustomerNeed)
	if query == "" {
		return nil, nil
	}
	candidates, err := s.knowledgeMatcher.MatchGapKnowledge(ctx, workspaceID, spaceIDs, contentSourceIDs, query, coverageVectorLiteral(finding.Vector), 5)
	if err != nil {
		return nil, err
	}
	return coverageKnowledgeMatch(finding.Analysis, candidates, now), nil
}

func coverageKnowledgeMatch(analysis model.SupportCoverageConversationAnalysis, candidates []CoverageKnowledgeCandidate, now time.Time) *gapKnowledgeMatch {
	best := coverageKnowledgeTarget(analysis, candidates)
	if best == nil {
		return &gapKnowledgeMatch{model.SupportCoverageFailureMissingContent, 0, nil, "", now}
	}
	documentID := emptyToNil(best.DocumentID)
	failureMode := model.SupportCoverageFailureWeakRetrieval
	if documentID != nil {
		failureMode = model.SupportCoverageFailureNoRetrieval
	}
	return &gapKnowledgeMatch{failureMode, best.CombinedScore, documentID, best.Title, now}
}

func materializedEvidence(workspaceID string, finding coverageMaterializedFinding, now time.Time) (*model.SupportGapEvidence, error) {
	metadata, err := json.Marshal(map[string]any{
		"customer_need":            finding.Analysis.CustomerNeed,
		"ai_failure":               finding.Analysis.AIFailure,
		"human_resolution":         finding.Analysis.HumanResolution,
		"decision_reason":          finding.Analysis.DecisionReason,
		"conversation_analysis_id": finding.Analysis.ID,
	})
	if err != nil {
		return nil, fmt.Errorf("marshal materialized evidence metadata: %w", err)
	}
	evidence := &model.SupportGapEvidence{

		WorkspaceID:    workspaceID,
		EvidenceType:   model.SupportCoverageGapSourceDailyConversationAnalysis,
		ConversationID: emptyToNil(finding.Analysis.ConversationID),
		SourceSignal:   model.SupportCoverageGapSourceDailyConversationAnalysis,
		SourceKey:      coverageEvidenceSourceKey(finding.Analysis.ID),
		Excerpt:        coverageTruncate(firstNonEmptyCoverageString(finding.Analysis.CustomerNeed, finding.Analysis.DecisionReason, finding.Analysis.CanonicalTitle), 500),
		Metadata:       metadata,
		CreatedAt:      now,
	}
	return evidence, nil
}

func (s *SupportCoverageDailyAnalyzer) flagPotentialOverAttachment(ctx context.Context, workspaceID, gapID string) error {
	if s == nil || s.analysisRepo == nil || s.coverageRepo == nil {
		return nil
	}
	analyses, err := s.analysisRepo.ListGapAnalysisEmbeddings(ctx, workspaceID, gapID, 20)
	if err != nil {
		return err
	}
	if len(analyses) < 6 {
		return nil
	}
	vectors := make([][]float32, 0, len(analyses))
	for _, analysis := range analyses {
		if analysis.EmbeddingProvider != coverageEmbeddingProviderName ||
			analysis.EmbeddingModel != coverageEmbeddingModel(s.embeddingModel) ||
			analysis.EmbeddingVersion != coverageFindingEmbeddingVersion ||
			analysis.EmbeddingDimensions <= 0 {
			continue
		}
		vector := coverageParseVectorLiteral(analysis.Embedding)
		if len(vector) == analysis.EmbeddingDimensions {
			vectors = append(vectors, vector)
		}
	}
	if len(vectors) < 6 {
		return nil
	}
	seedA := vectors[0]
	seedB := vectors[0]
	lowest := 1.0
	for _, vector := range vectors[1:] {
		score := coverageCosineSimilarity(seedA, vector)
		if score < lowest {
			lowest = score
			seedB = vector
		}
	}
	if lowest >= 0.55 {
		return nil
	}
	nearA := 0
	nearB := 0
	for _, vector := range vectors {
		if coverageCosineSimilarity(seedA, vector) >= 0.92 {
			nearA++
		}
		if coverageCosineSimilarity(seedB, vector) >= 0.92 {
			nearB++
		}
	}
	if nearA >= 3 && nearB >= 3 {
		return s.coverageRepo.MarkGapSplitReviewNeeded(ctx, workspaceID, gapID, "Evidence appears to contain two separate semantic clusters")
	}
	return nil
}
