package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// WorkspaceRepository handles database operations for workspaces and workspace members.
type WorkspaceRepository struct {
	db *gorm.DB
}

// NewWorkspaceRepository creates a new WorkspaceRepository.
func NewWorkspaceRepository(db *gorm.DB) *WorkspaceRepository {
	return &WorkspaceRepository{db: db}
}

// Create inserts a new workspace.
func (r *WorkspaceRepository) Create(ctx context.Context, name, slug, workspaceKey, ownerID string, organizationID *string, description, companyProductContext, websiteURL *string, timezone string, setupGoals []string) (*model.Workspace, error) {
	setupGoalKeys, _ := json.Marshal(setupGoals)
	ws := &model.Workspace{
		Name:                  name,
		Slug:                  slug,
		WorkspaceKey:          workspaceKey,
		OwnerID:               ownerID,
		OrganizationID:        organizationID,
		Description:           description,
		CompanyProductContext: companyProductContext,
		WebsiteURL:            websiteURL,
		Timezone:              timezone,
	}
	if err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(ws).Error; err != nil {
			return err
		}
		if len(setupGoals) > 0 {
			intent := model.SetupIntent{WorkspaceID: ws.ID, GoalKeys: string(setupGoalKeys)}
			if err := tx.Create(&intent).Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("create workspace: %w", err)
	}
	return ws, nil
}

// GetByKey returns a workspace by its workspace_key.
func (r *WorkspaceRepository) GetByKey(ctx context.Context, key string) (*model.Workspace, error) {
	ws := &model.Workspace{}
	err := r.db.WithContext(ctx).Where("workspace_key = ?", key).First(ws).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("get workspace by key: %w", err)
	}
	return ws, nil
}

// FindWorkspaceByKeyOrAlias resolves a workspace key, falling back to workspace_key_history for old aliases.
func (r *WorkspaceRepository) FindWorkspaceByKeyOrAlias(ctx context.Context, key string) (*model.Workspace, error) {
	// Try current key first.
	ws, err := r.GetByKey(ctx, key)
	if err != nil {
		return nil, err
	}
	if ws != nil {
		return ws, nil
	}

	// Fall back to alias lookup.
	var history model.WorkspaceKeyHistory
	err = r.db.WithContext(ctx).Where("old_key = ?", key).First(&history).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("find workspace by key alias: %w", err)
	}
	return r.GetByID(ctx, history.WorkspaceID)
}

// IsWorkspaceKeyAvailable checks that a key is not used in workspaces.workspace_key or workspace_key_history.old_key.
// excludeWorkspaceID allows the current workspace to be excluded from the check.
// orgID scopes the check to the organization (if provided).
func (r *WorkspaceRepository) IsWorkspaceKeyAvailable(ctx context.Context, key string, excludeWorkspaceID string, orgID *string) (bool, error) {
	// Check current keys.
	var wsCount int64
	q := r.db.WithContext(ctx).Model(&model.Workspace{}).Where("workspace_key = ?", key)
	if excludeWorkspaceID != "" {
		q = q.Where("id != ?", excludeWorkspaceID)
	}
	if orgID != nil {
		q = q.Where("organization_id = ?", *orgID)
	}
	if err := q.Count(&wsCount).Error; err != nil {
		return false, fmt.Errorf("check workspace key availability: %w", err)
	}
	if wsCount > 0 {
		return false, nil
	}

	// Check retired keys.
	var histCount int64
	hq := r.db.WithContext(ctx).Model(&model.WorkspaceKeyHistory{}).Where("old_key = ?", key)
	if orgID != nil {
		hq = hq.Joins("JOIN workspaces ON workspaces.id = workspace_key_history.workspace_id").
			Where("workspaces.organization_id = ?", *orgID)
	}
	if err := hq.Count(&histCount).Error; err != nil {
		return false, fmt.Errorf("check workspace key history: %w", err)
	}
	return histCount == 0, nil
}

// GetKeyHistory returns all key changes for a workspace, newest first.
func (r *WorkspaceRepository) GetKeyHistory(ctx context.Context, workspaceID string) ([]model.WorkspaceKeyHistory, error) {
	var records []model.WorkspaceKeyHistory
	err := r.db.WithContext(ctx).
		Where("workspace_id = ?", workspaceID).
		Order("changed_at DESC").
		Find(&records).Error
	if err != nil {
		return nil, fmt.Errorf("get workspace key history: %w", err)
	}
	return records, nil
}

// InsertKeyHistory records a workspace key change for alias resolution.
func (r *WorkspaceRepository) InsertKeyHistory(ctx context.Context, workspaceID, oldKey, newKey, changedBy string) error {
	record := &model.WorkspaceKeyHistory{
		WorkspaceID: workspaceID,
		OldKey:      oldKey,
		NewKey:      newKey,
		ChangedBy:   changedBy,
	}
	if err := r.db.WithContext(ctx).Create(record).Error; err != nil {
		return fmt.Errorf("insert workspace key history: %w", err)
	}
	return nil
}

// UpdateWorkspaceKey changes the workspace key and records the old key in history, all in one transaction.
func (r *WorkspaceRepository) UpdateWorkspaceKey(ctx context.Context, workspaceID, oldKey, newKey, changedBy string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&model.WorkspaceKeyHistory{
			WorkspaceID: workspaceID,
			OldKey:      oldKey,
			NewKey:      newKey,
			ChangedBy:   changedBy,
		}).Error; err != nil {
			return fmt.Errorf("insert key history: %w", err)
		}
		if err := tx.Model(&model.Workspace{}).Where("id = ?", workspaceID).Update("workspace_key", newKey).Error; err != nil {
			return fmt.Errorf("update workspace key: %w", err)
		}
		return nil
	})
}

// List returns all workspaces a user is an active member of, along with their role.
func (r *WorkspaceRepository) List(ctx context.Context, userID string, organizationID string) ([]model.WorkspaceWithRole, error) {
	var results []model.WorkspaceWithRole
	q := r.db.WithContext(ctx).
		Table("workspaces w").
		Select("w.id, w.name, w.slug, w.owner_id, w.organization_id, w.description, w.website_url, w.logo_url, w.timezone, w.link_previews_enabled, w.created_at, w.updated_at, wm.role").
		Joins("JOIN workspace_members wm ON w.id = wm.workspace_id").
		Where("wm.user_id = ? AND wm.status = ?", userID, model.WorkspaceMemberStatusActive)
	if organizationID != "" {
		q = q.Where("w.organization_id = ?", organizationID)
	}
	if err := q.Order("w.created_at ASC").Scan(&results).Error; err != nil {
		return nil, fmt.Errorf("list workspaces: %w", err)
	}
	if err := r.attachWorkspaceBillingSummaries(ctx, results); err != nil {
		return nil, err
	}
	return results, nil
}

func (r *WorkspaceRepository) attachWorkspaceBillingSummaries(ctx context.Context, workspaces []model.WorkspaceWithRole) error {
	if len(workspaces) == 0 {
		return nil
	}

	ids := make([]string, 0, len(workspaces))
	for _, ws := range workspaces {
		ids = append(ids, ws.ID)
	}

	var billings []model.WorkspaceBilling
	if err := r.db.WithContext(ctx).
		Where("workspace_id IN ?", ids).
		Find(&billings).Error; err != nil {
		if isMissingWorkspaceBillingTableError(err) {
			return nil
		}
		return fmt.Errorf("list workspace billing summaries: %w", err)
	}

	byWorkspaceID := make(map[string]model.WorkspaceBilling, len(billings))
	for _, billing := range billings {
		byWorkspaceID[billing.WorkspaceID] = billing
	}

	for i := range workspaces {
		billing, ok := byWorkspaceID[workspaces[i].ID]
		if !ok {
			continue
		}
		summary := workspaceBillingSummaryForList(billing)
		workspaces[i].Billing = &summary
	}
	return nil
}

func isMissingWorkspaceBillingTableError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "no such table: workspace_billing") ||
		strings.Contains(msg, `relation "workspace_billing" does not exist`)
}

func workspaceBillingSummaryForList(billing model.WorkspaceBilling) model.WorkspaceBillingSummaryForList {
	remaining := billing.IncludedCredits - billing.CreditsUsed
	if remaining < 0 {
		remaining = 0
	}

	return model.WorkspaceBillingSummaryForList{
		WorkspaceID:            billing.WorkspaceID,
		Plan:                   billing.Plan,
		Status:                 billing.Status,
		BillingInterval:        billing.BillingInterval,
		Trialing:               billing.Status == model.BillingStatusTrialing,
		TrialEndsAt:            billing.TrialEndsAt,
		CurrentPeriodStart:     billing.CurrentPeriodStart,
		CurrentPeriodEnd:       billing.CurrentPeriodEnd,
		IncludedCredits:        billing.IncludedCredits,
		CreditsUsed:            billing.CreditsUsed,
		CreditsRemaining:       remaining,
		OnDemandEnabled:        billing.OnDemandEnabled,
		OnDemandAvailable:      billing.Status == model.BillingStatusActive && billing.StripeCustomerID != nil && billing.StripeSubscriptionID != nil,
		Locked:                 billing.Status == model.BillingStatusTrialExpired || billing.Status == model.BillingStatusUnpaid || billing.Status == model.BillingStatusCanceled,
		ManageBillingEnabled:   billing.StripeCustomerID != nil,
		OnDemandBlocksInvoiced: billing.OnDemandBlocksInvoiced,
	}
}

func (r *WorkspaceRepository) CountBillableSeats(ctx context.Context, workspaceID string) (int64, error) {
	var count int64
	if err := r.db.WithContext(ctx).
		Model(&model.WorkspaceMember{}).
		Where("workspace_id = ? AND status IN ?", workspaceID, []string{
			model.WorkspaceMemberStatusActive,
			model.WorkspaceMemberStatusPending,
		}).
		Count(&count).Error; err != nil {
		return 0, fmt.Errorf("count billable workspace seats: %w", err)
	}
	return count, nil
}

// ListIDs returns all workspace IDs in creation order.
func (r *WorkspaceRepository) ListIDs(ctx context.Context) ([]string, error) {
	var ids []string
	if err := r.db.WithContext(ctx).
		Model(&model.Workspace{}).
		Order("created_at ASC").
		Pluck("id", &ids).Error; err != nil {
		return nil, fmt.Errorf("list workspace ids: %w", err)
	}
	return ids, nil
}

// GetByID returns a workspace by its ID.
func (r *WorkspaceRepository) GetByID(ctx context.Context, id string) (*model.Workspace, error) {
	ws := &model.Workspace{}
	err := r.db.WithContext(ctx).Where("id = ?", id).First(ws).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("get workspace by id: %w", err)
	}
	return ws, nil
}

// GetBySlug returns a workspace by its slug.
func (r *WorkspaceRepository) GetBySlug(ctx context.Context, slug string) (*model.Workspace, error) {
	ws := &model.Workspace{}
	err := r.db.WithContext(ctx).Where("slug = ?", slug).First(ws).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("get workspace by slug: %w", err)
	}
	return ws, nil
}

// GetTeamByID returns a workspace team by its ID.
func (r *WorkspaceRepository) GetTeamByID(ctx context.Context, workspaceID, teamID string) (*model.WorkspaceTeam, error) {
	team := &model.WorkspaceTeam{}
	err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND id = ?", workspaceID, teamID).
		First(team).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("get workspace team: %w", err)
	}
	return team, nil
}

// ListTeams returns all teams in a workspace.
func (r *WorkspaceRepository) ListTeams(ctx context.Context, workspaceID string) ([]model.WorkspaceTeam, error) {
	var teams []model.WorkspaceTeam
	err := r.db.WithContext(ctx).
		Where("workspace_id = ?", workspaceID).
		Order("name").
		Find(&teams).Error
	if err != nil {
		return nil, fmt.Errorf("list workspace teams: %w", err)
	}
	return teams, nil
}

// Update modifies workspace fields.
func (r *WorkspaceRepository) Update(ctx context.Context, id string, name, description, companyProductContext, websiteURL, logoURL, timezone *string, linkPreviewsEnabled *bool) (*model.Workspace, error) {
	updates := map[string]interface{}{}
	if linkPreviewsEnabled != nil {
		updates["link_previews_enabled"] = *linkPreviewsEnabled
	}
	if name != nil {
		updates["name"] = *name
	}
	if description != nil {
		updates["description"] = *description
	}
	if companyProductContext != nil {
		updates["company_product_context"] = *companyProductContext
	}
	if websiteURL != nil {
		if *websiteURL == "" {
			updates["website_url"] = nil
		} else {
			updates["website_url"] = *websiteURL
		}
	}
	if logoURL != nil {
		updates["logo_url"] = *logoURL
	}
	if timezone != nil {
		updates["timezone"] = *timezone
	}

	if err := r.db.WithContext(ctx).Model(&model.Workspace{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return nil, fmt.Errorf("update workspace: %w", err)
	}

	ws := &model.Workspace{}
	if err := r.db.WithContext(ctx).Where("id = ?", id).First(ws).Error; err != nil {
		return nil, fmt.Errorf("update workspace: %w", err)
	}
	return ws, nil
}

// Delete removes a workspace and all associated data via cascade deletion.
func (r *WorkspaceRepository) Delete(ctx context.Context, id string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var workspace model.Workspace
		if err := tx.Where("id = ?", id).First(&workspace).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return fmt.Errorf("load workspace %s: %w", id, err)
		}
		orgID := strings.TrimSpace(workspaceOrgID(workspace.OrganizationID))

		// Helper subqueries for indirect children.
		taskQ := "SELECT id FROM pm_tasks WHERE workspace_id = ?"
		epicQ := "SELECT id FROM pm_epics WHERE workspace_id = ?"
		sprintQ := "SELECT id FROM pm_sprints WHERE workspace_id = ?"
		objectiveQ := "SELECT id FROM pm_objectives WHERE workspace_id = ?"
		workflowQ := "SELECT id FROM pm_workflows WHERE workspace_id = ?"
		invitationQ := "SELECT id FROM workspace_invitations WHERE workspace_id = ?"
		teamQ := "SELECT id FROM workspace_teams WHERE workspace_id = ?"
		memberQ := "SELECT id FROM workspace_members WHERE workspace_id = ?"
		ticketQ := "SELECT id FROM support_conversations WHERE workspace_id = ?"

		queries := []string{
			// ── Phase 1: Indirect children (via subqueries) ──

			// Task children
			"DELETE FROM pm_task_owners WHERE task_id IN (" + taskQ + ")",
			"DELETE FROM pm_task_followers WHERE task_id IN (" + taskQ + ")",
			"DELETE FROM pm_task_labels WHERE task_id IN (" + taskQ + ")",
			"DELETE FROM pm_checklist_items WHERE task_id IN (" + taskQ + ")",
			"DELETE FROM pm_external_links WHERE task_id IN (" + taskQ + ")",

			// Comments (polymorphic via entity_id on tasks and epics)
			"DELETE FROM pm_comments WHERE entity_id IN (" + taskQ + ") OR entity_id IN (" + epicQ + ")",

			// Epic children
			"DELETE FROM pm_epic_labels WHERE epic_id IN (" + epicQ + ")",
			"DELETE FROM pm_epic_objectives WHERE epic_id IN (" + epicQ + ")",

			// Sprint label join table
			"DELETE FROM pm_sprint_labels WHERE sprint_id IN (" + sprintQ + ")",

			// Objective children
			"DELETE FROM pm_key_results WHERE objective_id IN (" + objectiveQ + ")",
			"DELETE FROM pm_objective_teams WHERE objective_id IN (" + objectiveQ + ")",
			"DELETE FROM pm_objective_owners WHERE objective_id IN (" + objectiveQ + ")",
			"DELETE FROM pm_objective_labels WHERE objective_id IN (" + objectiveQ + ")",

			// Workflow states
			"DELETE FROM pm_workflow_states WHERE workflow_id IN (" + workflowQ + ")",

			// Invitation pre-assignments
			"DELETE FROM invitation_team_preassignments WHERE invitation_id IN (" + invitationQ + ")",

			// Team-scoped settings
			"DELETE FROM pm_team_estimate_settings WHERE team_id IN (" + teamQ + ")",
			"DELETE FROM pm_team_field_visibility WHERE team_id IN (" + teamQ + ")",
			"DELETE FROM pm_team_repo_defaults WHERE team_id IN (" + teamQ + ")",

			// reward_profiles cascade from workspace_members; versioned migrations
			// never create the table, so it must not be named here.

			// Support messages (via conversations for FK ordering). Anonymized
			// conversations go first, as in SupportConversationRepository.Delete:
			// message triggers would otherwise update their read-only projections.
			"DELETE FROM support_conversations WHERE workspace_id = ? AND anonymized_at IS NOT NULL",
			"DELETE FROM support_messages WHERE conversation_id IN (" + ticketQ + ")",

			// ── Phase 2: Direct workspace_id tables ──

			// PM module
			"DELETE FROM pm_attachments WHERE workspace_id = ?",
			"DELETE FROM pm_activity_log WHERE workspace_id = ?",
			"DELETE FROM pm_tasks WHERE workspace_id = ?",
			"DELETE FROM pm_epics WHERE workspace_id = ?",
			"DELETE FROM pm_sprints WHERE workspace_id = ?",
			"DELETE FROM pm_labels WHERE workspace_id = ?",
			"DELETE FROM pm_objectives WHERE workspace_id = ?",
			"DELETE FROM pm_workflows WHERE workspace_id = ?",
			"DELETE FROM pm_epic_workflow_states WHERE workspace_id = ?",
			"DELETE FROM pm_views WHERE workspace_id = ?",
			"DELETE FROM pm_automations WHERE workspace_id = ?",
			"DELETE FROM pm_import_jobs WHERE workspace_id = ?",

			// Git module
			"DELETE FROM task_delivery_targets WHERE workspace_id = ?",
			"DELETE FROM task_git_links WHERE workspace_id = ?",
			"DELETE FROM git_repositories WHERE workspace_id = ?",

			// Agent module
			"DELETE FROM agent_run_artifacts WHERE workspace_id = ?",
			"DELETE FROM agent_runs WHERE workspace_id = ?",
			"DELETE FROM agents WHERE workspace_id = ?",
			"DELETE FROM agent_handoffs WHERE workspace_id = ?",

			// Support module
			"DELETE FROM support_inbox_views WHERE workspace_id = ?",
			"DELETE FROM support_conversations WHERE workspace_id = ?",
			"DELETE FROM support_widget_sessions WHERE workspace_id = ?",
			"DELETE FROM support_widget_installations WHERE workspace_id = ?",

			// Workspace structure
			"DELETE FROM team_workspace_memberships WHERE team_id IN (" + teamQ + ") OR workspace_member_id IN (" + memberQ + ")",
			"DELETE FROM workspace_managers WHERE workspace_id = ?",
			"DELETE FROM job_role_criteria WHERE workspace_id = ?",
			"DELETE FROM workspace_teams WHERE workspace_id = ?",
			"DELETE FROM workspace_settings WHERE workspace_id = ?",
			"DELETE FROM workspace_invitations WHERE workspace_id = ?",
			"DELETE FROM workspace_members WHERE workspace_id = ?",
			"DELETE FROM workspace_billing WHERE workspace_id = ?",

			// Clear user default workspace references
			"UPDATE users SET default_workspace_id = NULL WHERE default_workspace_id = ?",

			// Workspace key history
			"DELETE FROM workspace_key_history WHERE workspace_id = ?",
		}

		for _, q := range queries {
			argCount := strings.Count(q, "?")
			args := make([]interface{}, argCount)
			for i := range args {
				args[i] = id
			}
			if err := tx.Exec(q, args...).Error; err != nil {
				return fmt.Errorf("delete workspace %s: %w", id, err)
			}
		}
		// The list above orders known parent/child deletes; the sweep removes
		// rows from every other workspace-scoped table so none are orphaned.
		if tx.Dialector.Name() == "postgres" {
			if err := sweepWorkspaceRows(tx, id); err != nil {
				return fmt.Errorf("delete workspace %s: %w", id, err)
			}
		}
		if err := tx.Exec("DELETE FROM workspaces WHERE id = ?", id).Error; err != nil {
			return fmt.Errorf("delete workspace %s: %w", id, err)
		}

		if orgID != "" {
			if err := tx.Exec(`
				UPDATE git_integrations
				   SET active = false,
				       deleted_at = COALESCE(deleted_at, CURRENT_TIMESTAMP),
				       updated_at = CURRENT_TIMESTAMP
				 WHERE organization_id = ?
				   AND NOT EXISTS (
				         SELECT 1
				           FROM workspaces
				          WHERE organization_id = ?
				            AND id <> ?
				       )
			`, orgID, orgID, id).Error; err != nil {
				return fmt.Errorf("deactivate org git integrations for workspace %s: %w", id, err)
			}
		}

		return nil
	})
}

func workspaceOrgID(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// AddMember adds or activates a user as a workspace member.
func (r *WorkspaceRepository) AddMember(ctx context.Context, workspaceID, userID, role string) (*model.WorkspaceMember, error) {
	userRecord, err := r.getUserIdentity(ctx, userID)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	var member *model.WorkspaceMember
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		existing, err := r.findMemberTx(tx, workspaceID, userID, userRecord.Email)
		if err != nil {
			return err
		}

		if existing == nil {
			userIDCopy := userID
			member = &model.WorkspaceMember{
				WorkspaceID: workspaceID,
				UserID:      &userIDCopy,
				Email:       userRecord.Email,
				DisplayName: userRecord.FullName,
				Role:        role,
				Status:      model.WorkspaceMemberStatusActive,
				InvitedAt:   &now,
				AcceptedAt:  &now,
			}
			if err := tx.Create(member).Error; err != nil {
				return fmt.Errorf("add workspace member: %w", err)
			}
			return nil
		}

		existing.UserID = &userID
		existing.Email = userRecord.Email
		existing.DisplayName = userRecord.FullName
		existing.Role = role
		existing.Status = model.WorkspaceMemberStatusActive
		existing.AcceptedAt = &now
		if existing.InvitedAt == nil {
			existing.InvitedAt = &now
		}
		if err := tx.Save(existing).Error; err != nil {
			return fmt.Errorf("activate workspace member: %w", err)
		}
		member = existing
		return nil
	})
	if err != nil {
		return nil, err
	}
	return member, nil
}

// UpsertPendingMember creates or updates a pending member identity for an invitation.
func (r *WorkspaceRepository) UpsertPendingMember(ctx context.Context, workspaceID, email, role, invitedBy string) (*model.WorkspaceMember, error) {
	email = normalizeEmail(email)
	now := time.Now().UTC()
	var member *model.WorkspaceMember
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		existing, err := r.getMembershipByEmailTx(tx, workspaceID, email)
		if err != nil {
			return err
		}
		if existing == nil {
			member = &model.WorkspaceMember{
				WorkspaceID: workspaceID,
				Email:       email,
				DisplayName: email,
				Role:        role,
				Status:      model.WorkspaceMemberStatusPending,
				InvitedBy:   stringPtr(invitedBy),
				InvitedAt:   &now,
			}
			if err := tx.Create(member).Error; err != nil {
				return fmt.Errorf("create pending workspace member: %w", err)
			}
			return nil
		}

		if existing.Status != model.WorkspaceMemberStatusActive {
			existing.Status = model.WorkspaceMemberStatusPending
		}
		existing.Role = role
		existing.Email = email
		if strings.TrimSpace(existing.DisplayName) == "" {
			existing.DisplayName = email
		}
		existing.InvitedBy = stringPtr(invitedBy)
		if existing.InvitedAt == nil {
			existing.InvitedAt = &now
		}
		if err := tx.Save(existing).Error; err != nil {
			return fmt.Errorf("update pending workspace member: %w", err)
		}
		member = existing
		return nil
	})
	if err != nil {
		return nil, err
	}
	return member, nil
}

// ActivatePendingMember links a workspace member identity to a real user on invite acceptance.
func (r *WorkspaceRepository) ActivatePendingMember(ctx context.Context, workspaceID string, memberID *string, userID, email, displayName, role string) (*model.WorkspaceMember, error) {
	email = normalizeEmail(email)
	now := time.Now().UTC()
	var member *model.WorkspaceMember
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing *model.WorkspaceMember
		var err error
		if memberID != nil && *memberID != "" {
			existing, err = r.getMembershipByIDTx(tx, workspaceID, *memberID)
			if err != nil {
				return err
			}
		}
		if existing == nil {
			existing, err = r.findMemberTx(tx, workspaceID, userID, email)
			if err != nil {
				return err
			}
		}

		if existing == nil {
			userIDCopy := userID
			member = &model.WorkspaceMember{
				WorkspaceID: workspaceID,
				UserID:      &userIDCopy,
				Email:       email,
				DisplayName: displayName,
				Role:        role,
				Status:      model.WorkspaceMemberStatusActive,
				InvitedAt:   &now,
				AcceptedAt:  &now,
			}
			if err := tx.Create(member).Error; err != nil {
				return fmt.Errorf("create accepted workspace member: %w", err)
			}
			return nil
		}

		existing.UserID = &userID
		existing.Email = email
		existing.DisplayName = displayName
		existing.Role = role
		existing.Status = model.WorkspaceMemberStatusActive
		if existing.InvitedAt == nil {
			existing.InvitedAt = &now
		}
		existing.AcceptedAt = &now
		if err := tx.Save(existing).Error; err != nil {
			return fmt.Errorf("activate pending workspace member: %w", err)
		}
		member = existing
		return nil
	})
	if err != nil {
		return nil, err
	}
	return member, nil
}

// UpdateMemberStatus updates the lifecycle status for a workspace member.
func (r *WorkspaceRepository) UpdateMemberStatus(ctx context.Context, memberID, status string) error {
	if err := r.db.WithContext(ctx).
		Model(&model.WorkspaceMember{}).
		Where("id = ?", memberID).
		Update("status", status).Error; err != nil {
		return fmt.Errorf("update workspace member status: %w", err)
	}
	return nil
}

// GetMemberRole returns the role a user has in a workspace, or empty string if not an active member.
func (r *WorkspaceRepository) GetMemberRole(ctx context.Context, workspaceID, userID string) (string, error) {
	var m model.WorkspaceMember
	err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND user_id = ? AND status = ?", workspaceID, userID, model.WorkspaceMemberStatusActive).
		First(&m).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", nil
		}
		return "", fmt.Errorf("get member role: %w", err)
	}
	return m.Role, nil
}

// GetMembershipByID returns a workspace membership by membership ID.
func (r *WorkspaceRepository) GetMembershipByID(ctx context.Context, workspaceID, memberID string) (*model.WorkspaceMember, error) {
	return r.getMembershipByIDTx(r.db.WithContext(ctx), workspaceID, memberID)
}

// UpdateMemberRole updates the role for a workspace member.
func (r *WorkspaceRepository) UpdateMemberRole(ctx context.Context, workspaceID, memberID, role string) error {
	result := r.db.WithContext(ctx).
		Model(&model.WorkspaceMember{}).
		Where("workspace_id = ? AND id = ?", workspaceID, memberID).
		Update("role", role)
	if result.Error != nil {
		return fmt.Errorf("update workspace member role: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("member not found")
	}
	return nil
}

// UpdateSupportTaskPreferences updates the support task creation preferences for a workspace member.
func (r *WorkspaceRepository) UpdateSupportTaskPreferences(ctx context.Context, memberID string, teamID *string, dialogDismissed *bool, inboxID ...*string) error {
	updates := map[string]interface{}{}
	if teamID != nil {
		updates["support_default_team_id"] = teamID
	}
	if len(inboxID) > 0 && inboxID[0] != nil && teamID != nil {
		key := *inboxID[0]
		if r.db.Dialector.Name() == "postgres" {
			updates["support_task_team_by_inbox"] = gorm.Expr("jsonb_set(COALESCE(support_task_team_by_inbox, '{}'::jsonb), ARRAY[?]::text[], to_jsonb(CAST(? AS text)), true)", key, *teamID)
		} else {
			updates["support_task_team_by_inbox"] = gorm.Expr("json_set(COALESCE(support_task_team_by_inbox, '{}'), ?, ?)", "$."+key, *teamID)
		}
	}
	if dialogDismissed != nil {
		updates["support_task_dialog_dismissed"] = *dialogDismissed
	}
	if len(updates) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Model(&model.WorkspaceMember{}).Where("id = ?", memberID).Updates(updates).Error
}

// RemoveMember revokes an active workspace member and clears membership-specific state.
func (r *WorkspaceRepository) RemoveMember(ctx context.Context, workspaceID, memberID string) error {
	return r.RemoveMemberWithTasks(ctx, workspaceID, memberID, nil)
}

// RemoveMemberWithTasks performs an optional open-task handoff in the same transaction as revocation.
func (r *WorkspaceRepository) RemoveMemberWithTasks(ctx context.Context, workspaceID, memberID string, handoff func(*PMTaskRepository, string) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		member, err := r.getMembershipByIDTx(tx, workspaceID, memberID)
		if err != nil {
			return err
		}
		if member == nil {
			return fmt.Errorf("member not found")
		}

		if err := tx.Where("workspace_member_id = ?", memberID).Delete(&model.TeamWorkspaceMembership{}).Error; err != nil {
			return fmt.Errorf("delete team memberships: %w", err)
		}

		if member.UserID != nil && *member.UserID != "" {
			if err := tx.Exec(
				"UPDATE users SET default_workspace_id = NULL WHERE id = ? AND default_workspace_id = ?",
				*member.UserID,
				workspaceID,
			).Error; err != nil {
				return fmt.Errorf("clear default workspace: %w", err)
			}

			if err := tx.Where("workspace_id = ? AND user_id = ?", workspaceID, *member.UserID).
				Delete(&model.SupportTeammateStatusOverride{}).Error; err != nil {
				return fmt.Errorf("delete support teammate status override: %w", err)
			}
		}

		result := tx.Model(&model.WorkspaceMember{}).
			Where("workspace_id = ? AND id = ? AND status = ?", workspaceID, memberID, model.WorkspaceMemberStatusActive).
			Update("status", model.WorkspaceMemberStatusRevoked)
		if result.Error != nil {
			return fmt.Errorf("revoke workspace member: %w", result.Error)
		}
		if result.RowsAffected != 1 {
			return fmt.Errorf("member no longer active")
		}
		if handoff != nil && member.UserID != nil {
			return handoff(&PMTaskRepository{db: tx, inMutationTransaction: true}, *member.UserID)
		}
		return nil
	})
}

// CountMembersByRole returns the number of workspace members with a given role.
func (r *WorkspaceRepository) CountMembersByRole(ctx context.Context, workspaceID, role string) (int64, error) {
	var count int64
	if err := r.db.WithContext(ctx).
		Model(&model.WorkspaceMember{}).
		Where("workspace_id = ? AND role = ? AND status = ?", workspaceID, role, model.WorkspaceMemberStatusActive).
		Count(&count).Error; err != nil {
		return 0, fmt.Errorf("count workspace members by role: %w", err)
	}
	return count, nil
}

// ListMembers returns all active joined members of a workspace with user details.
func (r *WorkspaceRepository) ListMembers(ctx context.Context, workspaceID string) ([]model.MemberWithUser, error) {
	var results []model.MemberWithUser
	err := r.db.WithContext(ctx).
		Table("workspace_members wm").
		Select("wm.id, wm.user_id, wm.role, wm.email, COALESCE(NULLIF(wm.display_name, ''), u.full_name) AS full_name, u.totp_verified AS two_fa_enabled, u.avatar_url, u.avatar_style, u.avatar_seed, u.avatar_background_mode, u.avatar_background_color").
		Joins("JOIN users u ON u.id = wm.user_id").
		Where("wm.workspace_id = ? AND wm.status = ?", workspaceID, model.WorkspaceMemberStatusActive).
		Order("COALESCE(NULLIF(wm.display_name, ''), u.full_name) ASC").
		Scan(&results).Error
	if err != nil {
		return nil, fmt.Errorf("list workspace members: %w", err)
	}
	return results, nil
}

// GetWorkspaceMFAPolicy returns the workspace MFA policy plus whether the user
// has TOTP registered. Verified passkey sign-ins can still satisfy MFA at the
// token level, but the setup gate needs TOTP state to know whether it can ask
// for a code or must guide setup.
func (r *WorkspaceRepository) GetWorkspaceMFAPolicy(ctx context.Context, workspaceID, userID string) (model.WorkspaceMFAPolicy, error) {
	var row struct {
		EnforceTwoFactor bool
		TOTPVerified     bool
	}
	err := r.db.WithContext(ctx).
		Table("workspaces w").
		Select(`
			COALESCE(ws.enforce_two_factor, false) AS enforce_two_factor,
			COALESCE(u.totp_verified, false) AS totp_verified
		`).
		Joins("LEFT JOIN workspace_settings ws ON ws.workspace_id = w.id").
		Joins("JOIN workspace_members wm ON wm.workspace_id = w.id AND wm.user_id = ? AND wm.status = ?", userID, model.WorkspaceMemberStatusActive).
		Joins("JOIN users u ON u.id = wm.user_id").
		Where("w.id = ?", workspaceID).
		Scan(&row).Error
	if err != nil {
		return model.WorkspaceMFAPolicy{}, fmt.Errorf("get workspace mfa policy: %w", err)
	}
	return model.WorkspaceMFAPolicy{
		EnforceTwoFactor: row.EnforceTwoFactor,
		MFARequired:      row.EnforceTwoFactor,
		MFAEnabled:       row.TOTPVerified,
	}, nil
}

// UserHasEnforcedWorkspace returns true when the user is an active member of at
// least one workspace that currently requires MFA.
func (r *WorkspaceRepository) UserHasEnforcedWorkspace(ctx context.Context, userID string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).
		Table("workspace_members wm").
		Joins("JOIN workspace_settings ws ON ws.workspace_id = wm.workspace_id").
		Where("wm.user_id = ? AND wm.status = ? AND ws.enforce_two_factor = true", userID, model.WorkspaceMemberStatusActive).
		Count(&count).Error
	if err != nil {
		return false, fmt.Errorf("check enforced workspace membership: %w", err)
	}
	return count > 0, nil
}

// ListSupportAccessibleUserIDs returns active linked user IDs that can access the support module.
func (r *WorkspaceRepository) ListSupportAccessibleUserIDs(ctx context.Context, workspaceID string) ([]string, error) {
	var userIDs []string
	err := r.db.WithContext(ctx).
		Table("workspace_members wm").
		Joins("LEFT JOIN team_workspace_memberships twm ON twm.workspace_member_id = wm.id").
		Joins(
			"LEFT JOIN workspace_module_grants member_grant ON member_grant.workspace_id = wm.workspace_id AND member_grant.module = ? AND member_grant.subject_type = ? AND member_grant.subject_id = wm.id",
			model.ModuleSupport,
			model.ModuleGrantSubjectWorkspaceMember,
		).
		Joins(
			"LEFT JOIN workspace_module_grants team_grant ON team_grant.workspace_id = wm.workspace_id AND team_grant.module = ? AND team_grant.subject_type = ? AND team_grant.subject_id = twm.team_id",
			model.ModuleSupport,
			model.ModuleGrantSubjectTeam,
		).
		Where(
			"wm.workspace_id = ? AND wm.status = ? AND wm.user_id IS NOT NULL AND (wm.role IN ? OR member_grant.id IS NOT NULL OR team_grant.id IS NOT NULL)",
			workspaceID,
			model.WorkspaceMemberStatusActive,
			[]string{model.RoleOwner, model.RoleAdmin},
		).
		Distinct().
		Order("wm.user_id ASC").
		Pluck("wm.user_id", &userIDs).Error
	if err != nil {
		return nil, fmt.Errorf("list support accessible user ids: %w", err)
	}
	return userIDs, nil
}

// ListSupportAssignableMembers returns active linked users who can access support, optionally narrowed to a mailbox.
func (r *WorkspaceRepository) ListSupportAssignableMembers(ctx context.Context, workspaceID string, mailboxID *string) ([]model.AssignableMember, error) {
	var members []model.AssignableMember

	query := r.db.WithContext(ctx).
		Table("workspace_members wm").
		Select(`
			wm.id,
			wm.user_id,
			wm.role,
			wm.email,
			COALESCE(NULLIF(wm.display_name, ''), u.full_name, wm.email) AS display_name,
			u.avatar_url,
			u.avatar_style,
			u.avatar_seed,
			u.avatar_background_mode,
			u.avatar_background_color,
			wm.status,
			wm.invited_by,
			wm.invited_at,
			wm.accepted_at
		`).
		Joins("LEFT JOIN users u ON u.id = wm.user_id").
		Joins("LEFT JOIN team_workspace_memberships twm_support ON twm_support.workspace_member_id = wm.id").
		Joins(
			"LEFT JOIN workspace_module_grants member_grant ON member_grant.workspace_id = wm.workspace_id AND member_grant.module = ? AND member_grant.subject_type = ? AND member_grant.subject_id = wm.id",
			model.ModuleSupport,
			model.ModuleGrantSubjectWorkspaceMember,
		).
		Joins(
			"LEFT JOIN workspace_module_grants team_grant ON team_grant.workspace_id = wm.workspace_id AND team_grant.module = ? AND team_grant.subject_type = ? AND team_grant.subject_id = twm_support.team_id",
			model.ModuleSupport,
			model.ModuleGrantSubjectTeam,
		).
		Where("wm.workspace_id = ? AND wm.status = ? AND wm.user_id IS NOT NULL", workspaceID, model.WorkspaceMemberStatusActive).
		Where(
			"(wm.role IN ? OR member_grant.id IS NOT NULL OR team_grant.id IS NOT NULL)",
			[]string{model.RoleOwner, model.RoleAdmin},
		)

	if mailboxID != nil && strings.TrimSpace(*mailboxID) != "" {
		trimmedMailboxID := strings.TrimSpace(*mailboxID)
		query = query.Where(`
			(
				wm.role IN ?
				OR EXISTS (
					SELECT 1
					FROM support_mailbox_memberships smm
					WHERE smm.mailbox_id = ?
					  AND smm.workspace_member_id = wm.id
				)
				OR EXISTS (
					SELECT 1
					FROM support_mailboxes sm
					JOIN team_workspace_memberships twm_mailbox ON twm_mailbox.team_id = sm.linked_team_id
					WHERE sm.id = ?
					  AND twm_mailbox.workspace_member_id = wm.id
				)
			)
		`, []string{model.RoleOwner, model.RoleAdmin}, trimmedMailboxID, trimmedMailboxID)
	}

	// Deduplicate team/grant joins before sorting. PostgreSQL cannot order a
	// DISTINCT selection by expressions that are not in that selection.
	if err := r.db.WithContext(ctx).
		Table("(?) AS support_members", query.Distinct()).
		Order("LOWER(display_name) ASC, LOWER(email) ASC").
		Scan(&members).Error; err != nil {
		return nil, fmt.Errorf("list support assignable members: %w", err)
	}
	return members, nil
}

// ListAssignableMembers returns both joined and pending identities for PM assignment pickers.
func (r *WorkspaceRepository) ListAssignableMembers(ctx context.Context, workspaceID string) ([]model.AssignableMember, error) {
	var members []model.AssignableMember
	err := r.db.WithContext(ctx).
		Table("workspace_members wm").
		Select(`
			wm.id,
			wm.user_id,
			wm.role,
			wm.email,
			COALESCE(NULLIF(wm.display_name, ''), u.full_name, wm.email) AS display_name,
			u.avatar_url,
			u.avatar_style,
			u.avatar_seed,
			u.avatar_background_mode,
			u.avatar_background_color,
			wm.status,
			wm.invited_by,
			wm.invited_at,
			wm.accepted_at
		`).
		Joins("LEFT JOIN users u ON u.id = wm.user_id").
		Where("wm.workspace_id = ? AND wm.status IN ?", workspaceID, []string{model.WorkspaceMemberStatusActive, model.WorkspaceMemberStatusPending}).
		Order("CASE wm.status WHEN 'active' THEN 0 WHEN 'pending' THEN 1 ELSE 2 END, LOWER(COALESCE(NULLIF(wm.display_name, ''), u.full_name, wm.email)) ASC, LOWER(wm.email) ASC").
		Scan(&members).Error
	if err != nil {
		return nil, fmt.Errorf("list assignable workspace members: %w", err)
	}
	return members, nil
}

// GetMembership returns the active membership record for a user in a workspace.
func (r *WorkspaceRepository) GetMembership(ctx context.Context, workspaceID, userID string) (*model.WorkspaceMember, error) {
	m := &model.WorkspaceMember{}
	err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND user_id = ? AND status = ?", workspaceID, userID, model.WorkspaceMemberStatusActive).
		First(m).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("get membership: %w", err)
	}
	return m, nil
}

// GetAssignableMemberByID loads a workspace member identity by ID.
func (r *WorkspaceRepository) GetAssignableMemberByID(ctx context.Context, workspaceID, memberID string) (*model.AssignableMember, error) {
	var member model.AssignableMember
	err := r.db.WithContext(ctx).
		Table("workspace_members wm").
		Select(`
			wm.id,
			wm.user_id,
			wm.role,
			wm.email,
			wm.display_name,
			u.avatar_url,
			u.avatar_style,
			u.avatar_seed,
			u.avatar_background_mode,
			u.avatar_background_color,
			wm.status,
			wm.invited_by,
			wm.invited_at,
			wm.accepted_at
		`).
		Joins("LEFT JOIN users u ON u.id = wm.user_id").
		Where("wm.workspace_id = ? AND wm.id = ?", workspaceID, memberID).
		Scan(&member).Error
	if err != nil {
		return nil, fmt.Errorf("get assignable workspace member: %w", err)
	}
	if member.ID == "" {
		return nil, nil
	}
	return &member, nil
}

// ResolveMemberReference accepts either a workspace_member.id or a legacy user id and returns the member record.
func (r *WorkspaceRepository) ResolveMemberReference(ctx context.Context, workspaceID, reference string) (*model.WorkspaceMember, error) {
	reference = strings.TrimSpace(reference)
	if reference == "" {
		return nil, nil
	}

	m, err := r.getMembershipByIDTx(r.db.WithContext(ctx), workspaceID, reference)
	if err != nil {
		return nil, err
	}
	if m != nil {
		return m, nil
	}

	m, err = r.getMembershipByUserIDTx(r.db.WithContext(ctx), workspaceID, reference)
	if err != nil {
		return nil, err
	}
	return m, nil
}

func (r *WorkspaceRepository) getUserIdentity(ctx context.Context, userID string) (*model.User, error) {
	user := &model.User{}
	err := r.db.WithContext(ctx).
		Select("id, email, full_name").
		Where("id = ?", userID).
		First(user).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("user not found")
		}
		return nil, fmt.Errorf("get user identity: %w", err)
	}
	return user, nil
}

func (r *WorkspaceRepository) findMemberTx(tx *gorm.DB, workspaceID, userID, email string) (*model.WorkspaceMember, error) {
	if strings.TrimSpace(userID) != "" {
		member, err := r.getMembershipByUserIDTx(tx, workspaceID, userID)
		if err != nil {
			return nil, err
		}
		if member != nil {
			return member, nil
		}
	}
	if strings.TrimSpace(email) != "" {
		return r.getMembershipByEmailTx(tx, workspaceID, email)
	}
	return nil, nil
}

func (r *WorkspaceRepository) getMembershipByIDTx(tx *gorm.DB, workspaceID, memberID string) (*model.WorkspaceMember, error) {
	member := &model.WorkspaceMember{}
	err := tx.Where("workspace_id = ? AND id = ?", workspaceID, memberID).First(member).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("get membership by id: %w", err)
	}
	return member, nil
}

func (r *WorkspaceRepository) getMembershipByUserIDTx(tx *gorm.DB, workspaceID, userID string) (*model.WorkspaceMember, error) {
	member := &model.WorkspaceMember{}
	err := tx.Where("workspace_id = ? AND user_id = ?", workspaceID, userID).First(member).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("get membership by user id: %w", err)
	}
	return member, nil
}

func (r *WorkspaceRepository) getMembershipByEmailTx(tx *gorm.DB, workspaceID, email string) (*model.WorkspaceMember, error) {
	member := &model.WorkspaceMember{}
	err := tx.Where("workspace_id = ? AND LOWER(email) = LOWER(?)", workspaceID, normalizeEmail(email)).First(member).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("get membership by email: %w", err)
	}
	return member, nil
}

// GetActiveMembershipByEmail returns a linked, active workspace member for an
// email address. Pending/revoked invitations are deliberately excluded because
// inbound email from those addresses must not be attributed to a teammate.
func (r *WorkspaceRepository) GetActiveMembershipByEmail(ctx context.Context, workspaceID, email string) (*model.WorkspaceMember, error) {
	member := &model.WorkspaceMember{}
	err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND LOWER(email) = LOWER(?) AND status = ? AND user_id IS NOT NULL", workspaceID, normalizeEmail(email), model.WorkspaceMemberStatusActive).
		First(member).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("get active membership by email: %w", err)
	}
	return member, nil
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// GetUserIDByHandle resolves a @mention handle to a user ID within a workspace.
// It tries matching against user full_name (case-insensitive, dot-separated).
func (r *WorkspaceRepository) GetUserIDByHandle(ctx context.Context, workspaceID, handle string) (string, error) {
	// Convert handle like "john.doe" to "john doe" for name matching.
	namePattern := strings.ReplaceAll(handle, ".", " ")
	var userID string
	err := r.db.WithContext(ctx).
		Table("workspace_members").
		Joins("JOIN users ON users.id = workspace_members.user_id").
		Where("workspace_members.workspace_id = ? AND workspace_members.status = 'active'", workspaceID).
		Where("LOWER(users.full_name) = LOWER(?) OR LOWER(REPLACE(users.full_name, ' ', '.')) = LOWER(?)", namePattern, handle).
		Select("workspace_members.user_id").
		Limit(1).
		Scan(&userID).Error
	if err != nil {
		return "", err
	}
	return userID, nil
}

// GetTeamByHandle resolves a persisted team handle within a workspace.
func (r *WorkspaceRepository) GetTeamByHandle(ctx context.Context, workspaceID, handle string) (*model.WorkspaceTeam, error) {
	team := &model.WorkspaceTeam{}
	err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND LOWER(handle) = LOWER(?)", workspaceID, handle).
		First(team).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("get team by handle: %w", err)
	}
	return team, nil
}

// ListActiveTeamUserIDs returns active linked user accounts for a team in a workspace.
func (r *WorkspaceRepository) ListActiveTeamUserIDs(ctx context.Context, workspaceID, teamID string) ([]string, error) {
	var userIDs []string
	err := r.db.WithContext(ctx).
		Table("team_workspace_memberships twm").
		Joins("JOIN workspace_members wm ON wm.id = twm.workspace_member_id").
		Where("twm.team_id = ? AND wm.workspace_id = ? AND wm.status = ? AND wm.user_id IS NOT NULL",
			teamID, workspaceID, model.WorkspaceMemberStatusActive).
		Distinct().
		Order("wm.user_id ASC").
		Pluck("wm.user_id", &userIDs).Error
	if err != nil {
		return nil, fmt.Errorf("list active team user ids: %w", err)
	}
	return userIDs, nil
}

// ListActiveTeamIDsByUser returns all active team memberships in one query.
// It is used by discovery surfaces to avoid one membership query per team.
func (r *WorkspaceRepository) ListActiveTeamIDsByUser(ctx context.Context, workspaceID string) (map[string][]string, error) {
	var rows []struct {
		UserID string
		TeamID string
	}
	if err := r.db.WithContext(ctx).
		Table("team_workspace_memberships twm").
		Select("wm.user_id AS user_id, twm.team_id AS team_id").
		Joins("JOIN workspace_members wm ON wm.id = twm.workspace_member_id").
		Where("wm.workspace_id = ? AND wm.status = ? AND wm.user_id IS NOT NULL", workspaceID, model.WorkspaceMemberStatusActive).
		Order("wm.user_id ASC, twm.team_id ASC").
		Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("list active team ids by user: %w", err)
	}
	result := make(map[string][]string)
	for _, row := range rows {
		result[row.UserID] = append(result[row.UserID], row.TeamID)
	}
	return result, nil
}

// ListActiveUserIDsByRoles returns active linked workspace user IDs for the given roles.
func (r *WorkspaceRepository) ListActiveUserIDsByRoles(ctx context.Context, workspaceID string, roles []string) ([]string, error) {
	if len(roles) == 0 {
		return []string{}, nil
	}

	var userIDs []string
	err := r.db.WithContext(ctx).
		Table("workspace_members").
		Where("workspace_id = ? AND status = ? AND user_id IS NOT NULL AND role IN ?", workspaceID, model.WorkspaceMemberStatusActive, roles).
		Distinct().
		Order("user_id ASC").
		Pluck("user_id", &userIDs).Error
	if err != nil {
		return nil, fmt.Errorf("list active workspace user ids by roles: %w", err)
	}
	return userIDs, nil
}

// CanUserAccessPMTeams reports whether the user can read a PM entity scoped to the given teams.
// Admins and owners can read all entities. Members and viewers can only read entities in their teams.
// An empty team scope represents an admin-only entity.
func (r *WorkspaceRepository) CanUserAccessPMTeams(ctx context.Context, workspaceID, userID string, teamIDs []string) (bool, error) {
	var member struct {
		ID   string
		Role string
	}
	err := r.db.WithContext(ctx).
		Table("workspace_members").
		Select("id, role").
		Where("workspace_id = ? AND user_id = ? AND status = ?", workspaceID, userID, model.WorkspaceMemberStatusActive).
		Limit(1).
		Scan(&member).Error
	if err != nil {
		return false, fmt.Errorf("check workspace member access: %w", err)
	}
	if member.ID == "" {
		return false, nil
	}
	if member.Role == model.RoleOwner || member.Role == model.RoleAdmin {
		return true, nil
	}
	if len(teamIDs) == 0 {
		return false, nil
	}

	var count int64
	err = r.db.WithContext(ctx).
		Table("team_workspace_memberships").
		Where("workspace_member_id = ? AND team_id IN ?", member.ID, teamIDs).
		Count(&count).Error
	if err != nil {
		return false, fmt.Errorf("check team membership access: %w", err)
	}
	return count > 0, nil
}

func stringPtr(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	v := value
	return &v
}

func (r *WorkspaceRepository) OwnerEmailVerified(ctx context.Context, id string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&model.User{}).Where("id = ? AND email_verified_at IS NOT NULL AND suspended_at IS NULL", id).Count(&count).Error
	return count == 1, err
}
