package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Associations written by the sidebar can point in either direction.
const associatedTaskIDs = `SELECT to_object_id FROM crm_associations
	WHERE workspace_id = ? AND from_object_type = 'support_conversation' AND from_object_id = ? AND to_object_type = 'task'
	UNION ALL SELECT from_object_id FROM crm_associations
	WHERE workspace_id = ? AND to_object_type = 'support_conversation' AND to_object_id = ? AND from_object_type = 'task'`

// ListLinkedTasks includes legacy primary-only links and returns one row per visible task.
func (r *SupportConversationRepository) ListLinkedTasks(ctx context.Context, workspaceID, conversationID string, teamIDs []string, query string, limit, offset int) ([]model.SupportLinkedTask, error) {
	q := r.db.WithContext(ctx).Table("pm_tasks t").
		Joins("JOIN support_conversations c ON c.workspace_id = t.workspace_id AND c.id = ?", conversationID).
		Joins("JOIN workspaces w ON w.id = t.workspace_id").
		Where("t.workspace_id = ? AND t.id IN (SELECT linked_task_id FROM support_conversations WHERE workspace_id = ? AND id = ? UNION ALL "+associatedTaskIDs+")",
			workspaceID, workspaceID, conversationID, workspaceID, conversationID, workspaceID, conversationID)
	if query != "" {
		q = q.Where(`LOWER(t.name) LIKE ? ESCAPE '\'`, supportSearchLikePattern(query))
	}
	if teamIDs != nil {
		q = q.Where("t.team_id IN ?", teamIDs)
	}
	var rows []struct {
		model.SupportLinkedTask
		WorkspaceKey string
		DisplayID    int
	}
	err := q.Select("t.id AS task_id, t.name, t.display_id, w.workspace_key, CASE WHEN t.id = c.linked_task_id THEN true ELSE false END AS is_primary").
		Order("is_primary DESC, t.display_id, t.id").Limit(limit).Offset(offset).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	tasks := make([]model.SupportLinkedTask, len(rows))
	for i, row := range rows {
		tasks[i] = row.SupportLinkedTask
		tasks[i].TaskKey = model.FormatTaskKey(row.WorkspaceKey, row.DisplayID)
	}
	return tasks, nil
}

// LinkTaskForHandoff keeps repeated links in their existing role. The first
// linked task becomes primary unless the caller expressly asks for a related link.
func (r *SupportConversationRepository) LinkTaskForHandoff(ctx context.Context, workspaceID, conversationID, taskID string, relatedOnly bool) (added, primary bool, err error) {
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		conversation, err := lockConversationTaskLinks(tx, workspaceID, conversationID)
		if err != nil {
			return err
		}
		if conversation.LinkedTaskID != nil && *conversation.LinkedTaskID == taskID {
			primary = true
			return nil
		}
		var linked bool
		if err := tx.Raw("SELECT EXISTS (SELECT 1 WHERE ? IN ("+associatedTaskIDs+"))", taskID, workspaceID, conversationID, workspaceID, conversationID).Scan(&linked).Error; err != nil || linked {
			return err
		}
		if !relatedOnly && conversation.LinkedTaskID == nil {
			err := setInitialLinkedTask(tx, conversation, taskID)
			switch {
			case err == nil:
				primary = true
			case !errors.Is(err, ErrSupportAIControlConflict):
				return err
			}
		}
		assoc := &model.CRMAssociation{WorkspaceID: workspaceID, FromObjectType: model.CRMObjectSupportConversation, FromObjectID: conversationID, ToObjectType: model.CRMObjectTask, ToObjectID: taskID}
		added, err = NewCRMAssociationRepository(tx).CreateIfMissing(ctx, assoc)
		return err
	})
	return added, primary, err
}

// Lock before reading associations so a concurrent additive link is visible
// to the following statement, even when it did not change the conversation row.
func lockConversationTaskLinks(tx *gorm.DB, workspaceID, conversationID string) (*model.SupportConversation, error) {
	var conversation model.SupportConversation
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "workspace_id", "linked_task_id", "ai_control_version").
		Where("workspace_id = ? AND id = ? AND merged_into_id IS NULL", workspaceID, conversationID).Take(&conversation).Error
	return &conversation, err
}

// SetInitialLinkedTask preserves any primary or related work selected during creation.
func (r *SupportConversationRepository) SetInitialLinkedTask(ctx context.Context, conversation *model.SupportConversation, taskID string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := lockConversationTaskLinks(tx, conversation.WorkspaceID, conversation.ID); err != nil {
			return err
		}
		return setInitialLinkedTask(tx, conversation, taskID)
	})
}

func setInitialLinkedTask(tx *gorm.DB, conversation *model.SupportConversation, taskID string) error {
	result := tx.Model(&model.SupportConversation{}).
		Where("id = ? AND workspace_id = ? AND ai_control_version = ? AND merged_into_id IS NULL AND linked_task_id IS NULL",
			conversation.ID, conversation.WorkspaceID, conversation.AIControlVersion).
		Where("NOT EXISTS (SELECT 1 FROM pm_tasks WHERE workspace_id = ? AND id IN ("+associatedTaskIDs+"))",
			conversation.WorkspaceID, conversation.WorkspaceID, conversation.ID, conversation.WorkspaceID, conversation.ID).
		Update("linked_task_id", taskID)
	if result.Error != nil {
		return fmt.Errorf("set initial linked task: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrSupportAIControlConflict
	}
	return nil
}

// ReplacePrimaryTask compares the primary with the caller's observation in the same write.
func (r *SupportConversationRepository) ReplacePrimaryTask(ctx context.Context, conversation *model.SupportConversation, taskID, expected string) (bool, error) {
	q := r.db.WithContext(ctx).Model(&model.SupportConversation{}).
		Where("id = ? AND workspace_id = ? AND ai_control_version = ? AND merged_into_id IS NULL", conversation.ID, conversation.WorkspaceID, conversation.AIControlVersion)
	if expected == "none" {
		q = q.Where("linked_task_id IS NULL")
	} else {
		q = q.Where("CAST(linked_task_id AS TEXT) = ?", expected)
	}
	result := q.Update("linked_task_id", taskID)
	return result.RowsAffected == 1, result.Error
}
