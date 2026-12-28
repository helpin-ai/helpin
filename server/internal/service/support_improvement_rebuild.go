package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/temporalapp"
	tclient "go.temporal.io/sdk/client"
)

// RebuildSources loads a page of evidence for the reviewed generation.
func (s *SupportCoverageService) RebuildSources(ctx context.Context, actor authorization.Actor, id string, generation int, entry string, page int) ([]model.ImprovementRebuildSource, error) {
	return s.coverageRepo.RebuildSources(ctx, actor, id, generation, entry, page)
}

// RebuildPreview returns a page of changes without modifying the queue.
func (s *SupportCoverageService) RebuildPreview(ctx context.Context, ws string, page int, section string) (*model.ImprovementRebuildPreview, error) {
	return s.coverageRepo.RebuildPreview(ctx, ws, page, section)
}

func (s *SupportCoverageService) ChangeImprovementRebuild(ctx context.Context, ws, user, id string, generation int, action string) error {
	var run *model.ImprovementRebuild
	var err error
	switch action {
	case "apply", "undo":
		return s.coverageRepo.PublishImprovementRebuild(ctx, ws, id, generation, action == "undo")
	case "start":
		run, err = s.coverageRepo.StartImprovementRebuild(ctx, ws, user)
	case "discard", "resume", "refresh":
		err = s.coverageRepo.ChangeImprovementRebuild(ctx, model.ImprovementRebuild{ID: id, WorkspaceID: ws, Generation: generation}, action)
		if err != nil || action == "discard" {
			return err
		}
		run, err = s.coverageRepo.ImprovementRebuild(ctx, ws, id)
	default:
		return repository.ErrRebuildChanged
	}
	if err != nil {
		return err
	}
	if run == nil {
		return repository.ErrRebuildChanged
	}
	if s.temporal == nil {
		err = errors.New("temporal client unavailable")
	} else {
		input := temporalapp.ImprovementRebuildInput{WorkspaceID: ws, ID: run.ID, Generation: run.Generation}
		_, err = s.temporal.ExecuteWorkflow(ctx, tclient.StartWorkflowOptions{
			ID: fmt.Sprintf("support-improvements-%s-%d", run.ID, run.Generation), TaskQueue: temporalapp.QueueAutomation,
		}, temporalapp.ImprovementRebuildWorkflow, input)
	}
	if err != nil {
		_ = s.coverageRepo.FailImprovementRebuild(context.WithoutCancel(ctx), *run, "worker")
	}
	return err
}

// One activity handles a bounded slice, with a durable checkpoint after
// each observation. Only identifiers are recorded in Temporal history.
func (s *SupportCoverageDailyAnalyzer) RebuildImprovementBatch(ctx context.Context, input temporalapp.ImprovementRebuildInput) (bool, error) {
	repo := s.coverageRepo
	for step := 0; step < 20; step++ {
		run, err := repo.ImprovementRebuild(ctx, input.WorkspaceID, input.ID)
		if err != nil {
			return false, err
		}
		if run == nil || run.Generation != input.Generation || (run.Status != model.RebuildQueued && run.Status != model.RebuildAnalyzing && run.Status != model.RebuildReconciling) {
			return true, nil
		}
		if s.rolloutPolicy != nil && !s.rolloutPolicy.CaptureEnabled(run.WorkspaceID) {
			return true, repo.FailImprovementRebuild(ctx, *run, "disabled")
		}
		switch run.Status {
		case model.RebuildQueued:
			end := run.CreatedAt.Add(-coverageAnalysisSettleDelay)
			err = repo.PrepareImprovementRebuild(ctx, *run, end, end.Add(-coverageAnalysisOpenQuietPeriod))
		case model.RebuildAnalyzing:
			if run.Processed == run.Total {
				err = repo.BeginRebuildReview(ctx, *run)
			} else {
				err = s.rebuildExchange(ctx, *run)
			}
		case model.RebuildReconciling:
			if run.Compared == run.Groups {
				err = repo.FinishRebuildReview(ctx, *run)
			} else {
				err = s.compareRebuiltImprovement(ctx, *run)
			}
		default:
			return true, nil
		}
		if errors.Is(err, repository.ErrRebuildChanged) {
			continue
		}
		if err != nil {
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			// The governed completion path already performed its provider retries.
			// Preserve the checkpoint instead of silently publishing a partial pass.
			reason := "analysis"
			if errors.Is(err, model.ErrAIAllowanceExhausted) || errors.Is(err, model.ErrExecutionStoppedBeforeAllowance) {
				reason = "allowance"
			}
			if errors.Is(err, model.ErrPricingConfigurationMissing) || errors.Is(err, model.ErrModelUnavailableUnderPricing) {
				reason = "configuration"
			}
			slog.WarnContext(ctx, "support improvement rebuild paused", "workspace_id", run.WorkspaceID, "run_id", run.ID, "stage", run.Status, "reason", reason, "error_type", fmt.Sprintf("%T", err))
			return true, repo.FailImprovementRebuild(ctx, *run, reason)
		}
	}
	return false, nil
}

func (s *SupportCoverageDailyAnalyzer) rebuildExchange(ctx context.Context, run model.ImprovementRebuild) error {
	repo := s.coverageRepo
	item, err := repo.NextRebuildSource(ctx, run)
	if err != nil {
		return err
	}
	c, err := repo.RebuildConversation(ctx, item)
	if err != nil {
		return err
	}
	if c == nil {
		return repo.SaveRebuildSource(ctx, run, item, nil, "", true)
	}
	messages, err := s.messageRepo.ListByConversation(ctx, run.WorkspaceID, item.ConversationID, true)
	if err != nil {
		return err
	}
	traces, err := s.analysisRepo.ListRetrievalTracesByConversation(ctx, run.WorkspaceID, item.ConversationID)
	if err != nil {
		return err
	}
	segments := coverageConversationSegments(messages)
	idx := slices.IndexFunc(segments, func(segment CoverageConversationSegment) bool { return segment.StartMessageID == item.SegmentStart })
	if idx < 0 {
		return repo.SaveRebuildSource(ctx, run, item, nil, "", true)
	}
	segment := segments[idx]
	if idx < len(segments)-1 {
		// The thread's current handling state and AI turn count describe a
		// later exchange and must not influence an earlier decision.
		c.Status = model.SupportConversationStatusResolved
		c.FlowState = nil
		c.AITurnCount = 0
		for _, m := range segment.PublicMessages {
			if m.SenderType == "ai" {
				c.AITurnCount++
			}
		}
	}
	input, err := BuildCoverageConversationAnalysisInputForSegment(*c, segment, traces)
	if err != nil {
		return err
	}
	input.AIReportedMissingData = coverageAIReportedMissingData(messages, segment)
	if len(input.AIReportedMissingData) > 0 {
		input.ConnectedTools = s.coverageConnectedTools(ctx, run.WorkspaceID)
	}
	if class, skip := classifyCoverageConversationLocally(input); skip {
		analysis := skippedCoverageAnalysis(item.ID, input, class)
		analysis.ID, analysis.CreatedAt, analysis.UpdatedAt = item.ID, item.CustomerAt, run.CreatedAt
		return repo.SaveRebuildSource(ctx, run, item, &repository.CoverageObservationWrite{Analysis: *analysis}, "", false)
	}
	ctx = withCoverageReanalysis(ctx, fmt.Sprintf("%s-%d", run.ID, run.Generation))
	result, raw, err := s.analyzeConversation(ctx, input, nil)
	if err != nil {
		return err
	}
	if result == nil {
		return errors.New("empty coverage decision")
	}
	analysis, err := s.buildCoverageAnalysis(ctx, item.ID, input, result, raw, nil)
	if err != nil {
		return err
	}
	analysis.ID = item.ID
	analysis.CreatedAt = item.CustomerAt
	analysis.UpdatedAt = run.CreatedAt
	if !analysis.IsSupportQuery || !analysis.HasGap || analysis.Confidence < coverageGapMinConfidence {
		return repo.SaveRebuildSource(ctx, run, item, &repository.CoverageObservationWrite{Analysis: *analysis}, "", false)
	}
	findings, err := s.embedCoverageFindings(ctx, []model.SupportCoverageConversationAnalysis{*analysis}, &CoverageMaterializationResult{}, false)
	if err != nil {
		return err
	}
	finding := findings[0]
	if s.embeddingProvider != nil && len(finding.Vector) == 0 {
		return errors.New("coverage embedding unavailable")
	}
	write, err := buildObservationWrite(run.WorkspaceID, finding, item.CustomerAt)
	if err != nil {
		return err
	}
	search := coverageObservationSearch(finding, s.embeddingModel)
	target, err := s.matchRebuildCandidate(ctx, item, finding, search)
	if err != nil {
		return err
	}
	write.Target = s.newMaterializedGap(run.WorkspaceID, finding, write.Evidence.SourceKey, item.CustomerAt)
	write.Create = target == ""
	item.GroupID = target
	if write.Create {
		item.GroupID = write.Target.ID
	}
	knowledge, err := s.materializedKnowledge(ctx, run.WorkspaceID, finding, run.CreatedAt)
	if err != nil {
		return err
	}
	if knowledge != nil {
		write.Target.FailureMode = knowledge.failure
		write.Target.NearestContentScore = knowledge.score
		write.Target.NearestContentDocumentID = knowledge.document
		write.Target.NearestContentTitle = knowledge.title
		write.Target.NearestContentCheckedAt = &knowledge.checked
	}
	return repo.SaveRebuildSource(ctx, run, item, &write, search.NormalizedNeed, false)
}

func (s *SupportCoverageDailyAnalyzer) matchRebuildCandidate(ctx context.Context, item repository.RebuildSource, finding coverageMaterializedFinding, search repository.CoverageObservationSearch) (string, error) {
	a := finding.Analysis
	rows, err := s.coverageRepo.RebuildCandidates(ctx, item, search, a.PrimaryRecommendationType)
	if err != nil {
		return "", err
	}
	options := make([]coverageNeedCandidate, 0, coverageJudgeMaxCandidates)
	for _, row := range rows {
		var other model.SupportCoverageConversationAnalysis
		if err := json.Unmarshal(row.Analysis, &other); err != nil {
			return "", err
		}
		if !compatibleOpenCoverageFixes(a, other) || !coverageClusterCompatible(coverageMaterializedFindingCandidate(finding), coverageMaterializedFindingCandidate(coverageMaterializedFinding{Analysis: other})) {
			continue
		}
		options = append(options, coverageNeedCandidate{ID: row.GroupID, Need: coverageFixDescription(other)})
		if len(options) == coverageJudgeMaxCandidates {
			break
		}
	}
	if len(options) == 0 {
		return "", nil
	}
	verdict, err := s.needJudge().Match(ctx, item.WorkspaceID, item.ID, coverageFixDescription(a), options)
	if err != nil || !verdict.Decided {
		return "", err
	}
	return verdict.MatchID, nil
}

func (s *SupportCoverageDailyAnalyzer) compareRebuiltImprovement(ctx context.Context, run model.ImprovementRebuild) error {
	item, err := s.coverageRepo.NextRebuildSource(ctx, run)
	if err != nil {
		return err
	}
	var a model.SupportCoverageConversationAnalysis
	if err := json.Unmarshal(item.Analysis, &a); err != nil {
		return err
	}
	finding := coverageMaterializedFinding{Analysis: a, Vector: coverageParseVectorLiteral(item.Embedding)}
	search := coverageObservationSearch(finding, s.embeddingModel)
	search.RebuildID = run.ID
	search.SameThread = true
	match, err := s.matchMaterializedGap(ctx, run.WorkspaceID, finding, search)
	if err != nil {
		return err
	}
	if match == nil {
		search.SameThread = false
		match, err = s.matchMaterializedGap(ctx, run.WorkspaceID, finding, search)
		if err != nil {
			return err
		}
	}
	if match == nil {
		// The history can predate the normal 90-day recurrence window.
		since := time.Unix(0, 0)
		search.ClosedSince = &since
		match, err = s.matchMaterializedGap(ctx, run.WorkspaceID, finding, search)
		if err != nil {
			return err
		}
	}
	if match == nil && coverageFixTargetTypes[a.PrimaryRecommendationType] != "" {
		search.ClosedSince = nil
		search.Ignored = true
		match, err = s.matchMaterializedGap(ctx, run.WorkspaceID, finding, search)
		if err != nil {
			return err
		}
	}
	var id *string
	if match != nil {
		id = &match.ID
	}
	return s.coverageRepo.CompareRebuildSource(ctx, run, item, id)
}
