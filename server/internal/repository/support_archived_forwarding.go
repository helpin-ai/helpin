package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// ErrInboxPaused prevents a stale inbound worker from opening a new conversation.
var ErrInboxPaused = errors.New("inbox no longer accepts new email")

func (r *SupportEmailRouteRepository) withActiveInbox(ctx context.Context, workspace string, id *string, fn func(*gorm.DB) error) error {
	if id == nil {
		return fn(r.db.WithContext(ctx))
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := CheckInboundInbox(tx, workspace, *id, ""); err != nil {
			return err
		}
		return fn(tx)
	})
}

// CheckInboundInbox serializes the final delivery check with archive and restore.
func CheckInboundInbox(tx *gorm.DB, workspace, mailbox, route string) error {
	if err := LockSupportRouting(tx, workspace); err != nil {
		return err
	}
	q := tx.Table("support_mailboxes m").Where("m.workspace_id = ? AND m.id = ? AND m.active = ?", workspace, mailbox, true)
	if route != "" {
		q = q.Joins("JOIN support_email_routes r ON r.mailbox_id=m.id AND r.workspace_id=m.workspace_id").
			Where("r.id = ? AND r.active = ? AND r.archived_at IS NULL", route, true)
	}
	var n int64
	if err := q.Count(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		return ErrInboxPaused
	}
	return nil
}

// LoadArchivedForwarding exposes only the addresses and counters to the admin list.
func (r *SupportEmailRouteRepository) LoadArchivedForwarding(ctx context.Context, workspace string, boxes []model.SupportMailbox) error {
	var rows []model.SupportEmailRoute
	if err := r.db.WithContext(ctx).Select("mailbox_id", "inbound_address", "source_address", "archived_at", "archived_inbound_count", "archived_last_inbound_at").
		Where("workspace_id = ? AND archived_at IS NOT NULL AND active = ?", workspace, false).Find(&rows).Error; err != nil {
		return fmt.Errorf("load archived forwarding: %w", err)
	}
	byID := make(map[string]*model.SupportMailbox, len(boxes))
	for i := range boxes {
		byID[boxes[i].ID] = &boxes[i]
	}
	for _, row := range rows {
		if row.MailboxID == nil {
			continue
		}
		if box := byID[*row.MailboxID]; box != nil {
			box.ArchivedForwarding = &model.ArchivedForwarding{
				SourceAddress: row.SourceAddress, InboundAddress: row.InboundAddress, Since: *row.ArchivedAt,
				Count: row.ArchivedInboundCount, LastReceivedAt: row.ArchivedLastInboundAt,
			}
		}
	}
	return nil
}

// InboundRoute also recognizes reserved addresses. They must never fall
// through to an unrelated To/Cc recipient or the shared sender lookup.
func (r *SupportEmailRouteRepository) InboundRoute(ctx context.Context, key, address string) (*model.SupportEmailRoute, error) {
	q := r.baseQuery(ctx).Where("(ser.active = ? OR ser.archived_at IS NOT NULL)", true)
	if key != "" {
		q = q.Where("ser.route_key = ?", strings.TrimSpace(key))
	} else {
		q = q.Where("LOWER(ser.inbound_address) = LOWER(?)", strings.TrimSpace(address))
	}
	var route model.SupportEmailRoute
	if err := q.Limit(1).Find(&route).Error; err != nil {
		return nil, fmt.Errorf("resolve inbound address: %w", err)
	}
	if route.ID == "" {
		return nil, nil
	}
	return &route, nil
}

// PruneForwardReceipts drops only the empty retry markers. The due index
// covers kind, status and available_at, including after a route is restored.
func (r *SupportInboundJobRepository) PruneForwardReceipts(ctx context.Context, now time.Time) error {
	return r.db.WithContext(ctx).
		Where("kind = 'archived_forward' AND status = 'completed' AND available_at < ?", now.Add(-30*24*time.Hour)).
		Delete(&model.SupportInboundJob{}).Error
}

// IgnoreForward atomically deduplicates a provider delivery and counts it.
// Already queued mail can cross the archive boundary. Clear its bytes too.
func (r *SupportEmailRouteRepository) IgnoreForward(ctx context.Context, route *model.SupportEmailRoute, jobID string, now time.Time) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := LockSupportRouting(tx, route.WorkspaceID); err != nil {
			return err
		}
		job := model.SupportInboundJob{ID: jobID, Kind: "archived_forward", WorkspaceID: &route.WorkspaceID, Status: "completed", AvailableAt: now}
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&job)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			pending := tx.Model(&model.SupportInboundJob{}).
				Where("id = ? AND kind = 'email' AND workspace_id = ? AND status IN ? AND email_log_id IS NULL AND recovery_requested_at IS NULL",
					jobID, route.WorkspaceID, []string{"pending", "processing"}).
				Updates(map[string]any{"kind": "archived_forward", "status": "completed", "payload": "", "lease_token": "", "last_error": "", "conversation_id": nil, "available_at": now})
			if pending.Error != nil || pending.RowsAffected == 0 {
				return pending.Error
			}
		}
		return tx.Model(&model.SupportEmailRoute{}).
			Where("id = ? AND workspace_id = ? AND archived_at IS NOT NULL AND active = ?", route.ID, route.WorkspaceID, false).
			Updates(map[string]any{"archived_inbound_count": gorm.Expr("archived_inbound_count + 1"), "archived_last_inbound_at": now}).Error
	})
}
