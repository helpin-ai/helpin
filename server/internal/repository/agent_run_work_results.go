package repository

import (
	"context"

	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// RecordWorkResults upserts one receipt per destination, including across command retries.
func (r *AgentRunRepository) RecordWorkResults(ctx context.Context, runID string, results []model.AutomationWorkResult) error {
	var rows []model.AgentRunWorkResult
	seen := map[[4]string]bool{}
	for _, result := range results {
		key := [4]string{result.EntityType, result.EntityID, result.DetailType, result.DetailID}
		if seen[key] {
			continue
		}
		seen[key] = true
		rows = append(rows, model.AgentRunWorkResult{RunID: runID, AutomationWorkResult: result})
	}
	if len(rows) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Table("agent_run_work_results").Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "run_id"}, {Name: "entity_type"}, {Name: "entity_id"}, {Name: "detail_type"}, {Name: "detail_id"}},
		DoUpdates: clause.Assignments(map[string]any{"action": gorm.Expr("excluded.action"), "recorded_at": gorm.Expr("CURRENT_TIMESTAMP")}),
	}).Create(&rows).Error
}

// WorkResults retrieves all persisted results for the visible runs on one activity page.
func (r *AgentRunRepository) WorkResults(ctx context.Context, workspaceID string, ids []string) ([]model.AgentRunWorkResult, error) {
	var rows []model.AgentRunWorkResult
	// Proposals, section drafts, and attributed task comments also have their own
	// run foreign keys. These cover finalizers and runs predating command receipts.
	err := r.db.WithContext(ctx).Raw(`
  WITH visible AS (SELECT id, workspace_id FROM agent_runs WHERE workspace_id = ? AND id IN ?),
  `+agentWorkResultsCTE+`
  SELECT run_id, entity_type, entity_id, action, detail_type, detail_id FROM results
  ORDER BY run_id, recorded_at, entity_type, entity_id, detail_type, detail_id`, workspaceID, ids).Scan(&rows).Error
	return rows, err
}

// agentWorkResultsCTE expects a visible (id, workspace_id) run relation.
const agentWorkResultsCTE = `results AS (
    SELECT w.run_id, w.entity_type, w.entity_id, w.action, w.detail_type, w.detail_id, w.recorded_at
    FROM visible v JOIN agent_run_work_results w ON w.run_id = v.id
    UNION ALL
    SELECT p.agent_run_id, 'document', p.document_id, 'Proposed changes to', 'proposal', CAST(p.id AS text), p.created_at
    FROM visible v JOIN docs_change_proposals p ON p.agent_run_id = v.id AND p.workspace_id = v.workspace_id
    UNION ALL
    SELECT c.agent_run_id, 'document', c.document_id, 'Drafted a section in', 'block', CAST(c.block_id AS text), c.created_at
    FROM visible v JOIN docs_ai_section_candidates c ON c.agent_run_id = v.id AND c.workspace_id = v.workspace_id
    UNION ALL
    SELECT c.agent_run_id, 'task', c.entity_id, 'Commented on', 'comment', CAST(c.id AS text), c.created_at
    FROM visible v JOIN pm_comments c ON c.agent_run_id = v.id AND c.entity_type = 'task' AND c.parent_id IS NULL
  )`
