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
	prior, err := s.coverageRepo.ObservationTarget(ctx, workspaceID, a.ID, "primary", evidence.SourceKey)
	if err != nil {
		return none, err
	}
	write := repository.CoverageObservationWrite{
		Version: version, Analysis: a, Evidence: *evidence, IssueKey: "primary", CustomerAt: source.CustomerAt, MessageIDs: source.MessageIDs,
		Fingerprint: coverageEmbeddingTextHash(strings.Join([]string{a.TranscriptHash, a.AnalyzerVersion, string(a.RawOutput), string(evidence.Metadata)}, "\x00")),
	}
	if prior != nil {
		write.Target = *prior
	} else {
		match, err := s.matchExistingMaterializedGap(ctx, workspaceID, finding)
		if err != nil {
			return none, err
		}
		if match == nil {
			match, err = s.matchRecentClosedMaterializedGap(ctx, workspaceID, finding)
			if err != nil {
				return none, err
			}
		}
		if match != nil {
			write.Target = match.SupportCoverageGap
		} else {
			seen := a.CreatedAt
			if source.CustomerAt != nil {
				seen = *source.CustomerAt
			}
			if seen.IsZero() {
				seen = now
			}
			write.Target = s.newMaterializedGap(workspaceID, finding, seen)
			write.Create = true
		}
	}
	return s.coverageRepo.LinkObservation(ctx, write)
}

func (s *SupportCoverageDailyAnalyzer) matchExistingMaterializedGap(ctx context.Context, workspaceID string, finding coverageMaterializedFinding) (*model.SupportCoverageGapListItem, error) {
	vectorLiteral := coverageVectorLiteral(finding.Vector)
	modelName := coverageEmbeddingModel(s.embeddingModel)
	previous, err := s.coverageRepo.OpenGapsForConversation(ctx, workspaceID, finding.Analysis.ConversationID)
	if err != nil {
		return nil, err
	}
	previous, err = s.coverageRepo.CompatibleObservationGaps(ctx, workspaceID, finding.Analysis.ConversationID, previous)
	if err != nil {
		return nil, err
	}
	if match := s.pickMaterializedGapMatch(ctx, workspaceID, finding, previous, true); match != nil {
		return match, nil
	}
	candidates, err := s.coverageRepo.FindNearestOpenGapsByEmbedding(ctx, workspaceID, vectorLiteral, coverageEmbeddingProviderName, modelName, coverageGapEmbeddingVersion, len(finding.Vector), 10)
	if err != nil {
		return nil, err
	}
	if len(candidates) == 0 {
		items, err := s.coverageRepo.ListOpenGapsForClusterRebuild(ctx, workspaceID, 1000)
		if err != nil {
			return nil, err
		}
		candidates = items
	}
	if len(previous) > 0 {
		seen := map[string]bool{}
		for _, p := range previous {
			seen[p.ID] = true
		}
		filtered := candidates[:0]
		for _, c := range candidates {
			if !seen[c.ID] {
				filtered = append(filtered, c)
			}
		}
		candidates = filtered
	}
	candidates, err = s.coverageRepo.CompatibleObservationGaps(ctx, workspaceID, finding.Analysis.ConversationID, candidates)
	if err != nil {
		return nil, err
	}
	return s.pickMaterializedGapMatch(ctx, workspaceID, finding, candidates, false), nil
}

func (s *SupportCoverageDailyAnalyzer) matchRecentClosedMaterializedGap(ctx context.Context, workspaceID string, finding coverageMaterializedFinding) (*model.SupportCoverageGapListItem, error) {
	since := time.Now().AddDate(0, 0, -90)
	vectorLiteral := coverageVectorLiteral(finding.Vector)
	modelName := coverageEmbeddingModel(s.embeddingModel)
	candidates, err := s.coverageRepo.FindNearestRecentClosedGapsByEmbedding(ctx, workspaceID, vectorLiteral, coverageEmbeddingProviderName, modelName, coverageGapEmbeddingVersion, len(finding.Vector), since, 10)
	if err != nil {
		return nil, err
	}
	if len(candidates) == 0 {
		items, err := s.coverageRepo.ListRecentDoneGapsForRecurrence(ctx, workspaceID, since, 1000)
		if err != nil {
			return nil, err
		}
		candidates = items
	}
	candidates, err = s.coverageRepo.CompatibleObservationGaps(ctx, workspaceID, finding.Analysis.ConversationID, candidates)
	if err != nil {
		return nil, err
	}
	return s.pickMaterializedGapMatch(ctx, workspaceID, finding, candidates, false), nil
}

// Keep the existing live candidate boundaries during the private trial.
// Only a revision of the same observation can bypass the judge. Scores and
// identical wording in different conversations are never sufficient.
func (s *SupportCoverageDailyAnalyzer) pickMaterializedGapMatch(ctx context.Context, workspaceID string, finding coverageMaterializedFinding, candidates []model.SupportCoverageGapListItem, sameThread bool) *model.SupportCoverageGapListItem {
	type scoredGap struct {
		gap   model.SupportCoverageGapListItem
		score float64
	}
	modelName := coverageEmbeddingModel(s.embeddingModel)
	incoming := coverageMaterializedFindingCandidate(finding)
	var near []scoredGap
	for _, candidate := range candidates {
		if candidate.WorkspaceID != workspaceID || !coverageClusterCompatible(incoming, candidate) {
			continue
		}
		if key := coverageNormalizeEmbeddingText(finding.Analysis.CustomerNeed); key != "" && key == coverageNormalizeEmbeddingText(candidate.CustomerNeedText) {
			if sameThread && sameCoverageObservation(finding.Analysis, candidate) {
				return &candidate
			}
			near = append(near, scoredGap{gap: candidate, score: 1})
			continue
		}
		if sameThread {
			near = append(near, scoredGap{gap: candidate, score: coverageJudgeFloor})
			continue
		}
		if candidate.Embedding == "" ||
			candidate.EmbeddingProvider != coverageEmbeddingProviderName ||
			candidate.EmbeddingModel != modelName ||
			candidate.EmbeddingVersion != coverageGapEmbeddingVersion ||
			candidate.EmbeddingDimensions != len(finding.Vector) {
			continue
		}

		score := coverageCosineSimilarity(finding.Vector, coverageParseVectorLiteral(candidate.Embedding))
		if score >= coverageJudgeFloor {
			near = append(near, scoredGap{gap: candidate, score: score})
		}
	}
	if len(near) == 0 {
		return nil
	}
	sort.SliceStable(near, func(i, j int) bool {
		if near[i].score == near[j].score {
			return near[i].gap.ID < near[j].gap.ID
		}
		return near[i].score > near[j].score
	})
	judge := s.needJudge()
	if !judge.available() {
		return nil
	}
	options := make([]coverageNeedCandidate, 0, coverageJudgeMaxCandidates)
	for _, candidate := range near {
		options = append(options, coverageNeedCandidate{ID: candidate.gap.ID, Need: coverageGapNeedText(candidate.gap)})
	}
	verdict, err := judge.Match(ctx, workspaceID, finding.Analysis.ID, coverageFindingNeedText(finding), options)
	if err != nil {
		slog.WarnContext(ctx, "coverage gap match deferred to a new gap", "workspace_id", workspaceID, "analysis_id", finding.Analysis.ID)
		return nil
	}
	for _, candidate := range near {
		if verdict.MatchID != "" && candidate.gap.ID == verdict.MatchID {
			matched := candidate.gap
			return &matched
		}
	}
	return nil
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

func coverageFindingNeedText(finding coverageMaterializedFinding) string {
	return firstNonEmptyCoverageString(finding.Analysis.CustomerNeed, finding.Analysis.CanonicalTitle)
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
	if len(resp.Vectors) != len(analyses) {
		result.MissingEmbeddings = len(analyses)
		slog.WarnContext(ctx, "coverage embeddings deferred after response mismatch", "got", len(resp.Vectors), "want", len(analyses))
		return degradedCoverageMaterializationFindings(analyses), nil
	}
	findings := make([]coverageMaterializedFinding, 0, len(analyses))
	now := time.Now()
	for idx, analysis := range analyses {
		text := inputs[idx]
		vector := resp.Vectors[idx]
		vectorLiteral := coverageVectorLiteral(vector)
		textHash := coverageEmbeddingTextHash(text)
		if err := s.analysisRepo.UpdateAnalysisEmbedding(ctx, analysis.WorkspaceID, analysis.ID, vectorLiteral, coverageEmbeddingProviderName, modelName, coverageFindingEmbeddingVersion, len(vector), textHash, now); err != nil {
			return nil, err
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

func (s *SupportCoverageDailyAnalyzer) newMaterializedGap(workspaceID string, primary coverageMaterializedFinding, now time.Time) model.SupportCoverageGap {
	title := coverageTruncate(firstNonEmptyCoverageString(primary.Analysis.CanonicalTitle, primary.Analysis.CustomerNeed, "Coverage gap"), 160)
	// Do not collapse a negative or uncertain judgment through a uniqueness
	// constraint on the title. Retries use the analysis identity.
	dedupeKey := "semantic:" + primary.Analysis.ID
	metadata, _ := json.Marshal(map[string]any{
		"observation_signature":      coverageObservationSignature(primary.Analysis),
		"source":                     "daily_conversation_analysis",
		"primary_analysis_id":        primary.Analysis.ID,
		"representative_analysis_id": primary.Analysis.ID,
	})
	gap := model.SupportCoverageGap{
		ID:                  uuid.New().String(),
		WorkspaceID:         workspaceID,
		DedupeKey:           dedupeKey,
		GapKind:             firstNonEmptyCoverageString(primary.Analysis.GapKind, "content"),
		GapCategory:         firstNonEmptyCoverageString(primary.Analysis.GapCategory, model.SupportCoverageGapCategoryUnknown),
		V1GapType:           firstNonEmptyCoverageString(primary.Analysis.PrimaryRecommendationType, model.SupportCoverageV1GapNeedsReview),
		Title:               title,
		IssueKey:            dedupeKey,
		Status:              model.SupportCoverageGapStatusOpen,
		Confidence:          primary.Analysis.Confidence,
		SourceSignal:        model.SupportCoverageGapSourceDailyConversationAnalysis,
		Metadata:            metadata,
		FirstSeenAt:         now,
		LastSeenAt:          now,
		Embedding:           coverageVectorLiteral(primary.Vector),
		EmbeddingProvider:   coverageEmbeddingProviderName,
		EmbeddingModel:      coverageEmbeddingModel(s.embeddingModel),
		EmbeddingVersion:    coverageGapEmbeddingVersion,
		EmbeddingDimensions: len(primary.Vector),
		EmbeddingTextHash:   coverageEmbeddingTextHash(primary.Text),
		EmbeddingUpdatedAt:  &now,
	}
	return gap
}

func (s *SupportCoverageDailyAnalyzer) applyMaterializedGapKnowledgeMatch(ctx context.Context, workspaceID, gapID string, finding coverageMaterializedFinding, now time.Time) error {
	if s == nil || s.knowledgeMatcher == nil || gapID == "" {
		return nil
	}
	spaceIDs, err := s.externalDocsSpaceIDs(ctx, workspaceID)
	if err != nil {
		return err
	}
	contentSourceIDs, err := s.supportContentSourceIDs(ctx, workspaceID)
	if err != nil {
		return err
	}
	if len(spaceIDs) == 0 && len(contentSourceIDs) == 0 {
		return nil
	}
	query := firstNonEmptyCoverageString(finding.Text, finding.Analysis.CustomerNeed, finding.Analysis.CanonicalTitle)
	if query == "" {
		return nil
	}
	candidates, err := s.knowledgeMatcher.MatchGapKnowledge(ctx, workspaceID, spaceIDs, contentSourceIDs, query, coverageVectorLiteral(finding.Vector), 5)
	if err != nil {
		return err
	}
	if len(candidates) == 0 {
		return s.coverageRepo.UpdateGapKnowledgeMatch(ctx, workspaceID, gapID, model.SupportCoverageFailureMissingContent, 0, nil, "", now)
	}
	best := candidates[0]
	if best.CombinedScore < coverageKnowledgeMinRelevanceScore {
		return s.coverageRepo.UpdateGapKnowledgeMatch(ctx, workspaceID, gapID, model.SupportCoverageFailureMissingContent, best.CombinedScore, nil, best.Title, now)
	}
	documentID := emptyToNil(best.DocumentID)
	failureMode := model.SupportCoverageFailureWeakRetrieval
	if documentID != nil {
		failureMode = model.SupportCoverageFailureNoRetrieval
	}
	if err := s.coverageRepo.UpdateGapKnowledgeMatch(ctx, workspaceID, gapID, failureMode, best.CombinedScore, documentID, best.Title, now); err != nil {
		return err
	}
	if documentID != nil {
		if err := s.coverageRepo.LinkGapArticle(ctx, gapID, *documentID, workspaceID); err != nil {
			return err
		}
	}
	return nil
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
