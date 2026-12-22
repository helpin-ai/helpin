package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
)

// ImprovementRuns includes every turn of the attached thread, coverage runs
// and delegated steps. A document merely mentioned in chat is not a result.
func (r *SupportCoverageRepository) ImprovementRuns(ctx context.Context, ws, gap, user string) (string, []string, error) {
	db := r.db.WithContext(ctx)
	var chats []model.DockChat
	if err := db.Select("id", "user_id", "archived_at").
		Where("workspace_id = ? AND coverage_gap_id = ? AND visibility = ? AND module_id = ?", ws, gap, model.DockChatVisibilityModule, model.ModuleSupport).
		Find(&chats).Error; err != nil {
		return "", nil, err
	}
	var thread string
	var chatIDs []string
	for _, chat := range chats {
		chatIDs = append(chatIDs, chat.ID)
		if chat.ArchivedAt == nil {
			thread = "read_only"
			if chat.UserID == user {
				thread = "continue"
			}
		}
	}
	var steps []string
	if len(chatIDs) > 0 {
		var plans []model.CommandBarPlanRecord
		if err := db.Select("run_ids_by_step").Where("workspace_id = ? AND dock_chat_id IN ?", ws, chatIDs).Find(&plans).Error; err != nil {
			return "", nil, err
		}
		for _, plan := range plans {
			var runs map[string]string
			if err := json.Unmarshal(plan.RunIDsByStep, &runs); err != nil {
				return "", nil, fmt.Errorf("read improvement plan steps: %w", err)
			}
			for _, id := range runs {
				if uuid.Validate(id) == nil {
					steps = append(steps, id)
				}
			}
		}
	}
	var runIDs []string
	err := db.Model(&model.AgentRun{}).Where("workspace_id = ?", ws).
		Where("(target_type = ? AND target_id = ?) OR dock_chat_id IN ? OR id IN ?", "support_coverage_gap", gap, chatIDs, steps).
		Pluck("id", &runIDs).Error
	return thread, runIDs, err
}

func (r *SupportCoverageRepository) ImprovementResults(ctx context.Context, ws string, runs []string) ([]model.AgentRunWorkResult, error) {
	if len(runs) == 0 {
		return nil, nil
	}
	return NewAgentRunRepository(r.db).WorkResults(ctx, ws, runs)
}

func (r *SupportCoverageRepository) ImprovementDocuments(ctx context.Context, ws string, ids []string) ([]model.DocsDocument, error) {
	return NewDocsDocumentRepository(r.db).ListByIDs(ctx, ws, ids)
}

// Fetch only proposals produced in this improvement. A different pending
// proposal on the same document belongs to its own review.
func (r *SupportCoverageRepository) ImprovementProposals(ctx context.Context, ws string, runs, docs []string) ([]model.DocsChangeProposal, error) {
	if len(runs) == 0 || len(docs) == 0 {
		return nil, nil
	}
	var proposals []model.DocsChangeProposal
	err := r.db.WithContext(ctx).Select("id", "document_id", "status").
		Where("workspace_id = ? AND agent_run_id IN ? AND document_id IN ?", ws, runs, docs).
		Order("created_at DESC, id DESC").Find(&proposals).Error
	return proposals, err
}

type ImprovementTask struct {
	ID           string
	Title        string
	DisplayID    int
	WorkspaceKey string
	TeamID       *string
	Team         string
	Owners       []string `gorm:"-"`
	Status       string
	Archived     bool
}

// Either association direction may also duplicate the original linked_task_id.
const improvementTaskLinksSQL = `
		WITH threads AS (?)
		SELECT linked_task_id AS task_id, id AS conversation_id FROM threads WHERE linked_task_id IS NOT NULL
		UNION
		SELECT a.to_object_id, t.id FROM threads t JOIN crm_associations a ON a.from_object_id = t.id
		WHERE a.workspace_id = ? AND a.from_object_type = 'support_conversation' AND a.to_object_type = 'task'
		UNION
		SELECT a.from_object_id, t.id FROM threads t JOIN crm_associations a ON a.to_object_id = t.id
		WHERE a.workspace_id = ? AND a.to_object_type = 'support_conversation' AND a.from_object_type = 'task'`

// CompletedCoverageTaskNames is only for matching incident evidence locally.
// Never expose private task details to the analyzer, its output or the queue.
func (r *SupportCoverageRepository) CompletedCoverageTaskNames(ctx context.Context, ws, conversation string, after time.Time) ([]string, error) {
	db := r.db.WithContext(ctx)
	thread := db.Table("support_conversations").Select("id, linked_task_id").
		Where("workspace_id=? AND id=?", ws, conversation)
	var names []string
	err := db.Raw(`SELECT t.name FROM pm_tasks t JOIN (`+improvementTaskLinksSQL+`) links ON links.task_id=t.id
		WHERE t.workspace_id=? AND t.completed AND t.completed_at > ?
		ORDER BY t.completed_at DESC, t.id LIMIT 12`, thread, ws, ws, ws, after).Scan(&names).Error
	return names, err
}

// Include accessible conversations beyond the latest 50 evidence excerpts.
func (r *SupportCoverageRepository) ImprovementTaskLinks(ctx context.Context, actor authorization.Actor, gap string) (map[string][]string, error) {
	links := make(map[string][]string)
	ws := actor.WorkspaceID
	threads := readableImprovementConversations(r.db.WithContext(ctx), actor).
		Select("c.id, c.linked_task_id").
		Where("c.id IN (SELECT e.conversation_id FROM support_gap_evidence e WHERE e.workspace_id = ? AND e.gap_id = ?)", ws, gap)
	var rows []struct{ TaskID, ConversationID string }
	err := r.db.WithContext(ctx).Raw(improvementTaskLinksSQL+" ORDER BY 1, 2", threads, ws, ws).Scan(&rows).Error
	for _, row := range rows {
		links[row.TaskID] = append(links[row.TaskID], row.ConversationID)
	}
	return links, err
}

func (r *SupportCoverageRepository) ImprovementTasks(ctx context.Context, ws string, ids []string) ([]ImprovementTask, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var rows []ImprovementTask
	err := r.db.WithContext(ctx).Table("pm_tasks t").
		Select("t.id, t.name AS title, t.display_id, w.workspace_key, t.team_id, team.name AS team, s.name AS status, t.archived").
		Joins("JOIN workspaces w ON w.id = t.workspace_id").
		Joins("LEFT JOIN workspace_teams team ON team.id = t.team_id AND team.workspace_id = t.workspace_id").
		Joins("LEFT JOIN pm_workflow_states s ON s.id = t.workflow_state_id AND s.workflow_id = t.workflow_id").
		Where("t.workspace_id = ? AND t.id IN ?", ws, ids).Order("t.display_id ASC, t.id ASC").Scan(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	var owners []struct{ TaskID, Name string }
	err = r.db.WithContext(ctx).Table("pm_task_owners o").
		Select("o.task_id, COALESCE(NULLIF(u.full_name, ''), u.email) AS name").
		Joins("JOIN pm_tasks t ON t.id = o.task_id AND t.workspace_id = ?", ws).
		Joins("JOIN workspace_members wm ON wm.workspace_id = t.workspace_id AND wm.user_id = o.user_id").
		Joins("JOIN users u ON u.id = o.user_id").
		Where("o.task_id IN ?", ids).Order("o.created_at, o.user_id").Scan(&owners).Error
	if err != nil {
		return nil, err
	}
	names := make(map[string][]string)
	for _, owner := range owners {
		names[owner.TaskID] = append(names[owner.TaskID], owner.Name)
	}
	for i := range rows {
		rows[i].Owners = names[rows[i].ID]
	}
	return rows, nil
}
