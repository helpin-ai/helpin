//go:build ee

package service

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/mail"
	"slices"
	"strings"
	"time"

	eerepository "github.com/helpin-ai/helpin/server/ee/repository"
	"github.com/helpin-ai/helpin/server/internal/model"
)

// Admin audit actions.
const (
	AdminActionEmailChange      = "user.email.change"
	AdminActionBillingEmailSync = "user.billing_email.sync"
	AdminActionSessionsRevoke   = "user.sessions.revoke"
	AdminActionPasswordReset    = "user.password_reset.send"
	AdminActionTwoFactorReset   = "user.two_factor.reset"
	AdminActionSuspend          = "user.suspend"
	AdminActionUnsuspend        = "user.unsuspend"
	AdminActionInboundRecover   = "email.inbound.recover"
	AdminActionBounceReactivate = "email.bounce.reactivate"
	AdminActionEmailRestore     = "email.sending.restore"
	AdminActionDemoRefresh      = "demo.refresh"
	AdminActionPasskeysRemove   = "user.passkeys.remove"

	adminTargetUser    = "user"
	adminReasonMaxLen  = 500
	adminEmailMaxLen   = 254
	adminPageDefault   = 50
	adminPageMaxLimit  = 100
	adminDeliverySent  = "sent"
	adminDeliveryNone  = "not_needed"
	adminDeliveryError = "failed"
)

var (
	// ErrAdminSelfAction blocks an operator from changing their own account here.
	ErrAdminSelfAction = errors.New("you can't make this change to your own account from the admin console")
	// ErrAdminReasonRequired rejects a write without a reason.
	ErrAdminReasonRequired = errors.New("a reason is required")
	// ErrAdminReasonTooLong rejects a reason over the limit.
	ErrAdminReasonTooLong = errors.New("the reason is too long")
	// ErrAdminInvalidEmail rejects an address that isn't a plain email.
	ErrAdminInvalidEmail = errors.New("enter a valid email address")
	// ErrAdminNothingToSync means the user has no admin email change to sync.
	ErrAdminNothingToSync = errors.New("this user has no email change to sync to Stripe")
	// ErrAdminProtectedUser blocks changing another platform admin's email or
	// 2FA, or viewing as them.
	ErrAdminProtectedUser = eerepository.ErrAdminProtectedUser
	// ErrAdminEmailDelivery means the email could not be sent; check the
	// application email settings.
	ErrAdminEmailDelivery = errors.New("the email could not be sent; check the application email settings")
)

// AdminActor identifies who made an admin change and from where.
type AdminActor struct {
	UserID    string
	Email     string
	RequestID string
	IP        string
	UserAgent string
}

func (a AdminActor) audit(action, targetType, targetID, reason string) *eerepository.AdminAuditEvent {
	return &eerepository.AdminAuditEvent{
		ActorUserID: a.UserID, ActorEmail: a.Email, Action: action,
		TargetType: targetType, TargetID: targetID, Reason: reason,
		RequestID: a.RequestID, IP: a.IP, UserAgent: a.UserAgent,
	}
}

// AdminPage is one page of an admin list.
type AdminPage[T any] struct {
	Data       []T    `json:"data"`
	NextCursor string `json:"next_cursor,omitempty"`
}

// BillingEmailSyncStatus is the outcome of the latest Stripe email sync.
type BillingEmailSyncStatus struct {
	At          time.Time                `json:"at"`
	Results     []BillingEmailSyncResult `json:"results"`
	HasFailures bool                     `json:"has_failures"`
}

// AdminUserView is a user as the admin console shows it.
type AdminUserView struct {
	*eerepository.AdminUserDetail
	BillingEmailSyncPending bool                    `json:"billing_email_sync_pending"`
	LastBillingEmailSync    *BillingEmailSyncStatus `json:"last_billing_email_sync"`
}

// AdminEmailChangeRequest is the body of an admin email change.
type AdminEmailChangeRequest struct {
	Email        string `json:"email"`
	Reason       string `json:"reason"`
	MarkVerified bool   `json:"mark_verified"`
}

// AdminEmailChangeResult reports the change and each follow-up.
type AdminEmailChangeResult struct {
	User              *AdminUserView           `json:"user"`
	BillingEmailSync  []BillingEmailSyncResult `json:"billing_email_sync"`
	VerificationEmail string                   `json:"verification_email"`
	Notifications     string                   `json:"notifications"`
}

type adminUserAuth interface {
	SendPasswordResetForUser(ctx context.Context, userID, expectedEmail string) error
	ResendEmailVerification(ctx context.Context, userID string) error
}

type adminBillingEmailSyncer interface {
	SyncUserBillingEmail(ctx context.Context, repo *eerepository.BillingRepository, userID, newEmail string, sources func(string) []string) ([]BillingEmailSyncResult, error)
}

type adminMailer interface {
	SendEmail(to, subject, htmlBody, textBody string) error
}

type adminIdentitySync interface {
	SyncUser(ctx context.Context, user *model.User)
}

// AdminUserService runs the admin console's user changes. Every write needs a
// reason and leaves an audit event.
type AdminUserService struct {
	repo     *eerepository.AdminRepository
	auth     adminUserAuth
	billing  adminBillingEmailSyncer
	mail     adminMailer
	identity adminIdentitySync
	now      func() time.Time
}

// NewAdminUserService creates an AdminUserService. mail may be nil when no
// application email is configured.
func NewAdminUserService(repo *eerepository.AdminRepository, auth adminUserAuth, billing adminBillingEmailSyncer, mail adminMailer, now func() time.Time) *AdminUserService {
	if now == nil {
		now = time.Now
	}
	return &AdminUserService{repo: repo, auth: auth, billing: billing, mail: mail, now: now}
}

// SetIdentitySync re-sends a changed user to Customer.io.
func (s *AdminUserService) SetIdentitySync(identity adminIdentitySync) { s.identity = identity }

// SearchUsers lists users newest first. status "suspended" keeps only
// suspended accounts.
func (s *AdminUserService) SearchUsers(ctx context.Context, query, status, cursor string, limit int) (*AdminPage[eerepository.AdminUserRow], error) {
	after, err := eerepository.DecodeAdminCursor(cursor)
	if err != nil {
		return nil, err
	}
	limit = adminPageLimit(limit)
	rows, err := s.repo.SearchUsers(ctx, query, status == "suspended", after, limit+1)
	if err != nil {
		return nil, err
	}
	return adminPage(rows, limit, func(r eerepository.AdminUserRow) (time.Time, string) { return r.CreatedAt, r.ID }), nil
}

// GetUser returns one user with memberships and the latest Stripe email sync.
func (s *AdminUserService) GetUser(ctx context.Context, userID string) (*AdminUserView, error) {
	detail, err := s.repo.GetUserDetail(ctx, userID)
	if err != nil {
		return nil, err
	}
	view := &AdminUserView{AdminUserDetail: detail}
	event, err := s.repo.LatestAuditEvent(ctx, adminTargetUser, userID, AdminActionBillingEmailSync)
	if err != nil {
		return nil, err
	}
	if event != nil {
		view.LastBillingEmailSync = billingSyncStatus(event)
	}
	change, err := s.repo.LatestAuditEvent(ctx, adminTargetUser, userID, AdminActionEmailChange)
	if err != nil {
		return nil, err
	}
	if change != nil {
		view.BillingEmailSyncPending = event == nil || !event.CreatedAt.After(change.CreatedAt) || event.Changes["reconciled"] != true
	}
	return view, nil
}

// ChangeEmail moves a user to a new sign-in address, then sends the follow-up
// emails, re-syncs Customer.io and moves the user's Stripe customers.
func (s *AdminUserService) ChangeEmail(ctx context.Context, actor AdminActor, userID string, req AdminEmailChangeRequest) (*AdminEmailChangeResult, error) {
	reason, err := adminReason(req.Reason)
	if err != nil {
		return nil, err
	}
	// Not on yourself or another platform admin: email change plus a password
	// reset is an account takeover.
	if err := s.checkTarget(ctx, actor, userID, true); err != nil {
		return nil, err
	}
	newEmail, err := normalizeAdminEmail(req.Email)
	if err != nil {
		return nil, err
	}
	oldEmail, user, err := s.repo.ChangeUserEmail(ctx, eerepository.AdminEmailChange{
		UserID: userID, NewEmail: newEmail, MarkVerified: req.MarkVerified, Now: s.now().UTC(),
		Audit: actor.audit(AdminActionEmailChange, adminTargetUser, userID, reason),
	})
	if err != nil {
		return nil, err
	}
	slog.InfoContext(ctx, "admin changed user email", "user_id", userID, "actor_user_id", actor.UserID)

	result := &AdminEmailChangeResult{VerificationEmail: adminDeliveryNone, Notifications: s.notifyEmailChanged(ctx, user, oldEmail, newEmail)}
	if !req.MarkVerified {
		result.VerificationEmail = adminDeliverySent
		if err := s.auth.ResendEmailVerification(ctx, userID); err != nil {
			slog.ErrorContext(ctx, "admin email change: verification email failed", "user_id", userID, "error", err)
			result.VerificationEmail = adminDeliveryError
		}
	}
	if s.identity != nil {
		s.identity.SyncUser(ctx, user)
	}
	result.BillingEmailSync, err = s.syncBilling(ctx, actor, userID, reason)
	if err != nil {
		return nil, err
	}
	if result.User, err = s.GetUser(ctx, userID); err != nil {
		return nil, err
	}
	return result, nil
}

// RetryBillingEmailSync re-runs the Stripe email sync for the user's latest
// admin email change, moving customers from that change's old address to the
// user's current one.
func (s *AdminUserService) RetryBillingEmailSync(ctx context.Context, actor AdminActor, userID, reason string) ([]BillingEmailSyncResult, error) {
	reason, err := adminReason(reason)
	if err != nil {
		return nil, err
	}
	return s.syncBilling(ctx, actor, userID, reason)
}

// RevokeSessions signs a user out of every app and admin session.
func (s *AdminUserService) RevokeSessions(ctx context.Context, actor AdminActor, userID, reason string) error {
	reason, err := adminReason(reason)
	if err != nil {
		return err
	}
	// Allowed on other platform admins: it only ends their sessions.
	if err := s.checkTarget(ctx, actor, userID, false); err != nil {
		return err
	}
	audit := actor.audit(AdminActionSessionsRevoke, adminTargetUser, userID, reason)
	return s.repo.RevokeUserSessions(ctx, userID, s.now().UTC(), audit)
}

// Suspend blocks every sign-in and token for a user and signs them out. It
// deletes nothing.
func (s *AdminUserService) Suspend(ctx context.Context, actor AdminActor, userID, reason string) error {
	reason, err := adminReason(reason)
	if err != nil {
		return err
	}
	// Allowed on other platform admins: it is the way to stop a rogue
	// operator at once (the env list only changes on the next deploy).
	if err := s.checkTarget(ctx, actor, userID, false); err != nil {
		return err
	}
	audit := actor.audit(AdminActionSuspend, adminTargetUser, userID, reason)
	return s.repo.SuspendUser(ctx, userID, s.now().UTC(), audit)
}

// Unsuspend lets a suspended user sign in again.
func (s *AdminUserService) Unsuspend(ctx context.Context, actor AdminActor, userID, reason string) error {
	reason, err := adminReason(reason)
	if err != nil {
		return err
	}
	if err := s.checkTarget(ctx, actor, userID, false); err != nil {
		return err
	}
	audit := actor.audit(AdminActionUnsuspend, adminTargetUser, userID, reason)
	return s.repo.UnsuspendUser(ctx, userID, audit)
}

// checkTarget refuses actions on the operator's own account and, when
// protectAdmins is set, on platform admins. It compares the stored ID, so a
// differently written UUID can't pass for someone else.
func (s *AdminUserService) checkTarget(ctx context.Context, actor AdminActor, userID string, protectAdmins bool) error {
	detail, err := s.repo.GetUserDetail(ctx, userID)
	if err != nil {
		return err
	}
	if strings.EqualFold(detail.ID, actor.UserID) {
		return ErrAdminSelfAction
	}
	if protectAdmins && detail.IsPlatformAdmin {
		return ErrAdminProtectedUser
	}
	return nil
}

// ResetTwoFactor removes a user's TOTP and recovery codes and signs them out.
func (s *AdminUserService) ResetTwoFactor(ctx context.Context, actor AdminActor, userID, reason string) error {
	reason, err := adminReason(reason)
	if err != nil {
		return err
	}
	// Not on another platform admin: removing their 2FA is half of a takeover.
	if err := s.checkTarget(ctx, actor, userID, true); err != nil {
		return err
	}
	audit := actor.audit(AdminActionTwoFactorReset, adminTargetUser, userID, reason)
	return s.repo.ResetUserTwoFactor(ctx, userID, s.now().UTC(), audit)
}

// RemovePasskeys deletes every passkey of a user, so one an attacker added
// can't sign them back in after a 2FA reset or "sign out everywhere".
func (s *AdminUserService) RemovePasskeys(ctx context.Context, actor AdminActor, userID, reason string) error {
	reason, err := adminReason(reason)
	if err != nil {
		return err
	}
	if err := s.checkTarget(ctx, actor, userID, true); err != nil {
		return err
	}
	_, err = s.repo.RemoveUserPasskeys(ctx, userID, actor.audit(AdminActionPasskeysRemove, adminTargetUser, userID, reason))
	return err
}

// SendPasswordReset emails the user the normal password reset link. The
// operator never sees or sets the password.
func (s *AdminUserService) SendPasswordReset(ctx context.Context, actor AdminActor, userID, reason string) error {
	reason, err := adminReason(reason)
	if err != nil {
		return err
	}
	detail, err := s.repo.GetUserDetail(ctx, userID)
	if err != nil {
		return err
	}
	request := actor.audit("user.password_reset.request", adminTargetUser, userID, reason)
	request.Changes = map[string]any{"recipient": detail.Email}
	if err := s.repo.RecordAudit(ctx, request); err != nil {
		return err
	}
	if err := s.auth.SendPasswordResetForUser(ctx, detail.ID, detail.Email); err != nil {
		slog.ErrorContext(ctx, "admin password reset email failed", "user_id", userID, "error", err)
		failure := actor.audit("user.password_reset.failed", adminTargetUser, userID, reason)
		failure.Changes = map[string]any{"request_event_id": request.ID}
		if auditErr := s.repo.RecordAudit(context.WithoutCancel(ctx), failure); auditErr != nil {
			return errors.Join(ErrAdminEmailDelivery, auditErr)
		}
		return ErrAdminEmailDelivery
	}
	audit := actor.audit(AdminActionPasswordReset, adminTargetUser, userID, reason)
	audit.Changes = map[string]any{"sent_to": detail.Email, "request_event_id": request.ID}
	if err := s.repo.RecordAudit(context.WithoutCancel(ctx), audit); err != nil {
		// Delivery already succeeded. The durable request records the attempt even if its outcome cannot be appended.
		slog.ErrorContext(ctx, "reset email accepted; audit outcome unavailable", "request_event_id", request.ID, "error", err)
	}
	return nil
}

// billingEmailSources returns prior sign-in addresses with unresolved delivery for this customer.
func billingEmailSources(events []eerepository.AdminAuditEvent, customerID string) []string {
	var addresses []string
	for _, event := range events {
		if event.Action == AdminActionEmailChange {
			if customerID != "" {
				if ids, present := event.Changes["billing_customer_ids"]; present {
					list, _ := ids.([]any)
					if !slices.Contains(list, any(customerID)) {
						continue
					}
				}
			}
			if from := emailChangeFrom(&event); from != "" {
				addresses = append(addresses, from)
			}
			continue
		}
		for _, result := range billingSyncStatus(&event).Results {
			if result.CustomerID != customerID || result.Status == BillingEmailSyncFailed {
				continue
			}
			if reconciled, _ := event.Changes["reconciled"].(bool); reconciled {
				addresses = nil
			} else {
				// Older syncs checked a single source address.
				from, _ := event.Changes["from"].(string)
				addresses = slices.DeleteFunc(addresses, func(email string) bool { return strings.EqualFold(from, email) })
				if result.Status == BillingEmailSyncUpdated {
					// The old synchronizer may have finished out of order. Its destination is a known Stripe address.
					if to, _ := event.Changes["to"].(string); to != "" {
						addresses = append(addresses, to)
					}
				}
			}
		}
	}
	return addresses
}

func (s *AdminUserService) syncBilling(ctx context.Context, actor AdminActor, userID, reason string) ([]BillingEmailSyncResult, error) {
	results := []BillingEmailSyncResult{}
	err := s.repo.WithBillingEmailLock(ctx, userID, func(repo *eerepository.AdminRepository, billingRepo *eerepository.BillingRepository, email string) error {
		events, err := repo.BillingEmailHistory(ctx, userID, AdminActionEmailChange, AdminActionBillingEmailSync)
		if err != nil {
			return err
		}
		sources := func(id string) []string { return billingEmailSources(events, id) }
		if len(sources("")) == 0 {
			return ErrAdminNothingToSync
		}
		if s.billing != nil {
			results, err = s.billing.SyncUserBillingEmail(ctx, billingRepo, userID, email, sources)
			if err != nil {
				slog.ErrorContext(ctx, "list billing customers for email sync", "user_id", userID, "error", err)
				results = []BillingEmailSyncResult{{Status: BillingEmailSyncFailed, Detail: "could not list Stripe customers"}}
			}
		}
		audit := actor.audit(AdminActionBillingEmailSync, adminTargetUser, userID, reason)
		audit.Changes = map[string]any{"to": email, "results": results, "reconciled": true}
		return repo.RecordBillingEmailAudit(ctx, audit)
	})
	return results, err
}

// notifyEmailChanged tells both addresses about the change. Delivery is best
// effort: the change itself has already been saved.
func (s *AdminUserService) notifyEmailChanged(ctx context.Context, user *model.User, oldEmail, newEmail string) string {
	if s.mail == nil {
		return adminDeliveryNone
	}
	subject := "Your Helpin sign-in email was changed"
	text := fmt.Sprintf("Hi %s,\n\nThe email address you use to sign in to Helpin was changed from %s to %s by Helpin support. "+
		"You have been signed out of every device; sign in again with the new address.\n\n"+
		"If you didn't ask for this change, contact Helpin support right away.\n", user.FullName, oldEmail, newEmail)
	body := "<p>Hi " + html.EscapeString(user.FullName) + ",</p><p>The email address you use to sign in to Helpin was changed from <strong>" +
		html.EscapeString(oldEmail) + "</strong> to <strong>" + html.EscapeString(newEmail) + "</strong> by Helpin support. " +
		"You have been signed out of every device; sign in again with the new address.</p>" +
		"<p>If you didn't ask for this change, contact Helpin support right away.</p>"
	status := adminDeliverySent
	for _, to := range []string{oldEmail, newEmail} {
		if err := s.mail.SendEmail(to, subject, body, text); err != nil {
			slog.ErrorContext(ctx, "admin email change notice failed", "user_id", user.ID, "error", err)
			status = adminDeliveryError
		}
	}
	return status
}

func adminReason(reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	switch {
	case reason == "":
		return "", ErrAdminReasonRequired
	case len(reason) > adminReasonMaxLen:
		return "", ErrAdminReasonTooLong
	}
	return reason, nil
}

func normalizeAdminEmail(value string) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if normalized == "" || len(normalized) > adminEmailMaxLen {
		return "", ErrAdminInvalidEmail
	}
	parsed, err := mail.ParseAddress(normalized)
	if err != nil || parsed.Address != normalized || parsed.Name != "" {
		return "", ErrAdminInvalidEmail
	}
	_, domain, _ := strings.Cut(normalized, "@")
	if !strings.Contains(domain, ".") {
		return "", ErrAdminInvalidEmail
	}
	return normalized, nil
}

func adminPageLimit(limit int) int {
	if limit <= 0 {
		return adminPageDefault
	}
	if limit > adminPageMaxLimit {
		return adminPageMaxLimit
	}
	return limit
}

// adminPage trims the extra row fetched to detect a next page.
func adminPage[T any](rows []T, limit int, key func(T) (time.Time, string)) *AdminPage[T] {
	page := &AdminPage[T]{Data: rows}
	if page.Data == nil {
		page.Data = []T{}
	}
	if len(rows) > limit {
		page.Data = rows[:limit]
		createdAt, id := key(rows[limit-1])
		page.NextCursor = eerepository.EncodeAdminCursor(createdAt, id)
	}
	return page
}

func emailChangeFrom(event *eerepository.AdminAuditEvent) string {
	if event == nil {
		return ""
	}
	change, _ := event.Changes["email"].(map[string]any)
	from, _ := change["from"].(string)
	return from
}

func billingSyncStatus(event *eerepository.AdminAuditEvent) *BillingEmailSyncStatus {
	status := &BillingEmailSyncStatus{At: event.CreatedAt, Results: []BillingEmailSyncResult{}}
	raw, _ := event.Changes["results"].([]any)
	for _, item := range raw {
		entry, _ := item.(map[string]any)
		result := BillingEmailSyncResult{}
		result.CustomerID, _ = entry["customer_id"].(string)
		result.Status, _ = entry["status"].(string)
		result.Detail, _ = entry["detail"].(string)
		if result.Status == BillingEmailSyncFailed {
			status.HasFailures = true
		}
		status.Results = append(status.Results, result)
	}
	return status
}
