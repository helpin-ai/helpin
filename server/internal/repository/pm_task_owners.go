package repository

import (
	"context"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/helpin-ai/helpin/server/internal/model"
)

const (
	// TaskOwnerUnassigned matches tasks without any assignment.
	TaskOwnerUnassigned = "unassigned"
	// TaskOwnerNoActive also includes tasks whose owners all lost access.
	TaskOwnerNoActive = "no_active_owner"
	// TaskOwnerDeactivated matches any former owner, including a co-owner.
	TaskOwnerDeactivated = "has_deactivated_owner"
)

// Owner predicates are alternatives within one filter, including saved views.
// Keep the special values out of the UUID comparisons on PostgreSQL.
func applyTaskOwnerMemberIDsFilter(q *gorm.DB, memberIDs []string) *gorm.DB {
	if len(memberIDs) == 0 {
		return q
	}
	const assigned = `SELECT 1 FROM pm_task_owners links
 JOIN workspace_members owner ON owner.user_id = links.user_id
 AND owner.workspace_id = pm_tasks.workspace_id WHERE links.task_id = pm_tasks.id`
	var ids []string
	var unassigned, noActive, deactivated bool
	for _, id := range memberIDs {
		switch id {
		case TaskOwnerUnassigned:
			unassigned = true
		case TaskOwnerNoActive:
			noActive = true
		case TaskOwnerDeactivated:
			deactivated = true
		default:
			ids = append(ids, id)
		}
	}
	alternatives := q.Session(&gorm.Session{NewDB: true})
	if noActive {
		alternatives = alternatives.Or("NOT EXISTS ("+assigned+" AND owner.status = ?)", model.WorkspaceMemberStatusActive)
	} else if unassigned {
		alternatives = alternatives.Or("NOT EXISTS (SELECT 1 FROM pm_task_owners links WHERE links.task_id = pm_tasks.id)")
	}
	if deactivated {
		alternatives = alternatives.Or("EXISTS ("+assigned+" AND owner.status IN ?)", []string{model.WorkspaceMemberStatusRevoked, model.WorkspaceMemberStatusInactive})
	}
	if len(ids) > 0 {
		alternatives = alternatives.Or("EXISTS ("+assigned+" AND owner.id IN ?)", ids)
	}
	return q.Where(alternatives)
}

// OwnerMembers resolves both member and legacy user references within the workspace.
// A former member can still identify an existing assignment.
func (r *PMTaskRepository) OwnerMembers(ctx context.Context, workspaceID string, refs []string) ([]model.WorkspaceMember, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	var members []model.WorkspaceMember
	q := r.db.WithContext(ctx).Select("id", "user_id", "status").
		Where("workspace_id = ? AND (id IN ? OR user_id IN ?)", workspaceID, refs, refs)
	if r.inMutationTransaction {
		q = q.Clauses(clause.Locking{Strength: "SHARE"})
	}
	if err := q.Find(&members).Error; err != nil {
		return nil, fmt.Errorf("read task owner memberships: %w", err)
	}
	return members, nil
}

// LockOwnerTask serializes single owner mutations with task edits and handoffs.
func (r *PMTaskRepository) LockOwnerTask(ctx context.Context, taskID string) error {
	var task model.PMTask
	return r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id = ?", taskID).First(&task).Error
}
