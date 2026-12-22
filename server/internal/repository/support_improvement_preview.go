package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm"
)

// RebuildPreview reads counts, sources and decisions at one consistent point.
// Never show a partial list under totals that can no longer be approved.
func (r *SupportCoverageRepository) RebuildPreview(ctx context.Context, ws string, page int, section string) (*model.ImprovementRebuildPreview, error) {
	out := &model.ImprovementRebuildPreview{Items: []model.ImprovementRebuildEntry{}}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		run, err := r.WithTx(tx).ImprovementRebuild(ctx, ws, "")
		if err != nil {
			return err
		}
		out.Run = run
		if run == nil || run.Status != model.RebuildReady {
			return nil
		}
		if err := validateRebuildSnapshot(tx, *run); err != nil {
			if errors.Is(err, ErrRebuildOutdated) {
				out.Outdated = true
				return nil
			}
			return err
		}
		return rebuildReviewPage(tx, out, page, section)
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return out, err
}

func rebuildReviewPage(tx *gorm.DB, out *model.ImprovementRebuildPreview, page int, section string) error {
	run := out.Run
	ws, id := run.WorkspaceID, run.ID
	out.Total = run.Groups + run.Retired + run.Preserved
	priority := 0
	switch section {
	case "findings":
		priority, out.Total = 1, run.Groups
	case "archive":
		priority, out.Total = 2, run.Retired
	case "keep":
		priority, out.Total = 3, run.Preserved
	}

	// Page first. Read the proposal text and the reason for protecting
	// existing work only for these rows, even for large workspaces.
	return tx.Raw(`WITH entries AS (
		SELECT group_id AS id,1 AS priority,seq FROM support_improvement_rebuild_sources
		WHERE workspace_id=? AND rebuild_id=? AND is_seed AND NOT excluded
		UNION ALL
		SELECT gap_id,CASE WHEN retire THEN 2 ELSE 3 END,0 FROM support_improvement_rebuild_previous
		WHERE workspace_id=? AND rebuild_id=?
	), page AS (
		SELECT * FROM entries WHERE (?=0 OR priority=?) ORDER BY priority,seq,id LIMIT 20 OFFSET ?
	)
	SELECT b.id,
		p.matched_id, CASE WHEN p.matched_id IS NOT NULL THEN g.title END AS matched_title,
		CASE WHEN b.priority=1 THEN p.proposal->>'title' ELSE g.title END AS title,
		CASE WHEN b.priority=2 THEN 'archive' WHEN b.priority=3 THEN 'keep'
			WHEN p.matched_id IS NULL THEN 'add' WHEN g.status='rejected' THEN 'ignored'
			WHEN g.status='done' THEN 'resolved' ELSE 'attach' END AS action,
		CASE WHEN b.priority=1 THEN p.analysis->>'decision_reason'
			WHEN b.priority=3 THEN `+rebuildProtection+`
			WHEN EXISTS (SELECT 1 FROM support_gap_evidence e JOIN support_improvement_rebuild_sources i
				ON i.workspace_id=e.workspace_id AND i.conversation_id=e.conversation_id
				WHERE e.workspace_id=g.workspace_id AND e.gap_id=g.id AND i.rebuild_id=?
					AND i.group_id IS NOT NULL AND NOT i.excluded)
				THEN 'The source evidence was rechecked and appears in the rebuilt list. No work or decisions need to stay on this item.'
			ELSE 'Rechecking the source conversations found no actionable gap. No work or decisions are linked.'
		END AS reason,
		CASE WHEN b.priority=1 THEN counts.conversations ELSE
			(SELECT count(DISTINCT e.conversation_id) FROM support_gap_evidence e
				WHERE e.workspace_id=g.workspace_id AND e.gap_id=g.id) END AS conversations,
		counts.human_after_ai
	FROM page b
	LEFT JOIN support_improvement_rebuild_sources p ON b.priority=1 AND p.workspace_id=? AND p.rebuild_id=? AND p.seq=b.seq
	LEFT JOIN support_coverage_gaps g ON g.workspace_id=? AND g.id=CASE WHEN b.priority=1 THEN p.matched_id ELSE b.id END
	LEFT JOIN LATERAL (
		SELECT count(DISTINCT i.conversation_id) AS conversations,
			count(DISTINCT i.conversation_id) FILTER (WHERE i.analysis->'materialization_metadata'->>'human_after_ai_at' IS NOT NULL) AS human_after_ai
		FROM support_improvement_rebuild_sources i
		WHERE i.workspace_id=p.workspace_id AND i.rebuild_id=p.rebuild_id AND i.group_id=p.group_id AND NOT i.excluded
	) counts ON true ORDER BY b.priority,b.seq,b.id`,
		ws, id, ws, id, priority, priority, (page-1)*20, id, id, id, ws, id, ws).Scan(&out.Items).Error
}

// RebuildSources returns only source links for the selected, current preview.
// The caller must pass the reviewed generation so refresh cannot silently swap evidence.
func (r *SupportCoverageRepository) RebuildSources(ctx context.Context, actor authorization.Actor, id string, generation int, entry string, page int) ([]model.ImprovementRebuildSource, error) {
	var out = []model.ImprovementRebuildSource{}
	ws := actor.WorkspaceID
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		run, err := r.WithTx(tx).ImprovementRebuild(ctx, ws, "")
		if err != nil {
			return err
		}
		if run == nil || run.Status != model.RebuildReady || run.ID != id || run.Generation != generation {
			return ErrRebuildChanged
		}
		if err := validateRebuildSnapshot(tx, *run); err != nil {
			return err
		}
		return readableImprovementConversations(tx, actor).
			Select("c.id,c.display_id AS number,c.subject").
			Where(`c.id IN (
				SELECT i.conversation_id FROM support_improvement_rebuild_sources i
				WHERE i.workspace_id=? AND i.rebuild_id=? AND i.group_id=? AND NOT i.excluded
				UNION ALL
				SELECT e.conversation_id FROM support_improvement_rebuild_previous p
				JOIN support_gap_evidence e ON e.workspace_id=p.workspace_id AND e.gap_id=p.gap_id
				WHERE p.workspace_id=? AND p.rebuild_id=? AND p.gap_id=?
			)`, ws, id, entry, ws, id, entry).
			Order("c.display_id DESC,c.id").Limit(20).Offset((page - 1) * 20).Scan(&out).Error
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return out, err
}
