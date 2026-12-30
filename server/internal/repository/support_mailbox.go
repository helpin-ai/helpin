package repository

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
)

type SupportMailboxRepository struct {
	db *gorm.DB
}

func NewSupportMailboxRepository(db *gorm.DB) *SupportMailboxRepository {
	return &SupportMailboxRepository{db: db}
}

func supportMailboxAccessCondition(mailboxAlias string) string {
	return fmt.Sprintf(`(
		EXISTS (
			SELECT 1
			FROM support_mailbox_memberships smm
			JOIN workspace_members wm_explicit ON wm_explicit.id = smm.workspace_member_id
			WHERE smm.mailbox_id = %s.id
			  AND smm.workspace_member_id = ?
			  AND wm_explicit.status = 'active'
		)
		OR EXISTS (
			SELECT 1
			FROM team_workspace_memberships twm
			JOIN workspace_members wm_team ON wm_team.id = twm.workspace_member_id
			WHERE twm.team_id = %s.linked_team_id
			  AND twm.workspace_member_id = ?
			  AND wm_team.status = 'active'
		)
	)`, mailboxAlias, mailboxAlias)
}

func supportMailboxEffectiveMemberCountExpr(mailboxAlias string) string {
	return fmt.Sprintf(`(
		SELECT COUNT(DISTINCT wm.id)
		FROM workspace_members wm
		WHERE wm.workspace_id = %s.workspace_id
		  AND wm.status = 'active'
		  AND (
			EXISTS (
				SELECT 1
				FROM support_mailbox_memberships smm
				WHERE smm.mailbox_id = %s.id
				  AND smm.workspace_member_id = wm.id
			)
			OR EXISTS (
				SELECT 1
				FROM team_workspace_memberships twm
				WHERE twm.team_id = %s.linked_team_id
				  AND twm.workspace_member_id = wm.id
			)
		  )
	)`, mailboxAlias, mailboxAlias, mailboxAlias)
}

func (r *SupportMailboxRepository) Create(ctx context.Context, mailbox *model.SupportMailbox) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var maxPosition int
		if err := tx.Model(&model.SupportMailbox{}).
			Where("workspace_id = ?", mailbox.WorkspaceID).
			Select("COALESCE(MAX(position), -1)").
			Scan(&maxPosition).Error; err != nil {
			return fmt.Errorf("load support mailbox position: %w", err)
		}
		mailbox.Position = maxPosition + 1
		if err := tx.Create(mailbox).Error; err != nil {
			return fmt.Errorf("create support mailbox: %w", err)
		}
		return nil
	})
}

func (r *SupportMailboxRepository) Update(ctx context.Context, mailbox *model.SupportMailbox) error {
	if err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := LockSupportRouting(tx, mailbox.WorkspaceID); err != nil {
			return err
		}
		if err := tx.Save(mailbox).Error; err != nil || mailbox.Active {
			return err
		}
		var actorID *string
		if actor := authorization.GetActor(ctx); actor != nil && actor.UserID != "" {
			actorID = &actor.UserID
		}
		if err := tx.Model(&model.SupportEmailRoute{}).
			Where("workspace_id = ? AND mailbox_id = ? AND active = ?", mailbox.WorkspaceID, mailbox.ID, true).
			Updates(map[string]any{"active": false, "archived_at": mailbox.UpdatedAt, "archived_by_id": actorID}).Error; err != nil {
			return fmt.Errorf("pause inbox forwarding: %w", err)
		}
		return tx.Model(&model.SupportTriageRule{}).
			Where("workspace_id = ? AND target_mailbox_id = ? AND active = ?", mailbox.WorkspaceID, mailbox.ID, true).
			Update("active", false).Error
	}); err != nil {
		return fmt.Errorf("update support mailbox: %w", err)
	}
	return nil
}

func (r *SupportMailboxRepository) GetByID(ctx context.Context, workspaceID, mailboxID string) (*model.SupportMailbox, error) {
	var mailbox model.SupportMailbox
	if err := r.baseMailboxQuery(ctx).
		Where("sm.workspace_id = ? AND sm.id = ?", workspaceID, mailboxID).
		First(&mailbox).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("get support mailbox: %w", err)
	}
	return &mailbox, nil
}

func (r *SupportMailboxRepository) GetByHandle(ctx context.Context, workspaceID, handle string) (*model.SupportMailbox, error) {
	var mailbox model.SupportMailbox
	if err := r.baseMailboxQuery(ctx).
		Where("sm.workspace_id = ? AND LOWER(sm.handle) = LOWER(?)", workspaceID, handle).
		First(&mailbox).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("get support mailbox by handle: %w", err)
	}
	return &mailbox, nil
}

func (r *SupportMailboxRepository) ListByWorkspace(ctx context.Context, workspaceID string, includeArchived bool) ([]model.SupportMailbox, error) {
	query := r.baseMailboxQuery(ctx).Where("sm.workspace_id = ?", workspaceID)
	if !includeArchived {
		query = query.Where("sm.active = ?", true)
	}
	var mailboxes []model.SupportMailbox
	if err := query.Order("sm.position ASC, sm.created_at ASC").Find(&mailboxes).Error; err != nil {
		return nil, fmt.Errorf("list support mailboxes: %w", err)
	}
	return mailboxes, nil
}

func (r *SupportMailboxRepository) ListAccessible(ctx context.Context, workspaceID, workspaceMemberID, role string, includeArchived bool) ([]model.SupportMailbox, error) {
	query := r.baseMailboxQuery(ctx).Where("sm.workspace_id = ?", workspaceID)
	if !includeArchived {
		query = query.Where("sm.active = ?", true)
	}

	isElevated := role == model.RoleOwner || role == model.RoleAdmin
	if scope := authorization.GetSupportAgentScope(ctx); scope != nil {
		query = applySupportAgentMailboxAccess(query, "sm", scope)
	} else if !isElevated {
		query = query.Where(supportMailboxAccessCondition("sm"), workspaceMemberID, workspaceMemberID)
	}

	var mailboxes []model.SupportMailbox
	if err := query.Order("sm.position ASC, sm.created_at ASC").Find(&mailboxes).Error; err != nil {
		return nil, fmt.Errorf("list accessible support mailboxes: %w", err)
	}
	return mailboxes, nil
}

func (r *SupportMailboxRepository) Reorder(ctx context.Context, workspaceID string, mailboxIDs []string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for index, mailboxID := range mailboxIDs {
			if err := tx.Model(&model.SupportMailbox{}).
				Where("workspace_id = ? AND id = ?", workspaceID, mailboxID).
				Update("position", index).Error; err != nil {
				return fmt.Errorf("reorder support mailbox: %w", err)
			}
		}
		return nil
	})
}

func (r *SupportMailboxRepository) ReplaceMembers(ctx context.Context, mailboxID string, workspaceMemberIDs []string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("mailbox_id = ?", mailboxID).Delete(&model.SupportMailboxMembership{}).Error; err != nil {
			return fmt.Errorf("clear support mailbox members: %w", err)
		}
		for _, workspaceMemberID := range workspaceMemberIDs {
			memberID := strings.TrimSpace(workspaceMemberID)
			if memberID == "" {
				continue
			}
			if err := tx.Create(&model.SupportMailboxMembership{
				MailboxID:         mailboxID,
				WorkspaceMemberID: memberID,
			}).Error; err != nil {
				return fmt.Errorf("create support mailbox membership: %w", err)
			}
		}
		return nil
	})
}

func (r *SupportMailboxRepository) AddMembers(ctx context.Context, mailboxID string, workspaceMemberIDs []string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, workspaceMemberID := range workspaceMemberIDs {
			memberID := strings.TrimSpace(workspaceMemberID)
			if memberID == "" {
				continue
			}
			record := &model.SupportMailboxMembership{
				MailboxID:         mailboxID,
				WorkspaceMemberID: memberID,
			}
			if err := tx.Where("mailbox_id = ? AND workspace_member_id = ?", mailboxID, memberID).
				FirstOrCreate(record).Error; err != nil {
				return fmt.Errorf("add support mailbox member: %w", err)
			}
		}
		return nil
	})
}

func (r *SupportMailboxRepository) ListMembers(ctx context.Context, mailboxID string) ([]model.SupportMailboxMember, error) {
	var members []model.SupportMailboxMember
	if err := r.db.WithContext(ctx).
		Table("support_mailbox_memberships smm").
		Joins("JOIN workspace_members wm ON wm.id = smm.workspace_member_id").
		Joins("LEFT JOIN users u ON u.id = wm.user_id").
		Where("smm.mailbox_id = ? AND wm.status = ?", mailboxID, model.WorkspaceMemberStatusActive).
		Order("COALESCE(NULLIF(wm.display_name, ''), u.full_name, wm.email) ASC").
		Select(`
			smm.workspace_member_id,
			wm.user_id,
			wm.email,
			COALESCE(NULLIF(wm.display_name, ''), u.full_name, wm.email) AS display_name,
			u.avatar_url,
			u.avatar_style,
			u.avatar_seed,
			u.avatar_background_mode,
			u.avatar_background_color,
			wm.role
		`).
		Scan(&members).Error; err != nil {
		return nil, fmt.Errorf("list support mailbox members: %w", err)
	}
	return members, nil
}

func (r *SupportMailboxRepository) ListActiveMemberUserIDs(ctx context.Context, workspaceID, mailboxID string) ([]string, error) {
	var userIDs []string
	if err := r.db.WithContext(ctx).
		Table("workspace_members wm").
		Where("wm.workspace_id = ? AND wm.status = ? AND wm.user_id IS NOT NULL", workspaceID, model.WorkspaceMemberStatusActive).
		Where(`(
			EXISTS (
				SELECT 1
				FROM support_mailbox_memberships smm
				WHERE smm.mailbox_id = ?
				  AND smm.workspace_member_id = wm.id
			)
			OR EXISTS (
				SELECT 1
				FROM support_mailboxes sm
				JOIN team_workspace_memberships twm ON twm.team_id = sm.linked_team_id
				WHERE sm.id = ?
				  AND twm.workspace_member_id = wm.id
			)
		)`, mailboxID, mailboxID).
		Distinct().
		Order("wm.user_id ASC").
		Pluck("wm.user_id", &userIDs).Error; err != nil {
		return nil, fmt.Errorf("list support mailbox member user ids: %w", err)
	}
	return userIDs, nil
}

func (r *SupportMailboxRepository) ImportLinkedTeamMembers(ctx context.Context, workspaceID, mailboxID, teamID string) ([]string, error) {
	var memberIDs []string
	if err := r.db.WithContext(ctx).
		Table("team_workspace_memberships twm").
		Joins("JOIN workspace_members wm ON wm.id = twm.workspace_member_id").
		Where("twm.team_id = ? AND wm.workspace_id = ? AND wm.status = ?", teamID, workspaceID, model.WorkspaceMemberStatusActive).
		Order("twm.workspace_member_id ASC").
		Pluck("twm.workspace_member_id", &memberIDs).Error; err != nil {
		return nil, fmt.Errorf("load linked team members for support mailbox: %w", err)
	}
	if len(memberIDs) == 0 {
		return []string{}, nil
	}
	if err := r.AddMembers(ctx, mailboxID, memberIDs); err != nil {
		return nil, err
	}
	return memberIDs, nil
}

func (r *SupportMailboxRepository) IsMember(ctx context.Context, mailboxID, workspaceMemberID string) (bool, error) {
	var count int64
	if err := r.db.WithContext(ctx).
		Table("support_mailboxes sm").
		Where("sm.id = ? AND sm.active = ?", mailboxID, true).
		Where(supportMailboxAccessCondition("sm"), workspaceMemberID, workspaceMemberID).
		Count(&count).Error; err != nil {
		return false, fmt.Errorf("check support mailbox membership: %w", err)
	}
	return count > 0, nil
}

// WorkspaceUnreadCount pairs a workspace ID with the count of open conversations
// containing unread customer replies in that workspace.
type WorkspaceUnreadCount struct {
	WorkspaceID string `gorm:"column:workspace_id"`
	UnreadCount int    `gorm:"column:unread_count"`
}

type SupportInboxScopeCounts struct {
	ScopeID              string `gorm:"column:scope_id"`
	TotalCount           int    `gorm:"column:total_count"`
	UnreadCount          int    `gorm:"column:unread_count"`
	NeedsHumanReplyCount int    `gorm:"column:needs_human_reply_count"`
}

// CountScopes derives every accessible mailbox counter in one aggregate query.
// It replaces the previous three-query-per-mailbox loop.
func (r *SupportMailboxRepository) CountScopes(ctx context.Context, workspaceID, userID string, mailboxIDs []string) (map[string]SupportInboxScopeCounts, error) {
	if counts, enabled, err := r.countMaterializedScopes(ctx, workspaceID, userID, mailboxIDs); err != nil {
		return nil, err
	} else if enabled {
		return counts, nil
	}
	if r.db.Dialector.Name() == "postgres" {
		return r.countLegacyScopes(ctx, workspaceID, mailboxIDs)
	}

	humanCondition := conversationHumanInboxCondition("sc")
	query := r.db.WithContext(ctx).
		Table("support_conversations sc").Where("sc.merged_into_id IS NULL").
		Joins(`LEFT JOIN support_conversation_user_states personal_state
			ON personal_state.conversation_id = sc.id
		   AND personal_state.workspace_id = sc.workspace_id
		   AND personal_state.user_id = ?`, nullableSupportUserID(userID)).
		Where("sc.workspace_id = ?", workspaceID).
		Where("sc.mailbox_id IS NULL OR sc.mailbox_id IN ?", mailboxIDs).
		Group("COALESCE(CAST(sc.mailbox_id AS TEXT), 'shared')").
		Select(fmt.Sprintf(`
			COALESCE(CAST(sc.mailbox_id AS TEXT), 'shared') AS scope_id,
			SUM(CASE WHEN %s THEN 1 ELSE 0 END) AS total_count,
			SUM(CASE WHEN %s AND (COALESCE(personal_state.unread_customer_message_count, 0) > 0 OR COALESCE(personal_state.manually_unread, false)) THEN 1 ELSE 0 END) AS unread_count,
			SUM(CASE WHEN sc.needs_human_reply AND sc.snoozed_until IS NULL THEN 1 ELSE 0 END) AS needs_human_reply_count
		`, humanCondition, humanCondition))

	var rows []SupportInboxScopeCounts
	if err := query.Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("count support inbox scopes: %w", err)
	}
	counts := make(map[string]SupportInboxScopeCounts, len(rows))
	for _, row := range rows {
		counts[row.ScopeID] = row
	}
	return counts, nil
}

func (r *SupportMailboxRepository) countLegacyScopes(ctx context.Context, workspaceID string, mailboxIDs []string) (map[string]SupportInboxScopeCounts, error) {
	humanCondition := conversationHumanInboxCondition("conversation")
	query := fmt.Sprintf(`
		SELECT COALESCE(conversation.mailbox_id::TEXT, 'shared') AS scope_id,
			COUNT(*) FILTER (WHERE %s) AS total_count,
			COUNT(*) FILTER (WHERE %s AND EXISTS (
				SELECT 1 FROM support_messages message
				WHERE message.conversation_id = conversation.id
				  AND message.deleted_at IS NULL
				  AND message.system_event_type IS NULL
				  AND message.is_internal = FALSE
				  AND message.sender_type = 'customer'
				  AND message.message_type = 'reply'
				  AND message.created_at > COALESCE(conversation.team_last_seen_at, '1970-01-01 00:00:00')
			)) AS unread_count,
			COUNT(*) FILTER (WHERE conversation.needs_human_reply AND conversation.snoozed_until IS NULL) AS needs_human_reply_count
		FROM support_conversations conversation
		WHERE conversation.workspace_id = ? AND conversation.merged_into_id IS NULL
		  AND (conversation.mailbox_id IS NULL OR conversation.mailbox_id IN ?)
		GROUP BY COALESCE(conversation.mailbox_id::TEXT, 'shared')`, humanCondition, humanCondition)
	var rows []SupportInboxScopeCounts
	if err := r.db.WithContext(ctx).Raw(query, workspaceID, mailboxIDs).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("count legacy support inbox scopes: %w", err)
	}
	counts := make(map[string]SupportInboxScopeCounts, len(rows))
	for _, row := range rows {
		counts[row.ScopeID] = row
	}
	return counts, nil
}

func (r *SupportMailboxRepository) countMaterializedScopes(ctx context.Context, workspaceID, userID string, mailboxIDs []string) (map[string]SupportInboxScopeCounts, bool, error) {
	if r.db.Dialector.Name() != "postgres" {
		return nil, false, nil
	}
	var mode string
	if err := r.db.WithContext(ctx).Table("support_inbox_state_rollouts").
		Select("mode").Where("workspace_id = ?", workspaceID).Scan(&mode).Error; err != nil {
		return nil, false, fmt.Errorf("load support inbox rollout mode: %w", err)
	}
	if mode != "v2" {
		return nil, false, nil
	}
	scopes := append([]string{"shared"}, mailboxIDs...)
	var rows []SupportInboxScopeCounts
	err := r.db.WithContext(ctx).Table("support_inbox_counter_buckets bucket").
		Select(`bucket.mailbox_scope_id AS scope_id,
			COALESCE(SUM(bucket.total_count) FILTER (WHERE bucket.audience_type = 'shared'), 0) AS total_count,
			COALESCE(SUM(bucket.unread_count) FILTER (WHERE bucket.audience_type = 'user'), 0) AS unread_count,
			COALESCE(SUM(bucket.needs_human_reply_count) FILTER (WHERE bucket.audience_type = 'shared'), 0) AS needs_human_reply_count`).
		Where("bucket.workspace_id = ? AND bucket.bucket_type = 'core' AND bucket.bucket_id = 'inbox'", workspaceID).
		Where("bucket.mailbox_scope_id IN ?", scopes).
		Where("(bucket.audience_type = 'shared' AND bucket.audience_id = 'shared') OR (bucket.audience_type = 'user' AND bucket.audience_id = ?)", userID).
		Group("bucket.mailbox_scope_id").Scan(&rows).Error
	if err != nil {
		return nil, true, fmt.Errorf("count materialized support inbox scopes: %w", err)
	}
	counts := make(map[string]SupportInboxScopeCounts, len(rows))
	for _, row := range rows {
		counts[row.ScopeID] = row
	}
	return counts, true, nil
}

// CountUnreadByWorkspacesForUser returns personal unread totals without
// touching the messages table. Mailbox authorization is applied in the same
// query so a revoked private inbox cannot leak through the workspace badge.
func (r *SupportMailboxRepository) CountUnreadByWorkspacesForUser(ctx context.Context, userID string) ([]WorkspaceUnreadCount, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, nil
	}
	materializedRows := []WorkspaceUnreadCount{}
	if r.db.Dialector.Name() == "postgres" {
		if err := r.db.WithContext(ctx).Raw(`
			SELECT bucket.workspace_id, COALESCE(SUM(bucket.unread_count), 0) AS unread_count
			FROM support_inbox_counter_buckets bucket
			JOIN support_inbox_state_rollouts rollout
			  ON rollout.workspace_id = bucket.workspace_id AND rollout.mode = 'v2'
			JOIN workspace_members member
			  ON member.workspace_id = bucket.workspace_id
			 AND member.user_id = ? AND member.status = 'active'
			WHERE bucket.audience_type = 'user'
			  AND bucket.audience_id = ?
			  AND bucket.bucket_type = 'core'
			  AND bucket.bucket_id = 'support'
			  AND (bucket.mailbox_scope_id = 'shared' OR EXISTS (
				SELECT 1 FROM support_mailboxes mailbox
				WHERE mailbox.id::TEXT = bucket.mailbox_scope_id
				  AND mailbox.active = TRUE
				  AND (
					EXISTS (SELECT 1 FROM support_mailbox_memberships membership
						WHERE membership.mailbox_id = mailbox.id
						  AND membership.workspace_member_id = member.id)
					OR EXISTS (SELECT 1 FROM team_workspace_memberships team_membership
						WHERE team_membership.team_id = mailbox.linked_team_id
						  AND team_membership.workspace_member_id = member.id)
				  )
			  ))
			GROUP BY bucket.workspace_id`, userID, userID).
			Scan(&materializedRows).Error; err != nil {
			return nil, fmt.Errorf("count materialized support unread by workspace: %w", err)
		}
		var legacyRows []WorkspaceUnreadCount
		if err := r.db.WithContext(ctx).Raw(`
			SELECT conversation.workspace_id, COUNT(*) AS unread_count
			FROM support_conversations conversation
			JOIN workspace_members member
			  ON member.workspace_id = conversation.workspace_id
			 AND member.user_id = ? AND member.status = 'active'
			LEFT JOIN support_inbox_state_rollouts rollout
			  ON rollout.workspace_id = conversation.workspace_id
			WHERE COALESCE(rollout.mode, 'legacy') <> 'v2' AND conversation.merged_into_id IS NULL
			  AND conversation.status NOT IN ('resolved', 'spam')
			  AND NOT (`+conversationResolvedByAICondition("conversation")+`)
			  AND EXISTS (
				SELECT 1 FROM support_messages message
				WHERE message.conversation_id = conversation.id
				  AND message.deleted_at IS NULL
				  AND message.system_event_type IS NULL
				  AND message.is_internal = FALSE
				  AND message.sender_type = 'customer'
				  AND message.message_type = 'reply'
				  AND message.created_at > COALESCE(conversation.team_last_seen_at, '1970-01-01 00:00:00')
			  )
			  AND (conversation.mailbox_id IS NULL OR EXISTS (
				SELECT 1 FROM support_mailboxes mailbox
				WHERE mailbox.id = conversation.mailbox_id AND mailbox.active = TRUE
				  AND (
					EXISTS (SELECT 1 FROM support_mailbox_memberships membership
						WHERE membership.mailbox_id = mailbox.id AND membership.workspace_member_id = member.id)
					OR EXISTS (SELECT 1 FROM team_workspace_memberships team_membership
						WHERE team_membership.team_id = mailbox.linked_team_id AND team_membership.workspace_member_id = member.id)
				  )
			  ))
			GROUP BY conversation.workspace_id`, userID).Scan(&legacyRows).Error; err != nil {
			return nil, fmt.Errorf("count legacy support unread by workspace: %w", err)
		}
		return append(materializedRows, legacyRows...), nil
	}

	query := r.db.WithContext(ctx).
		Table("support_conversation_user_states personal_state").
		Select("personal_state.workspace_id AS workspace_id, COUNT(*) AS unread_count").
		Joins("INNER JOIN support_conversations sc ON sc.id = personal_state.conversation_id AND sc.workspace_id = personal_state.workspace_id").
		Joins(`INNER JOIN workspace_members wm
			ON wm.workspace_id = personal_state.workspace_id
			AND wm.user_id = ?
			AND wm.status = 'active'`, userID).
		Where("personal_state.user_id = ?", userID).
		Where("(personal_state.unread_customer_message_count > 0 OR personal_state.manually_unread = ?)", true).
		Where("sc.merged_into_id IS NULL").Where("sc.status NOT IN ?", []string{model.SupportConversationStatusResolved, model.SupportConversationStatusSpam}).
		Where("NOT (" + conversationResolvedByAICondition("sc") + ")").
		Where(`sc.mailbox_id IS NULL OR EXISTS (
			SELECT 1
			FROM support_mailboxes allowed_mailbox
			WHERE allowed_mailbox.id = sc.mailbox_id
			  AND allowed_mailbox.active = true
			  AND (
				EXISTS (
					SELECT 1 FROM support_mailbox_memberships smm
					WHERE smm.mailbox_id = allowed_mailbox.id
					  AND smm.workspace_member_id = wm.id
				)
				OR EXISTS (
					SELECT 1 FROM team_workspace_memberships twm
					WHERE twm.team_id = allowed_mailbox.linked_team_id
					  AND twm.workspace_member_id = wm.id
				)
			  )
		)`).
		Group("personal_state.workspace_id")

	var rows []WorkspaceUnreadCount
	if err := query.Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("count support unread by workspace: %w", err)
	}
	return rows, nil
}

func (r *SupportMailboxRepository) CountUnread(ctx context.Context, workspaceID string, mailboxID *string) (int, error) {
	query := r.db.WithContext(ctx).Table("support_conversations sc").Where("sc.merged_into_id IS NULL").Where("sc.workspace_id = ? AND sc.status NOT IN ?", workspaceID, []string{model.SupportConversationStatusResolved, model.SupportConversationStatusSpam})
	if mailboxID == nil {
		query = query.Where("sc.mailbox_id IS NULL")
	} else {
		query = query.Where("sc.mailbox_id = ?", *mailboxID)
	}
	query = query.Where(conversationHumanInboxCondition("sc"))

	var count int64
	if err := query.Where(`
		(
			SELECT COUNT(*)
			FROM support_messages sm
			WHERE sm.conversation_id = sc.id
			  AND sm.is_internal = false
			  AND sm.sender_type = 'customer'
			  AND sm.message_type = 'reply'
			  AND sm.created_at > COALESCE(sc.team_last_seen_at, ?)
		) > 0
	`, "1970-01-01 00:00:00").Count(&count).Error; err != nil {
		return 0, fmt.Errorf("count support mailbox unread: %w", err)
	}
	return int(count), nil
}

func (r *SupportMailboxRepository) CountWorkload(ctx context.Context, workspaceID string, mailboxID *string) (int, error) {
	query := r.db.WithContext(ctx).
		Table("support_conversations sc").Where("sc.merged_into_id IS NULL").
		Where("sc.workspace_id = ?", workspaceID).
		Where(conversationHumanInboxCondition("sc"))
	if mailboxID == nil {
		query = query.Where("sc.mailbox_id IS NULL")
	} else {
		query = query.Where("sc.mailbox_id = ?", *mailboxID)
	}

	var count int64
	if err := query.Count(&count).Error; err != nil {
		return 0, fmt.Errorf("count support mailbox workload: %w", err)
	}
	return int(count), nil
}

// CountNeedsHumanReply returns the shared customer-response workload for one
// authorization-safe mailbox scope from the conversation projection.
func (r *SupportMailboxRepository) CountNeedsHumanReply(ctx context.Context, workspaceID string, mailboxID *string) (int, error) {
	query := r.db.WithContext(ctx).
		Table("support_conversations sc").Where("sc.merged_into_id IS NULL").
		Where("sc.workspace_id = ? AND sc.needs_human_reply = ?", workspaceID, true).
		Where("sc.merged_into_id IS NULL").Where("sc.status NOT IN ?", []string{model.SupportConversationStatusResolved, model.SupportConversationStatusSpam})
	if mailboxID == nil {
		query = query.Where("sc.mailbox_id IS NULL")
	} else {
		query = query.Where("sc.mailbox_id = ?", *mailboxID)
	}

	var count int64
	if err := query.Count(&count).Error; err != nil {
		return 0, fmt.Errorf("count support mailbox human attention: %w", err)
	}
	return int(count), nil
}

func (r *SupportMailboxRepository) SelectRoundRobinOwnerUserID(ctx context.Context, workspaceID, mailboxID string) (*string, error) {
	type row struct {
		UserID string
	}

	var result row
	if err := r.db.WithContext(ctx).Raw(`
		SELECT wm.user_id
		FROM workspace_members wm
		LEFT JOIN support_conversations sc
		  ON sc.workspace_id = ?
		 AND sc.mailbox_id = ?
		 AND sc.assigned_user_id = wm.user_id
		WHERE wm.workspace_id = ?
		  AND wm.status = ?
		  AND wm.user_id IS NOT NULL
		  AND (
			EXISTS (
				SELECT 1
				FROM support_mailbox_memberships smm
				WHERE smm.mailbox_id = ?
				  AND smm.workspace_member_id = wm.id
			)
			OR EXISTS (
				SELECT 1
				FROM support_mailboxes sm
				JOIN team_workspace_memberships twm ON twm.team_id = sm.linked_team_id
				WHERE sm.id = ?
				  AND twm.workspace_member_id = wm.id
			)
		  )
		GROUP BY wm.user_id
		ORDER BY COALESCE(MAX(sc.created_at), '1970-01-01 00:00:00') ASC, wm.user_id ASC
		LIMIT 1
	`, workspaceID, mailboxID, workspaceID, model.WorkspaceMemberStatusActive, mailboxID, mailboxID).Scan(&result).Error; err != nil {
		return nil, fmt.Errorf("select support mailbox round robin owner: %w", err)
	}
	if strings.TrimSpace(result.UserID) == "" {
		return nil, nil
	}
	return &result.UserID, nil
}

func (r *SupportMailboxRepository) baseMailboxQuery(ctx context.Context) *gorm.DB {
	return r.db.WithContext(ctx).
		Table("support_mailboxes sm").
		Joins("LEFT JOIN workspace_teams wt ON wt.id = sm.linked_team_id").
		Select(fmt.Sprintf(`
			sm.*,
			wt.name AS linked_team_name,
			%s AS member_count
		`, supportMailboxEffectiveMemberCountExpr("sm")))
}
