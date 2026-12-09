package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm"
)

// ListAliases lists shared and team inbox aliases in stable display order.
func (r *SupportEmailRouteRepository) ListAliases(ctx context.Context, workspaceID string) ([]model.SupportInboxAlias, error) {
	var aliases []model.SupportInboxAlias
	err := r.db.WithContext(ctx).Where("workspace_id = ?", workspaceID).Order("email").Find(&aliases).Error
	return aliases, err
}

var ErrInboxAliasExists = errors.New("this address is already an inbox alias")

// SaveAlias serializes alias changes with outbound delivery. An empty ID creates a new alias.
func (r *SupportEmailRouteRepository) SaveAlias(ctx context.Context, alias *model.SupportInboxAlias) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := LockSupportRouting(tx, alias.WorkspaceID); err != nil {
			return err
		}
		query := tx.Model(&model.SupportInboxAlias{}).Where("workspace_id = ? AND email = ?", alias.WorkspaceID, alias.Email)
		if alias.ID != "" {
			query = query.Where("id <> ?", alias.ID)
		}
		var count int64
		if err := query.Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return ErrInboxAliasExists
		}
		if alias.ID == "" {
			alias.ID = uuid.NewString()
			return tx.Create(alias).Error
		}
		result := tx.Model(&model.SupportInboxAlias{}).Where("id = ? AND workspace_id = ?", alias.ID, alias.WorkspaceID).
			Updates(map[string]any{"email": alias.Email, "mailbox_id": alias.MailboxID})
		if result.Error == nil && result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return result.Error
	})
}

// DeleteAlias removes only the workspace's selected alias.
func (r *SupportEmailRouteRepository) DeleteAlias(ctx context.Context, workspaceID, id string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := LockSupportRouting(tx, workspaceID); err != nil {
			return err
		}
		return tx.Where("workspace_id = ? AND id = ?", workspaceID, id).Delete(&model.SupportInboxAlias{}).Error
	})
}

// RecipientExclusions lists exact addresses owned by the workspace. A domain
// may also contain customers and is never an exclusion by itself.
func (r *SupportEmailRouteRepository) RecipientExclusions(ctx context.Context, workspaceID string) ([]string, error) {
	var addresses []string
	err := r.db.WithContext(ctx).Raw(`SELECT email AS address FROM support_inbox_aliases WHERE workspace_id = ?
 UNION SELECT inbound_address FROM support_email_routes WHERE workspace_id = ? AND active
 UNION SELECT source_address FROM support_email_routes WHERE workspace_id = ? AND active AND source_address IS NOT NULL
 UNION SELECT email FROM support_email_senders WHERE workspace_id = ?
 UNION SELECT forwarding_address FROM support_email_senders WHERE workspace_id = ? AND forwarding_address IS NOT NULL`, workspaceID, workspaceID, workspaceID, workspaceID, workspaceID).Scan(&addresses).Error
	return addresses, err
}
