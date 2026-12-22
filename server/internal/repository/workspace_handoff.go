package repository

import (
	"context"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// ListDeactivatedMembers returns display identities only, never email, role,
// invite details, or the identities of unaccepted invitations.
func (r *WorkspaceRepository) ListDeactivatedMembers(ctx context.Context, workspaceID string) ([]model.AssignableMember, error) {
	members := []model.AssignableMember{}
	err := r.db.WithContext(ctx).Table("workspace_members wm").
		Select(`wm.id, wm.user_id, wm.status,
 COALESCE(NULLIF(NULLIF(TRIM(wm.display_name), ''), wm.email), NULLIF(u.full_name,''), 'Former member') AS display_name,
 u.avatar_url, u.avatar_style, u.avatar_seed, u.avatar_background_mode, u.avatar_background_color`).
		Joins("JOIN users u ON u.id = wm.user_id").
		Where("wm.workspace_id = ? AND wm.status IN ?", workspaceID, []string{model.WorkspaceMemberStatusRevoked, model.WorkspaceMemberStatusInactive}).
		Order("display_name, wm.id").Scan(&members).Error
	if err != nil {
		return nil, fmt.Errorf("read deactivated member names: %w", err)
	}
	return members, nil
}

func openOwnerTasks(db *gorm.DB, workspaceID, userID string) *gorm.DB {
	return db.Model(&model.PMTask{}).
		Where("workspace_id = ? AND archived = FALSE AND completed = FALSE", workspaceID).
		Where("EXISTS (SELECT 1 FROM pm_task_owners o WHERE o.task_id = pm_tasks.id AND o.user_id = ?)", userID)
}

// MemberTaskImpact counts only open tasks and checks for other active co-owners.
func (r *PMTaskRepository) MemberTaskImpact(ctx context.Context, workspaceID, userID string) (model.MemberTaskImpact, error) {
	var impact model.MemberTaskImpact
	err := openOwnerTasks(r.db.WithContext(ctx), workspaceID, userID).
		Select(`COUNT(*) AS open, COUNT(CASE WHEN NOT EXISTS (
 SELECT 1 FROM pm_task_owners o JOIN workspace_members wm ON wm.user_id = o.user_id
 WHERE o.task_id = pm_tasks.id AND wm.workspace_id = pm_tasks.workspace_id AND wm.status = ? AND o.user_id <> ?
 ) THEN 1 END) AS sole_active`, model.WorkspaceMemberStatusActive, userID).Scan(&impact).Error
	return impact, err
}

// LockOpenOwnerTasks serializes a handoff with ordinary owner updates.
func (r *PMTaskRepository) LockOpenOwnerTasks(ctx context.Context, workspaceID, userID string) ([]model.PMTask, error) {
	var tasks []model.PMTask
	err := openOwnerTasks(r.db.WithContext(ctx), workspaceID, userID).
		Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "workspace_id", "display_id", "name", "team_id", "task_type").
		Order("id").Find(&tasks).Error
	return tasks, err
}
