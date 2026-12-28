package repository

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm"
)

// Use the same evidence, topic and article for observations, pair checks
// and rebuilds, including when either side has no embedding.
func (r *SupportCoverageRepository) gapCandidateQuery(ctx context.Context, workspaceID string) *gorm.DB {
	return r.gapCandidateBase(ctx, workspaceID).
		Joins("LEFT JOIN support_gap_evidence latest_evidence ON latest_evidence.id = (SELECT e2.id FROM support_gap_evidence e2 WHERE e2.gap_id = g.id AND e2.workspace_id = g.workspace_id ORDER BY e2.created_at DESC, e2.id ASC LIMIT 1)")
}

func (r *SupportCoverageRepository) gapCandidateBase(ctx context.Context, workspaceID string) *gorm.DB {
	return r.db.WithContext(ctx).Table("support_coverage_gaps g").
		Joins("LEFT JOIN support_coverage_topics t ON t.id = g.topic_id AND t.workspace_id = g.workspace_id").
		Where("g.workspace_id = ?", workspaceID)
}

// Keep the comparison anchored to the original problem. A newly attached
// conversation must never widen what the team chose to ignore.
// Use the indexed source key even for older rows that predate primary_evidence_key.
func (r *SupportCoverageRepository) ignoredCandidateQuery(ctx context.Context, ws string) *gorm.DB {
	return r.gapCandidateBase(ctx, ws).
		Joins(`JOIN support_gap_evidence latest_evidence
			ON latest_evidence.workspace_id = g.workspace_id AND latest_evidence.gap_id = g.id
			AND latest_evidence.source_key <> ''
			AND latest_evidence.source_key = COALESCE(g.metadata ->> 'primary_evidence_key',
				'coverage_analysis:' || (g.metadata ->> 'primary_analysis_id'))
			AND latest_evidence.evidence_type = ?
			AND (latest_evidence.metadata ->> 'conversation_analysis_id') = (g.metadata ->> 'primary_analysis_id')`,
			model.SupportCoverageGapSourceDailyConversationAnalysis).
		Where("g.status = ? AND g.closed_at IS NOT NULL", model.SupportCoverageGapStatusRejected)
}

func (r *SupportCoverageRepository) gapCandidateColumns() string {
	return "g.*, " + r.gapCandidateContextColumns()
}

func (r *SupportCoverageRepository) gapCandidateContextColumns() string {
	customerNeedExpr := "''"
	if r.db.Dialector.Name() == "postgres" {
		customerNeedExpr = "COALESCE(latest_evidence.metadata ->> 'customer_need', '')"
	} else if r.db.Dialector.Name() == "sqlite" {
		customerNeedExpr = "COALESCE(json_extract(latest_evidence.metadata, '$.customer_need'), '')"
	}
	return `COALESCE(t.canonical_title, t.title, '') AS canonical_title,
		` + customerNeedExpr + ` AS customer_need_text,
		(SELECT ga.document_id FROM support_coverage_gap_articles ga WHERE ga.gap_id = g.id AND ga.workspace_id = g.workspace_id ORDER BY ga.document_id LIMIT 1) AS related_article_id`
}

// CoverageObservationSearch limits the database query to possible matches.
// The service scores the survivors after checking their inbox and issue type.
type CoverageObservationSearch struct {
	// A rebuild must only reconcile against work that survives approval.
	RebuildID                           string
	ConversationID                      string
	SameThread                          bool
	Ignored                             bool
	ClosedSince                         *time.Time
	NormalizedNeed                      string
	NormalizedTitle                     string
	CustomerGoal                        string
	CorrectionKey                       string
	FixHints                            []string
	Embedding, Provider, Model, Version string
	Dimensions                          int
	MinimumSimilarity                   float64
}

// ListObservationCandidatesPage returns an opaque cursor even for pages
// entirely removed by the inbox check. Only an empty cursor ends a search.
func (r *SupportCoverageRepository) ListObservationCandidatesPage(ctx context.Context, ws string, search CoverageObservationSearch, after string) ([]model.SupportCoverageGapListItem, string, error) {
	const pageSize = 64
	if ws == "" || search.ConversationID == "" {
		return nil, "", fmt.Errorf("workspace and conversation are required for coverage matching")
	}
	var q *gorm.DB
	switch {
	case search.Ignored:
		q = r.ignoredCandidateQuery(ctx, ws)
	case search.ClosedSince != nil:
		q = r.gapCandidateQuery(ctx, ws)
		q = q.Where("g.status = ? AND g.closed_at >= ?", model.SupportCoverageGapStatusDone, *search.ClosedSince)
	default:
		q = r.gapCandidateQuery(ctx, ws).Where("g.status = ?", model.SupportCoverageGapStatusOpen)
		if search.SameThread {
			q = applyCoverageConversationFilter(q, "g", search.ConversationID)
		} else {
			q = q.Where(`NOT EXISTS (SELECT 1 FROM support_gap_evidence ce
				WHERE ce.gap_id = g.id AND ce.workspace_id = g.workspace_id AND ce.conversation_id = ?)`, search.ConversationID)
		}
	}
	if search.RebuildID != "" && search.ClosedSince == nil && !search.Ignored {
		q = q.Where(`EXISTS (SELECT 1 FROM support_improvement_rebuild_previous b
			WHERE b.workspace_id=g.workspace_id AND b.rebuild_id=? AND b.gap_id=g.id AND NOT b.retire)`, search.RebuildID)
	}
	q = applyHideRawEventDetectionGaps(q, "g").Select(r.gapCandidateColumns())
	if search.CustomerGoal != "" {
		q = q.Where("COALESCE(g.metadata->>'customer_goal','') IN ('', ?)", search.CustomerGoal)
	}
	if !search.SameThread && r.db.Dialector.Name() == "postgres" {
		q = filterPossibleObservationMatches(q, search)
	}
	if after != "" {
		q = q.Where("g.id > ?", after)
	}
	var items []model.SupportCoverageGapListItem
	if err := q.Order("g.id ASC").Limit(pageSize + 1).Find(&items).Error; err != nil {
		return nil, "", fmt.Errorf("list coverage observation candidates: %w", err)
	}
	var next string
	if len(items) > pageSize {
		items = items[:pageSize]
		next = items[pageSize-1].ID
	}
	allowed, err := r.CompatibleObservationGaps(ctx, ws, search.ConversationID, items)
	return allowed, next, err
}

// IgnoredObservationOrigins loads correction details only for the shortlisted,
// inbox-compatible candidates. The original conversation must still be linked.
func (r *SupportCoverageRepository) IgnoredObservationOrigins(ctx context.Context, ws string, ids []string) ([]model.SupportCoverageConversationAnalysis, error) {
	var origins []model.SupportCoverageConversationAnalysis
	err := r.ignoredCandidateQuery(ctx, ws).
		Joins(`JOIN support_coverage_conversation_analyses a ON a.workspace_id = g.workspace_id
			AND a.gap_id = g.id AND a.conversation_id = latest_evidence.conversation_id
			AND CAST(a.id AS TEXT) = (g.metadata ->> 'primary_analysis_id')`).
		Where("g.id IN ? AND a.status = ? AND a.has_gap = ?", ids, model.SupportCoverageConversationAnalysisStatusAnalyzed, true).
		Select(`a.id, a.workspace_id, a.gap_id, a.conversation_id, a.customer_need, a.ai_failure,
			a.human_resolution, a.gap_kind, a.gap_category, a.primary_recommendation_type,
			a.materialization_metadata, a.raw_output`).Scan(&origins).Error
	if err != nil {
		return nil, fmt.Errorf("load ignored improvement origins: %w", err)
	}
	return origins, nil
}

func filterPossibleObservationMatches(q *gorm.DB, search CoverageObservationSearch) *gorm.DB {
	// This is only a prefilter. Keep non-ASCII needs for the Go normalizer
	// since database locales differ on case folding and Unicode whitespace.
	const need = "COALESCE(latest_evidence.metadata ->> 'customer_need', '')"
	exact := `(octet_length(` + need + `) <> length(` + need + `) OR
		lower(btrim(regexp_replace(` + need + ` COLLATE "C", '[[:space:]]+', ' ', 'g'))) = ?)`
	args := []any{search.NormalizedNeed}
	// A title is only a way to find an open candidate for comparison.
	// It must never extend the scope of a resolution or an ignore decision.
	if !search.Ignored && search.ClosedSince == nil && search.NormalizedTitle != "" {
		exact = "(" + exact + " OR lower(btrim(regexp_replace(g.title, '[[:space:]]+', ' ', 'g'))) = ?)"
		args = append(args, search.NormalizedTitle)
	}
	if !search.Ignored && search.ClosedSince == nil && search.CorrectionKey != "" {
		exact = "(" + exact + " OR g.metadata->>'correction_key'=?)"
		args = append(args, search.CorrectionKey)
	}
	if !search.Ignored && search.ClosedSince == nil && len(search.FixHints) != 0 {
		exact = "(" + exact + " OR jsonb_exists_any(g.metadata->'fix_hints', string_to_array(?, ',')))"
		args = append(args, strings.Join(search.FixHints, ","))
	}
	if search.Embedding == "" || search.Dimensions == 0 {
		return q.Where(exact, args...)
	}
	// pgvector uses float32. Leave a small margin around the threshold
	// and recheck with the same float64 calculation as the SQLite path.
	return q.Where(`(`+exact+` OR (g.embedding IS NOT NULL AND g.embedding_provider = ? AND
		g.embedding_model = ? AND g.embedding_version = ? AND g.embedding_dimensions = ? AND
		(g.embedding <=> CAST(? AS vector)) <= ?))`,
		append(args, search.Provider, search.Model, search.Version, search.Dimensions, search.Embedding, 1-search.MinimumSimilarity+1e-5)...)
}

// ObservationOrigins gets the original proposed corrections in a single bounded
// query, after mailbox checks. Never substitute the most recent reporter's fix.
func (r *SupportCoverageRepository) ObservationOrigins(ctx context.Context, ws string, ids []string) ([]model.SupportCoverageConversationAnalysis, error) {
	var origins []model.SupportCoverageConversationAnalysis
	err := r.db.WithContext(ctx).Table("support_coverage_gaps g").
		Joins(`JOIN support_coverage_conversation_analyses a ON a.workspace_id=g.workspace_id AND a.gap_id=g.id
			AND CAST(a.id AS TEXT)=(g.metadata->>'primary_analysis_id')`).
		Where(`g.workspace_id=? AND g.id IN ? AND a.has_gap AND EXISTS (
			SELECT 1 FROM support_gap_evidence e WHERE e.workspace_id=a.workspace_id
			AND e.gap_id=a.gap_id AND e.conversation_id=a.conversation_id)`, ws, ids).
		Select(`a.gap_id,a.conversation_id,a.transcript_hash,a.customer_need,a.canonical_title,a.ai_failure,
			a.human_resolution,a.gap_kind,a.gap_category,a.primary_recommendation_type,a.raw_output`).
		Scan(&origins).Error
	return origins, err
}
