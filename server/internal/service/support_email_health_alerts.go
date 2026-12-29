package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

const emailHealthEntity = "support_email_health"

func emailHealthAlert(change model.SupportEmailHealthChange) model.NotificationEventInput {
	e := model.NotificationEventInput{
		EntityType: emailHealthEntity, EntityID: change.ID, EventType: emailHealthEntity + "." + change.Status,
		Priority: "high", Category: model.NotifCategoryStatusChanges, SkipFollowers: true, CompleteTitle: true,
	}
	switch change.Status {
	case "warning":
		e.Title = "High email bounce rate"
		rate := 100 * float64(change.Bounced) / float64(max(1, change.Sent))
		e.Body = fmt.Sprintf("%d of %d recipient deliveries (%.1f%%) bounced in the last 24 hours. "+
			"Sending pauses at %d%% with at least %d hard bounces. Review bounced emails.",
			change.Bounced, change.Sent, rate, emailPausePercent, emailPauseMinimum)
	case "paused":
		e.Title = "Outgoing email temporarily paused"
		e.Body = "Too many emails bounced. Review email delivery and contact support to restore sending. Chat is still available."
	case "restored":
		e.Title = "Email sending restored"
		e.Body = "You can send email again. Review any unsent messages before retrying."
	}
	return e
}

type healthNotifier interface {
	Emit(context.Context, model.NotificationEventInput) error
}

// A user who administers several workspaces gets one email per transition.
// The bell entry and destination remain local to each workspace.
func notifyEmailAdmins(ctx context.Context, db *gorm.DB, n healthNotifier, change model.SupportEmailHealthChange) error {
	var workspaces []string
	q := db.Model(&model.Workspace{})
	if id, ok := strings.CutPrefix(change.Scope, "organization:"); ok {
		q = q.Where("organization_id=?", id)
	} else {
		q = q.Where("id=? AND organization_id IS NULL", change.WorkspaceID)
	}
	if err := q.Order("id").Pluck("id", &workspaces).Error; err != nil {
		return err
	}
	admins := repository.NewSettingsRepository(db)
	emailed := map[string]bool{}
	for _, ws := range workspaces {
		ids, err := admins.ListAdminOwnerUserIDs(ctx, ws)
		if err != nil {
			return err
		}
		for _, user := range ids {
			if user == "" {
				continue
			}
			e := emailHealthAlert(change)
			e.WorkspaceID = ws
			e.ExplicitRecipients = []string{user}
			e.SkipEmailDelivery = emailed[user]
			if err := n.Emit(ctx, e); err != nil {
				return err
			}
			emailed[user] = true
		}
	}
	return nil
}

// StartEmailHealthMonitor delivers committed status changes independently of
// the reply sender and Redis. Only a single replica can claim each change.
func (s *EmailFallbackService) StartEmailHealthMonitor(ctx context.Context, mailer inboundBacklogMailer, ops []string) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	nextCheck := time.Time{}
	for {
		now := time.Now().UTC()
		if now.After(nextCheck) {
			s.refreshEmailHealth(ctx, now)
			s.deliverForwardingAlerts(ctx, now, mailer, ops)
			nextCheck = now.Add(5 * time.Minute)
		}
		s.deliverEmailAlerts(ctx, now, mailer, ops)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Re-evaluate the moving rate as older deliveries roll out of the window,
// including warning recovery when there is no further traffic.
func (s *EmailFallbackService) refreshEmailHealth(ctx context.Context, now time.Time) {
	db := s.convRepo.DB().WithContext(ctx)
	ids, err := repository.EmailHealthWorkspaces(db, now.Add(-24*time.Hour))
	if err != nil {
		s.logger.ErrorContext(ctx, "read email warning states", "error", err)
		return
	}
	for _, ws := range ids {
		if err := db.Transaction(func(tx *gorm.DB) error { return evaluateEmailHealth(tx, ws, now) }); err != nil {
			s.logger.ErrorContext(ctx, "refresh email warning", "error", err, "workspace_id", ws)
		}
	}
}

func (s *EmailFallbackService) deliverEmailAlerts(ctx context.Context, now time.Time, mailer inboundBacklogMailer, ops []string) {
	db := s.convRepo.DB().WithContext(ctx)
	var rows []model.SupportEmailHealthChange
	const ready = "notified_at IS NULL AND (claim_until IS NULL OR claim_until<?)"
	if err := db.Where(ready, now).Order("created_at ASC").Limit(50).Find(&rows).Error; err != nil {
		s.logger.ErrorContext(ctx, "load email alerts", "error", err)
		return
	}
	for _, r := range rows {
		claim := db.Model(&r).Where(ready, now).Update("claim_until", now.Add(5*time.Minute))
		if claim.Error != nil {
			s.logger.ErrorContext(ctx, "claim email alert", "error", claim.Error)
			continue
		}
		if claim.RowsAffected != 1 {
			continue
		}
		latest, err := (repository.EmailScope{Key: r.Scope}).Latest(db)
		if err != nil {
			s.logger.ErrorContext(ctx, "read email alert state", "error", err)
			continue
		}
		if latest.ID == r.ID {
			if s.notificationService == nil {
				continue
			}
			if err := notifyEmailAdmins(ctx, db, s.notificationService, r); err != nil {
				s.logger.ErrorContext(ctx, "notify email administrators", "error", err)
				continue
			}
			if r.Status == "paused" {
				s.logger.WarnContext(ctx, "outgoing Support email paused", "workspace_id", r.WorkspaceID, "incident_id", r.ID, "reason", r.Reason)
				body := fmt.Sprintf("Support email paused for workspace %s and its organization. "+
					"%d hard bounces in 10 minutes, %d of %d recipient deliveries in the review window. "+
					"Review incident %s in Email diagnostics.", r.WorkspaceID, r.Burst, r.Bounced, r.Sent, r.ID)
				if mailer != nil {
					for _, to := range ops {
						if err := mailer.SendEmail(to, "Helpin • Outgoing email paused", plainTextEmailHTML(body), body); err != nil {
							s.logger.ErrorContext(ctx, "send email pause alert", "error", err)
						}
					}
				}
			}
		}
		if err := db.Model(&r).Update("notified_at", now).Error; err != nil {
			s.logger.ErrorContext(ctx, "complete email alert", "error", err)
		}
	}
}
