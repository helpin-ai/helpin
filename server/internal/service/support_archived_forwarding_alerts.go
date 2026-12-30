package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

const archivedForwardingEntity = "support_archived_forwarding"
const archivedForwardingOpsThreshold = 1000

func adminEmailNotice(entity string) bool {
	return entity == emailHealthEntity || entity == archivedForwardingEntity
}

// Require fresh traffic after each boundary. An idle route should never
// produce a reminder simply because time passed.
func forwardingAlertStage(r model.SupportEmailRoute) int {
	if r.ArchivedAt == nil || r.ArchivedLastInboundAt == nil || r.ArchivedInboundCount == 0 {
		return 0
	}
	if r.ArchivedInboundCount <= r.ArchiveAlertCount {
		return r.ArchiveAlertStage
	}
	elapsed := r.ArchivedLastInboundAt.Sub(*r.ArchivedAt)
	switch {
	case r.ArchiveAlertStage == 0 || r.ArchivedInboundCount == 1:
		return 1
	case elapsed >= 7*24*time.Hour:
		return 3
	case elapsed >= 24*time.Hour:
		return 2
	default:
		return 1
	}
}

func notifyForwardingAdmins(ctx context.Context, db *gorm.DB, n healthNotifier, r model.SupportEmailRoute, stage int) error {
	admins, err := repository.NewSettingsRepository(db).ListAdminOwnerUserIDs(ctx, r.WorkspaceID)
	if err != nil {
		return err
	}
	first := stage == 1
	recipients := admins
	if first {
		var responsible []string
		for _, id := range admins {
			if id == r.CreatedByID || id == derefString(r.ArchivedByID) {
				responsible = append(responsible, id)
			}
		}
		if len(responsible) > 0 {
			recipients = responsible
		}
	}
	if len(recipients) == 0 {
		return nil
	}
	address := strings.TrimSpace(derefString(r.SourceAddress))
	label := "your email provider"
	if address != "" {
		label = address
	}
	body := fmt.Sprintf("Helpin received forwarded mail for %s from %s. Helpin discards new forwarded emails. Replies to existing conversations can still arrive. Remove the forwarding rule in your email provider’s settings.", derefString(r.MailboxName), label)
	event := model.NotificationEventInput{
		WorkspaceID: r.WorkspaceID, EntityType: archivedForwardingEntity,
		EntityID:  inboundStableID(fmt.Sprintf("forwarding:%s:%d:%d", r.ID, r.ArchivedAt.UnixMicro(), stage)),
		EventType: archivedForwardingEntity + ".detected", Category: model.NotifCategoryStatusChanges,
		SkipFollowers: true, SkipEmailDelivery: first, ExplicitRecipients: recipients, CompleteTitle: true,
		Title: "Email forwarding is still active for an archived inbox", Body: body, Priority: "high",
		Metadata: model.JSONB{"source_address": address, "inbound_address": r.InboundAddress},
	}
	return n.Emit(ctx, event)
}

func (s *EmailFallbackService) deliverForwardingAlerts(ctx context.Context, now time.Time, mailer inboundBacklogMailer, ops []string) {
	db := s.convRepo.DB().WithContext(ctx)
	if err := repository.NewSupportInboundJobRepository(db).PruneForwardReceipts(ctx, now); err != nil {
		s.logger.ErrorContext(ctx, "prune archived forwarding receipts", "error", err)
	}
	if s.notificationService == nil {
		return
	}
	var routes []model.SupportEmailRoute
	err := db.Table("support_email_routes r").Select("r.*, m.name AS mailbox_name").
		Joins("JOIN support_mailboxes m ON m.workspace_id=r.workspace_id AND m.id=r.mailbox_id").
		Where("NOT m.active AND NOT r.active AND r.archived_at IS NOT NULL AND r.archived_inbound_count > 0").
		Where("r.archive_claim_until IS NULL OR r.archive_claim_until < ?", now).
		Where("r.archived_last_inbound_at >= ?", now.Add(-7*24*time.Hour)).
		Where("(r.archive_alert_stage < 3 AND r.archive_alert_count < r.archived_inbound_count) OR (NOT r.archive_ops_alerted AND r.archived_inbound_count >= ?)", archivedForwardingOpsThreshold).
		Order("r.archived_last_inbound_at DESC").Find(&routes).Error
	if err != nil {
		s.logger.ErrorContext(ctx, "load archived forwarding alerts", "error", err)
		return
	}
	for _, r := range routes {
		if err := sendForwardingAlert(ctx, db, s.notificationService, r, now, mailer, ops); err != nil {
			s.logger.ErrorContext(ctx, "archived forwarding alert", "error", err, "route_id", r.ID)
		}
	}
}

func sendForwardingAlert(ctx context.Context, db *gorm.DB, n healthNotifier, r model.SupportEmailRoute, now time.Time, mailer inboundBacklogMailer, ops []string) error {
	stage := forwardingAlertStage(r)
	high := r.ArchivedInboundCount >= archivedForwardingOpsThreshold && !r.ArchiveOpsAlerted
	if stage <= r.ArchiveAlertStage && !high {
		return nil
	}
	until := now.Add(5 * time.Minute).Truncate(time.Microsecond)
	scope := func() *gorm.DB {
		return db.Model(&model.SupportEmailRoute{}).Where("id=? AND archived_at=? AND NOT active AND archive_alert_stage=? AND archive_ops_alerted=?", r.ID, r.ArchivedAt, r.ArchiveAlertStage, r.ArchiveOpsAlerted)
	}
	claim := scope().Where("archive_claim_until IS NULL OR archive_claim_until < ?", now).
		Where("EXISTS (SELECT 1 FROM support_mailboxes m WHERE m.workspace_id = ? AND m.id = ? AND NOT m.active)", r.WorkspaceID, r.MailboxID).
		UpdateColumn("archive_claim_until", until)
	if claim.Error != nil || claim.RowsAffected == 0 {
		return claim.Error
	}
	if stage > r.ArchiveAlertStage {
		if err := notifyForwardingAdmins(ctx, db, n, r, stage); err != nil {
			return err
		}
	}
	if high {
		slog.WarnContext(ctx, "high archived forwarding volume", "workspace_id", r.WorkspaceID, "route_id", r.ID, "count", r.ArchivedInboundCount)
		if mailer != nil {
			body := fmt.Sprintf("Archived forwarding route %s in workspace %s has received %d new emails since archiving.", r.ID, r.WorkspaceID, r.ArchivedInboundCount)
			for _, to := range ops {
				if err := mailer.SendEmail(to, "Helpin • High archived inbox traffic", plainTextEmailHTML(body), body); err != nil {
					return err
				}
			}
		}
	}
	updates := map[string]any{"archive_claim_until": nil, "archive_ops_alerted": high || r.ArchiveOpsAlerted}
	if stage > r.ArchiveAlertStage {
		updates["archive_alert_stage"] = stage
		updates["archive_alert_count"] = r.ArchivedInboundCount
	}
	return scope().Where("archive_claim_until=?", until).UpdateColumns(updates).Error
}
