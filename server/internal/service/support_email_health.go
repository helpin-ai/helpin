package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

const (
	emailWarningPercent = 2
	emailPausePercent   = 5
	emailPauseMinimum   = 5
	emailBurstLimit     = 5
	emailBurstWindow    = 10 * time.Minute
	emailRecipientLimit = 50
	emailAddressLimit   = 3
)

var (
	errEmailHeld          = errors.New("Sending was paused. Review this email before sending.")
	ErrEmailSendingPaused = errors.New("Outgoing email is paused. Contact your administrator.")
	ErrEmailThrottled     = errors.New("Too many new email recipients. Try again in a minute.")
)

// A budget hold is returned only before contacting Postmark. Unknown
// acceptance and other transport errors keep their durable claims.
func emailBudgetHold(err error) bool {
	return errors.Is(err, ErrEmailSendingPaused) || errors.Is(err, ErrEmailThrottled) || errors.Is(err, errEmailHeld)
}

// EmailHealthMetrics counts recipient deliveries, not messages. The day rate
// compares the same cohort of sends and bounces. Delayed receipts still count
// towards the independent ten-minute spike.
type EmailHealthMetrics struct {
	Sent    int64     `json:"sent"`
	Bounced int64     `json:"bounced"`
	Burst   int64     `json:"burst"`
	Since   time.Time `json:"since"`
}

func emailMetrics(db *gorm.DB, scope repository.EmailScope, last model.SupportEmailHealthChange, now time.Time) (EmailHealthMetrics, error) {
	since := now.Add(-24 * time.Hour)
	burst := now.Add(-emailBurstWindow)
	if last.ResetAt != nil {
		if last.ResetAt.After(since) {
			since = *last.ResetAt
		}
		if last.ResetAt.After(burst) {
			burst = *last.ResetAt
		}
	}
	m := EmailHealthMetrics{Since: since}
	var err error
	m.Sent, err = scope.AcceptedRecipientCount(db, since)
	if err != nil {
		return m, err
	}
	m.Bounced, m.Burst, err = scope.BounceCounts(db, since, burst)
	return m, err
}

func (m EmailHealthMetrics) policy() (string, string) {
	switch {
	case m.Burst >= emailBurstLimit:
		return "paused", "burst"
	case m.Sent > 0 && m.Bounced >= emailPauseMinimum && 100*m.Bounced >= emailPausePercent*m.Sent:
		return "paused", "rate"
	case m.Sent > 0 && 100*m.Bounced >= emailWarningPercent*m.Sent:
		return "warning", "rate"
	default:
		return "healthy", ""
	}
}

// Called inside the receipt transaction. A manual pause stays latched even
// after its evidence ages out. A warning clears when the rate recovers.
func evaluateEmailHealth(tx *gorm.DB, ws string, now time.Time) error {
	scope, err := repository.SupportEmailScope(tx, ws, true)
	if err != nil {
		return err
	}
	last, err := scope.Latest(tx)
	if err != nil || last.Status == "paused" {
		return err
	}
	m, err := emailMetrics(tx, scope, last, now)
	if err != nil {
		return err
	}
	status, reason := m.policy()
	if status == last.Status || status == "healthy" && last.Status != "warning" {
		return nil
	}
	change := model.SupportEmailHealthChange{
		ID: uuid.NewString(), Scope: scope.Key, WorkspaceID: ws, Status: status, Reason: reason,
		Sent: m.Sent, Bounced: m.Bounced, Burst: m.Burst, ResetAt: last.ResetAt, CreatedAt: now,
	}
	if !change.CreatedAt.After(last.CreatedAt) {
		change.CreatedAt = last.CreatedAt.Add(time.Microsecond)
	}
	if status == "healthy" {
		change.NotifiedAt = &now
	}
	return tx.Create(&change).Error
}

// The dispatch gate runs in the transaction which inserts the accepted log.
// A concurrent sender in another workspace must see that log before proceeding.
func enforceEmailBudget(db *gorm.DB, ws string, addresses []string, queuedAt *time.Time, now time.Time) error {
	scope, err := repository.SupportEmailScope(db, ws, queuedAt != nil)
	if err != nil {
		return err
	}
	last, err := scope.Latest(db)
	if err != nil {
		return err
	}
	if last.Status == "paused" {
		return ErrEmailSendingPaused
	}
	// A job queued before the review may first run after the pause was lifted.
	// Only a new, explicit retry is allowed to deliver that copy.
	if queuedAt != nil && last.ResetAt != nil && !queuedAt.After(*last.ResetAt) {
		return errEmailHeld
	}
	var logs []model.SupportEmailLog
	if err := scope.Outbound(db, now.Add(-time.Minute)).Select("to_email,cc_emails,bcc_emails").Find(&logs).Error; err != nil {
		return err
	}
	seen := map[string]bool{}
	for i := range logs {
		for _, a := range logAudience(&logs[i]) {
			seen[a] = true
		}
	}
	for _, a := range addresses {
		if !seen[a] && len(seen) >= emailRecipientLimit {
			return ErrEmailThrottled
		}
		seen[a] = true
	}
	return nil
}

// PausedEmail represents a single unresolved incident in platform Email Ops.
type PausedEmail struct {
	model.SupportEmailHealthChange
	WorkspaceName string `json:"workspace_name"`
}

// PausedEmails returns only unresolved incidents, without recipient data.
func (s *EmailFallbackService) PausedEmails(ctx context.Context) ([]PausedEmail, error) {
	var result []PausedEmail
	err := repository.ActiveEmailPauses(s.convRepo.DB().WithContext(ctx)).
		Select("support_email_health_changes.*,w.name AS workspace_name").
		Joins("LEFT JOIN workspaces w ON w.id=support_email_health_changes.workspace_id").
		Order("support_email_health_changes.created_at DESC").Find(&result).Error
	return result, err
}

// RestoreEmailSending applies to a single reviewed pause. It never unblocks
// individual recipients or replays queued messages on the operator's behalf.
func (s *EmailFallbackService) RestoreEmailSending(ctx context.Context, id, actor, reason string) error {
	reason = strings.TrimSpace(reason)
	if _, err := uuid.Parse(id); err != nil || actor == "" || reason == "" || len(reason) > 1000 {
		return ErrDeliveryUnavailable
	}
	return s.convRepo.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		scope, last, err := repository.LockEmailIncident(tx, id)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		if !now.After(last.CreatedAt) {
			now = last.CreatedAt.Add(time.Microsecond)
		}
		return tx.Create(&model.SupportEmailHealthChange{
			ID: uuid.NewString(), Scope: scope.Key, WorkspaceID: last.WorkspaceID, Status: "restored",
			ActorID: actor, Review: reason, CreatedAt: now, ResetAt: &now,
		}).Error
	})
}

// EmailHealthView separates the minimal agent status from admin-only metrics.
type EmailHealthView struct {
	Paused       bool                        `json:"paused"`
	CanReview    bool                        `json:"can_review"`
	Status       string                      `json:"status,omitempty"`
	PauseReason  string                      `json:"pause_reason,omitempty"`
	PausedAt     *time.Time                  `json:"paused_at,omitempty"`
	Metrics      *EmailHealthMetrics         `json:"metrics,omitempty"`
	Bounces      []repository.EmailBounceRow `json:"bounces,omitempty"`
	More         bool                        `json:"more,omitempty"`
	Organization bool                        `json:"organization,omitempty"`
}

// EmailHealth returns organization totals but never exposes another workspace's
// recipients or conversations. The list includes the last 24 hours even if
// a review reset the current monitoring window.
func (s *SupportInboxService) EmailHealth(ctx context.Context, ws string, details bool, offset int) (*EmailHealthView, error) {
	actor, _, admin, err := s.deliveryAccess(ctx, ws, false)
	if err != nil || (details && !admin) {
		return nil, ErrDeliveryUnavailable
	}
	now := time.Now().UTC()
	v, err := s.emailHealthSummary(ctx, ws, admin, details, now)
	if err != nil || !details {
		return v, err
	}
	return s.withRecentBounces(ctx, ws, actor.WorkspaceMemberID, actor.Role, v, now, offset)
}

// Keep the provider's short monitoring windows independent of the history filter.
func (s *SupportInboxService) emailHealthSummary(ctx context.Context, ws string, admin, details bool, now time.Time) (*EmailHealthView, error) {
	db := s.conversationRepo.DB().WithContext(ctx)
	scope, err := repository.SupportEmailScope(db, ws, false)
	if err != nil {
		return nil, err
	}
	last, err := scope.Latest(db)
	if err != nil {
		return nil, err
	}
	v := &EmailHealthView{Paused: last.Status == "paused", CanReview: admin}
	if !details {
		return v, nil
	}
	m, err := emailMetrics(db, scope, last, now)
	if err != nil {
		return nil, err
	}
	v.Metrics = &m
	v.Organization = len(scope.Workspaces) > 1
	v.Status = last.Status
	if v.Paused {
		v.PausedAt = &last.CreatedAt
		v.PauseReason = last.Reason
	}
	if v.Status == "" || v.Status == "restored" {
		v.Status = "healthy"
	}
	return v, nil
}

func (s *SupportInboxService) withRecentBounces(ctx context.Context, ws, member, role string, v *EmailHealthView, now time.Time, offset int) (*EmailHealthView, error) {
	rows, err := s.conversationRepo.RecentEmailBounces(ctx, ws, member, role, now.Add(-24*time.Hour), offset)
	if err != nil {
		return nil, err
	}
	if len(rows) > 50 {
		v.More = true
		rows = rows[:50]
	}
	for _, r := range rows {
		private := false
		for _, hidden := range r.BCC {
			if strings.EqualFold(strings.TrimSpace(hidden), r.Address) {
				private = true
				break
			}
		}
		if !private && !sampleEmailAddress(r.Address) {
			r.BCC = nil
			v.Bounces = append(v.Bounces, r)
		}
	}
	return v, nil
}
