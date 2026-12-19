package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SupportCoverageAnalysisRepository stores daily analyzer runs, per-conversation
// decisions, live AI retrieval traces, and recommended fixes.
type SupportCoverageAnalysisRepository struct {
	db *gorm.DB
}

// Keep the database default for legacy writers. GORM replaces a false bool
// tagged default:true during Create, so write our explicit classification
// through a field without that default, including for skipped messages.
type coverageAnalysisInsert struct {
	*model.SupportCoverageConversationAnalysis
	IsSupportQuery bool
}

// TableName also works on the zero value GORM uses for schema discovery.
func (coverageAnalysisInsert) TableName() string {
	return model.SupportCoverageConversationAnalysis{}.TableName()
}

func NewSupportCoverageAnalysisRepository(db *gorm.DB) *SupportCoverageAnalysisRepository {
	return &SupportCoverageAnalysisRepository{db: db}
}

func (r *SupportCoverageAnalysisRepository) WithTx(tx *gorm.DB) *SupportCoverageAnalysisRepository {
	return &SupportCoverageAnalysisRepository{db: tx}
}

func (r *SupportCoverageAnalysisRepository) CreateRun(ctx context.Context, run *model.SupportCoverageAnalysisRun) (*model.SupportCoverageAnalysisRun, error) {
	if run.WorkspaceID == "" || run.WindowStart.IsZero() || run.WindowEnd.IsZero() {
		return nil, fmt.Errorf("workspace_id, window_start, and window_end are required")
	}
	if run.AnalyzerVersion == "" {
		run.AnalyzerVersion = "v1"
	}

	var existing model.SupportCoverageAnalysisRun
	err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND window_start = ? AND window_end = ? AND analyzer_version = ?",
			run.WorkspaceID, run.WindowStart, run.WindowEnd, run.AnalyzerVersion).
		First(&existing).Error
	if err == nil {
		return &existing, nil
	}
	if err != gorm.ErrRecordNotFound {
		return nil, fmt.Errorf("lookup analysis run: %w", err)
	}

	if run.ID == "" {
		run.ID = uuid.New().String()
	}
	if run.Status == "" {
		run.Status = model.SupportCoverageAnalysisRunStatusRunning
	}
	if run.StartedAt.IsZero() {
		run.StartedAt = time.Now()
	}
	if run.Metadata == nil {
		run.Metadata = []byte("{}")
	}

	if err := r.db.WithContext(ctx).Create(run).Error; err != nil {
		var raceExisting model.SupportCoverageAnalysisRun
		if findErr := r.db.WithContext(ctx).
			Where("workspace_id = ? AND window_start = ? AND window_end = ? AND analyzer_version = ?",
				run.WorkspaceID, run.WindowStart, run.WindowEnd, run.AnalyzerVersion).
			First(&raceExisting).Error; findErr == nil {
			return &raceExisting, nil
		}
		return nil, fmt.Errorf("create analysis run: %w", err)
	}
	return run, nil
}

func (r *SupportCoverageAnalysisRepository) CompleteRun(ctx context.Context, runID string, conversationCount, gapCount int) error {
	if runID == "" {
		return fmt.Errorf("run_id is required")
	}
	now := time.Now()
	updates := map[string]interface{}{
		"status":           model.SupportCoverageAnalysisRunStatusCompleted,
		"conversation_cnt": conversationCount,
		"gap_count":        gapCount,
		"completed_at":     now,
		"updated_at":       now,
		"error_message":    nil,
	}
	if err := r.db.WithContext(ctx).
		Model(&model.SupportCoverageAnalysisRun{}).
		Where("id = ?", runID).
		Updates(updates).Error; err != nil {
		return fmt.Errorf("complete analysis run: %w", err)
	}
	return nil
}

func (r *SupportCoverageAnalysisRepository) FailRun(ctx context.Context, runID string, runErr error) error {
	if runID == "" {
		return fmt.Errorf("run_id is required")
	}
	now := time.Now()
	message := ""
	if runErr != nil {
		message = runErr.Error()
	}
	updates := map[string]interface{}{
		"status":        model.SupportCoverageAnalysisRunStatusFailed,
		"error_message": message,
		"completed_at":  now,
		"updated_at":    now,
	}
	if err := r.db.WithContext(ctx).
		Model(&model.SupportCoverageAnalysisRun{}).
		Where("id = ?", runID).
		Updates(updates).Error; err != nil {
		return fmt.Errorf("fail analysis run: %w", err)
	}
	return nil
}

// RefreshConversationAnalysis replaces a transcript's current result while retaining
// its ID. Revisions link the result to stable observations. Gap lifecycle remains
// a separate human decision; reanalysis never automatically closes existing gaps.
func (r *SupportCoverageAnalysisRepository) RefreshConversationAnalysis(ctx context.Context, analysis *model.SupportCoverageConversationAnalysis) error {
	if analysis.WorkspaceID == "" || analysis.ConversationID == "" || analysis.RunID == "" || analysis.TranscriptHash == "" {
		return fmt.Errorf("valid conversation analysis is required")
	}
	if analysis.AnalyzerVersion == "" {
		analysis.AnalyzerVersion = "v1"
	}
	var existing model.SupportCoverageConversationAnalysis
	err := r.db.WithContext(ctx).Where("workspace_id = ? AND conversation_id = ? AND transcript_hash = ? AND analyzer_version = ?", analysis.WorkspaceID, analysis.ConversationID, analysis.TranscriptHash, analysis.AnalyzerVersion).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return r.RecordConversationAnalysis(ctx, analysis)
	}
	if err != nil {
		return err
	}
	return r.replaceConversationAnalysis(ctx, existing.ID, analysis)
}

// replaceConversationAnalysis overwrites a stored analysis in place, keeping
// its identity, and clears the embedding so the materializer recomputes it.
func (r *SupportCoverageAnalysisRepository) replaceConversationAnalysis(ctx context.Context, existingID string, analysis *model.SupportCoverageConversationAnalysis) error {
	analysis.ID = existingID
	if analysis.RawOutput == nil {
		analysis.RawOutput = []byte("{}")
	}
	if analysis.MaterializationMetadata == nil {
		analysis.MaterializationMetadata = []byte("{}")
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.SupportCoverageConversationAnalysis{}).Where("workspace_id = ? AND id = ?", analysis.WorkspaceID, existingID).
			Select("*").Omit("id", "workspace_id", "conversation_id", "transcript_hash", "analyzer_version", "created_at", "embedding").Updates(analysis).Error; err != nil {
			return err
		}
		return tx.Model(&model.SupportCoverageConversationAnalysis{}).Where("workspace_id = ? AND id = ?", analysis.WorkspaceID, existingID).UpdateColumn("embedding", nil).Error
	})
}

func (r *SupportCoverageAnalysisRepository) RecordConversationAnalysis(ctx context.Context, analysis *model.SupportCoverageConversationAnalysis) error {
	if analysis.WorkspaceID == "" || analysis.RunID == "" || analysis.ConversationID == "" {
		return fmt.Errorf("workspace_id, run_id, and conversation_id are required")
	}
	if analysis.TranscriptHash == "" {
		return fmt.Errorf("transcript_hash is required")
	}
	if analysis.AnalyzerVersion == "" {
		analysis.AnalyzerVersion = "v1"
	}

	var existing model.SupportCoverageConversationAnalysis
	err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND conversation_id = ? AND transcript_hash = ? AND analyzer_version = ?",
			analysis.WorkspaceID, analysis.ConversationID, analysis.TranscriptHash, analysis.AnalyzerVersion).
		First(&existing).Error
	if err == nil {
		// A retried conversation that now succeeds replaces its earlier failure;
		// otherwise the first stored result stands.
		if existing.Status == model.SupportCoverageConversationAnalysisStatusFailed &&
			analysis.Status != model.SupportCoverageConversationAnalysisStatusFailed {
			return r.replaceConversationAnalysis(ctx, existing.ID, analysis)
		}
		return nil
	}
	if err != gorm.ErrRecordNotFound {
		return fmt.Errorf("lookup conversation analysis: %w", err)
	}

	if analysis.ID == "" {
		analysis.ID = uuid.New().String()
	}
	if analysis.Status == "" {
		analysis.Status = model.SupportCoverageConversationAnalysisStatusAnalyzed
	}
	if analysis.RawOutput == nil {
		analysis.RawOutput = []byte("{}")
	}
	if analysis.MaterializationMetadata == nil {
		analysis.MaterializationMetadata = []byte("{}")
	}

	// The embedding is computed later by the materializer. Go's zero value ""
	// is not a valid pgvector literal, so leave the column NULL until then.
	insert := r.db.WithContext(ctx)
	if strings.TrimSpace(analysis.Embedding) == "" {
		insert = insert.Omit("Embedding")
	}
	row := coverageAnalysisInsert{
		SupportCoverageConversationAnalysis: analysis,
		IsSupportQuery:                      analysis.IsSupportQuery,
	}
	if err := insert.Create(&row).Error; err != nil {
		var raceExisting model.SupportCoverageConversationAnalysis
		if findErr := r.db.WithContext(ctx).
			Where("workspace_id = ? AND conversation_id = ? AND transcript_hash = ? AND analyzer_version = ?",
				analysis.WorkspaceID, analysis.ConversationID, analysis.TranscriptHash, analysis.AnalyzerVersion).
			First(&raceExisting).Error; findErr == nil {
			return nil
		}
		return fmt.Errorf("record conversation analysis: %w", err)
	}
	return nil
}

func (r *SupportCoverageAnalysisRepository) SetConversationAnalysisGap(ctx context.Context, workspaceID, analysisID, gapID, primaryRecommendationType string) error {
	if workspaceID == "" || analysisID == "" || gapID == "" {
		return fmt.Errorf("analysis_id and gap_id are required")
	}
	updates := map[string]interface{}{
		"gap_id":     gapID,
		"updated_at": time.Now(),
	}
	if primaryRecommendationType != "" {
		updates["primary_recommendation_type"] = primaryRecommendationType
	}
	result := r.db.WithContext(ctx).
		Model(&model.SupportCoverageConversationAnalysis{}).
		Where("workspace_id = ? AND id = ?", workspaceID, analysisID).
		Updates(updates)
	if err := result.Error; err != nil {
		return fmt.Errorf("set conversation analysis gap: %w", err)
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// Discovery and materialization must agree on which findings can be
// attached. A conversation may have become spam or merged since extraction.
func (r *SupportCoverageAnalysisRepository) unmaterializedGapAnalyses(ctx context.Context, minConfidence float64) *gorm.DB {
	q := r.db.WithContext(ctx).Model(&model.SupportCoverageConversationAnalysis{}).
		Where("has_gap = ? AND gap_id IS NULL AND status = ? AND confidence >= ? AND analyzer_version NOT LIKE '%:before:%'",
			true, model.SupportCoverageConversationAnalysisStatusAnalyzed, minConfidence)
	if r.db.Dialector.Name() == "postgres" {
		sources := r.db.WithContext(ctx).Table("support_conversations sc").Select("1").
			Where("sc.workspace_id = support_coverage_conversation_analyses.workspace_id AND sc.id = support_coverage_conversation_analyses.conversation_id").
			Where("sc.merged_into_id IS NULL AND sc.status <> ?", model.SupportConversationStatusSpam).
			Where(NotSampleDataSQL("sc.id"))
		q = q.Where("EXISTS (?)", sources)
	}
	return q
}

func (r *SupportCoverageAnalysisRepository) ListUnmaterializedWorkspacesAfter(ctx context.Context, after string, minConfidence float64, limit int) ([]string, error) {
	return coverageWorkspaceIDsAfter(r.unmaterializedGapAnalyses(ctx, minConfidence), after, limit)
}

// ListUnmaterializedGapAnalyses lists analysed gaps with at least
// minConfidence that are not yet attached to a gap, across runs. Findings from
// retried or interrupted runs would otherwise never become gaps; filtering by
// confidence here keeps low-confidence findings from crowding the limit.
func (r *SupportCoverageAnalysisRepository) ListUnmaterializedGapAnalyses(ctx context.Context, workspaceID string, minConfidence float64, limit int) ([]model.SupportCoverageConversationAnalysis, error) {
	if workspaceID == "" {
		return nil, fmt.Errorf("workspace_id is required")
	}
	if limit <= 0 || limit > 1000 {
		limit = 1000
	}
	var analyses []model.SupportCoverageConversationAnalysis
	if err := r.unmaterializedGapAnalyses(ctx, minConfidence).
		Where("workspace_id = ?", workspaceID).
		Order("created_at ASC, id ASC").
		Limit(limit).
		Find(&analyses).Error; err != nil {
		return nil, fmt.Errorf("list unmaterialized gap analyses: %w", err)
	}
	return analyses, nil
}

func (r *SupportCoverageAnalysisRepository) UpdateAnalysisEmbedding(ctx context.Context, workspaceID, analysisID string, embedding string, provider string, modelName string, version string, dimensions int, textHash string, updatedAt time.Time) error {
	if workspaceID == "" || analysisID == "" {
		return fmt.Errorf("analysis_id is required")
	}
	updates := map[string]interface{}{
		"embedding":            embedding,
		"embedding_provider":   provider,
		"embedding_model":      modelName,
		"embedding_version":    version,
		"embedding_dimensions": dimensions,
		"embedding_text_hash":  textHash,
		"embedding_updated_at": updatedAt,
		"updated_at":           time.Now(),
	}
	result := r.db.WithContext(ctx).
		Model(&model.SupportCoverageConversationAnalysis{}).
		Where("workspace_id = ? AND id = ?", workspaceID, analysisID).
		Updates(updates)
	if err := result.Error; err != nil {
		return fmt.Errorf("update analysis embedding: %w", err)
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *SupportCoverageAnalysisRepository) ListGapAnalysisEmbeddings(ctx context.Context, workspaceID, gapID string, limit int) ([]model.SupportCoverageConversationAnalysis, error) {
	if workspaceID == "" || gapID == "" {
		return nil, fmt.Errorf("workspace_id and gap_id are required")
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	var analyses []model.SupportCoverageConversationAnalysis
	if err := r.db.WithContext(ctx).
		// Comparing a pgvector column with '' is a type error in PostgreSQL.
		Where("workspace_id = ? AND gap_id = ? AND embedding IS NOT NULL", workspaceID, gapID).
		Order("created_at DESC, id DESC").
		Limit(limit).
		Find(&analyses).Error; err != nil {
		return nil, fmt.Errorf("list gap analysis embeddings: %w", err)
	}
	embedded := analyses[:0]
	for _, analysis := range analyses {
		if strings.TrimSpace(analysis.Embedding) != "" {
			embedded = append(embedded, analysis)
		}
	}
	return embedded, nil
}

func (r *SupportCoverageAnalysisRepository) AlreadyAnalyzedConversation(ctx context.Context, workspaceID, conversationID, transcriptHash, analyzerVersion string) (bool, error) {
	if workspaceID == "" || conversationID == "" || transcriptHash == "" {
		return false, fmt.Errorf("workspace_id, conversation_id, and transcript_hash are required")
	}
	if analyzerVersion == "" {
		analyzerVersion = "v1"
	}
	var count int64
	if err := r.db.WithContext(ctx).
		Model(&model.SupportCoverageConversationAnalysis{}).
		Where("workspace_id = ? AND conversation_id = ? AND transcript_hash = ? AND analyzer_version = ? AND status != ?",
			workspaceID, conversationID, transcriptHash, analyzerVersion, model.SupportCoverageConversationAnalysisStatusFailed).
		Count(&count).Error; err != nil {
		return false, fmt.Errorf("check conversation analysis: %w", err)
	}
	return count > 0, nil
}

func (r *SupportCoverageAnalysisRepository) LastSuccessfulCursor(ctx context.Context, workspaceID, analyzerVersion string) (*time.Time, error) {
	if workspaceID == "" {
		return nil, fmt.Errorf("workspace_id is required")
	}
	if analyzerVersion == "" {
		analyzerVersion = "v1"
	}
	var run model.SupportCoverageAnalysisRun
	err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND analyzer_version = ? AND status = ?",
			workspaceID, analyzerVersion, model.SupportCoverageAnalysisRunStatusCompleted).
		Order("cursor_ended_at DESC").
		First(&run).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get last successful cursor: %w", err)
	}
	return &run.CursorEndedAt, nil
}

func (r *SupportCoverageAnalysisRepository) UpsertRetrievalTrace(ctx context.Context, trace *model.SupportAIRetrievalTrace) error {
	if trace.WorkspaceID == "" || trace.ConversationID == "" || trace.MessageID == "" {
		return fmt.Errorf("workspace_id, conversation_id, and message_id are required")
	}
	if trace.ID == "" {
		trace.ID = uuid.New().String()
	}
	if trace.SearchQueries == nil {
		trace.SearchQueries = []byte("[]")
	}
	if trace.Results == nil {
		trace.Results = []byte("[]")
	}
	if trace.CitedSourceIDs == nil {
		trace.CitedSourceIDs = []byte("[]")
	}
	if trace.Metadata == nil {
		trace.Metadata = []byte("{}")
	}

	if err := r.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "workspace_id"}, {Name: "message_id"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"conversation_id",
				"search_queries",
				"results",
				"cited_source_ids",
				"ai_confidence",
				"can_answer",
				"can_resolve",
				"failure_mode",
				"metadata",
			}),
		}).
		Create(trace).Error; err != nil {
		return fmt.Errorf("upsert retrieval trace: %w", err)
	}
	return nil
}

func (r *SupportCoverageAnalysisRepository) ListRetrievalTracesByConversation(ctx context.Context, workspaceID, conversationID string) ([]model.SupportAIRetrievalTrace, error) {
	if workspaceID == "" || conversationID == "" {
		return nil, fmt.Errorf("workspace_id and conversation_id are required")
	}
	var traces []model.SupportAIRetrievalTrace
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND conversation_id = ?", workspaceID, conversationID).
		Order("created_at ASC").
		Find(&traces).Error; err != nil {
		return nil, fmt.Errorf("list retrieval traces: %w", err)
	}
	return traces, nil
}

func (r *SupportCoverageAnalysisRepository) ReplaceRecommendations(ctx context.Context, workspaceID, gapID string, recommendations []model.SupportCoverageRecommendation) error {
	if workspaceID == "" || gapID == "" {
		return fmt.Errorf("workspace_id and gap_id are required")
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.
			Where("workspace_id = ? AND gap_id = ? AND status = ?",
				workspaceID, gapID, model.SupportCoverageRecommendationStatusOpen).
			Delete(&model.SupportCoverageRecommendation{}).Error; err != nil {
			return fmt.Errorf("delete open recommendations: %w", err)
		}

		for i := range recommendations {
			rec := &recommendations[i]
			if rec.ID == "" {
				rec.ID = uuid.New().String()
			}
			rec.WorkspaceID = workspaceID
			rec.GapID = gapID
			if rec.Status == "" {
				rec.Status = model.SupportCoverageRecommendationStatusOpen
			}
			if rec.Priority == "" {
				rec.Priority = model.SupportCoverageRecommendationPrioritySecondary
			}
			if rec.Metadata == nil {
				rec.Metadata = []byte("{}")
			}
		}
		if len(recommendations) == 0 {
			return nil
		}
		if err := tx.Create(&recommendations).Error; err != nil {
			return fmt.Errorf("create replacement recommendations: %w", err)
		}
		return nil
	})
}
