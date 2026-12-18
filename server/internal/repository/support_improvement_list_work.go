package repository

import (
	"context"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
)

// ImprovementLink is a compact reference, not a document or chat body.
type ImprovementLink struct {
	GapID string
	Kind  string
	ID    string
}

// ImprovementLinks finds destinations in bulk, including later turns and
// delegated plan steps. Native module permissions are checked before using
// any of these IDs for display, search or counts.
func (r *SupportCoverageRepository) ImprovementLinks(ctx context.Context, actor authorization.Actor, f model.ImprovementFilter, ids []string) ([]ImprovementLink, error) {
	scope := r.improvementScope(ctx, actor, f).Select("g.id, g.workspace_id, g.result_document_id")
	if ids != nil {
		if len(ids) == 0 {
			return nil, nil
		}
		scope = scope.Where("g.id IN ?", ids)
	}
	var rows []ImprovementLink
	err := r.db.WithContext(ctx).Raw(`
 WITH gaps AS (?),
 chats AS (
  SELECT g.id AS gap_id, d.id,d.workspace_id,d.archived_at FROM gaps g JOIN dock_chats d
   ON d.coverage_gap_id=g.id AND d.workspace_id=g.workspace_id
   WHERE d.visibility='module' AND d.module_id='support'
 ),
 runs AS (
  SELECT g.id AS gap_id,r.id,r.workspace_id FROM gaps g JOIN agent_runs r
   ON r.workspace_id=g.workspace_id AND r.target_type='support_coverage_gap' AND r.target_id=g.id
  UNION
  SELECT c.gap_id,r.id,r.workspace_id FROM chats c JOIN agent_runs r
   ON r.workspace_id=c.workspace_id AND r.dock_chat_id=c.id
  UNION
  SELECT c.gap_id,r.id,r.workspace_id FROM chats c JOIN command_bar_plans p
   ON p.workspace_id=c.workspace_id AND p.dock_chat_id=c.id
   CROSS JOIN LATERAL jsonb_each_text(CASE WHEN jsonb_typeof(p.run_ids_by_step)='object' THEN p.run_ids_by_step ELSE '{}'::jsonb END) step
   JOIN agent_runs r ON r.workspace_id=c.workspace_id AND r.id::text=step.value
 ),
 visible AS (SELECT DISTINCT id, workspace_id FROM runs), `+agentWorkResultsCTE+`,
 threads AS (
  SELECT DISTINCT g.id AS gap_id,c.id,c.workspace_id,c.linked_task_id FROM gaps g
   JOIN support_gap_evidence e ON e.workspace_id=g.workspace_id AND e.gap_id=g.id
   JOIN support_conversations c ON c.id=e.conversation_id AND c.workspace_id=g.workspace_id
 ),
 suggestions AS (
  SELECT s.gap_id,s.status,s.result_document_id,s.target_document_id,s.is_active,s.superseded_at FROM gaps g JOIN support_gap_suggestions s ON s.workspace_id=g.workspace_id AND s.gap_id=g.id
 )
 SELECT gap_id, 'chat' AS kind,id FROM chats WHERE archived_at IS NULL
 UNION
 SELECT gap_id,'task',linked_task_id FROM threads WHERE linked_task_id IS NOT NULL
 UNION
 SELECT t.gap_id,'task',a.to_object_id FROM threads t JOIN crm_associations a
  ON a.workspace_id=t.workspace_id AND a.from_object_id=t.id AND a.from_object_type='support_conversation' AND a.to_object_type='task'
 UNION
 SELECT t.gap_id,'task',a.from_object_id FROM threads t JOIN crm_associations a
  ON a.workspace_id=t.workspace_id AND a.to_object_id=t.id AND a.to_object_type='support_conversation' AND a.from_object_type='task'
 UNION
 SELECT id,'document',result_document_id FROM gaps WHERE result_document_id IS NOT NULL
 UNION
 SELECT gap_id,'document',result_document_id FROM suggestions WHERE status='applied' AND result_document_id IS NOT NULL
 UNION
 SELECT gap_id,'review',target_document_id FROM suggestions WHERE status='draft' AND is_active AND superseded_at IS NULL
 UNION
 SELECT r.gap_id,w.entity_type,w.entity_id FROM runs r JOIN results w ON w.run_id=r.id
  WHERE w.entity_type IN ('task','document') AND w.detail_type<>'proposal'
 UNION
 SELECT r.gap_id,CASE p.status WHEN 'pending' THEN 'review' ELSE 'document' END,p.document_id
 FROM runs r JOIN docs_change_proposals p ON p.workspace_id=r.workspace_id AND p.agent_run_id=r.id
 WHERE p.status IN ('pending','applied')`, scope).Scan(&rows).Error
	return rows, err
}

// ImprovementTaskStates uses the canonical state type even for renamed or
// localized workflow columns, without loading comments, owners or bodies.
func (r *SupportCoverageRepository) ImprovementTaskStates(ctx context.Context, ws string, ids []string) ([]ImprovementTask, error) {
	var rows []ImprovementTask
	if len(ids) == 0 {
		return rows, nil
	}
	err := r.db.WithContext(ctx).Table("pm_tasks t").
		Select("t.id, t.name AS title, t.team_id, s.state_type AS status, t.archived, t.display_id, w.workspace_key").
		Joins("JOIN workspaces w ON w.id=t.workspace_id").
		Joins("LEFT JOIN pm_workflow_states s ON s.id=t.workflow_state_id AND s.workflow_id=t.workflow_id").
		Where("t.workspace_id=? AND t.id IN "+setOfIDs, ws, improvementIDs(ids)).Scan(&rows).Error
	return rows, err
}

// ImprovementLiveArticles limits comparison to articles with live snapshots.
func (r *SupportCoverageRepository) ImprovementLiveArticles(ctx context.Context, ids []string) ([]model.DocsHelpcenterArticle, error) {
	var articles []model.DocsHelpcenterArticle
	if len(ids) == 0 {
		return articles, nil
	}
	err := r.db.WithContext(ctx).Where("document_id IN ? AND (public_published_at IS NOT NULL OR customer_published_at IS NOT NULL)", ids).Find(&articles).Error
	return articles, err
}
