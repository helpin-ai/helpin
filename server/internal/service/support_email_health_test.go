package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestEmailHealthThresholds(t *testing.T) {
	for _, tc := range []struct {
		sent, bounced, burst int64
		want, reason         string
	}{
		{0, 0, 0, "healthy", ""}, {101, 2, 1, "healthy", ""}, {100, 2, 0, "warning", "rate"},
		{4, 4, 4, "warning", "rate"}, {101, 5, 4, "warning", "rate"}, {100, 5, 4, "paused", "rate"},
		{0, 0, 5, "paused", "burst"}, {9000, 5, 5, "paused", "burst"},
	} {
		m := EmailHealthMetrics{Sent: tc.sent, Bounced: tc.bounced, Burst: tc.burst}
		if status, reason := m.policy(); status != tc.want || reason != tc.reason {
			t.Errorf("%+v => %s %s", tc, status, reason)
		}
	}
}

func TestEmailHealthOrganizationPauseAndRestore(t *testing.T) {
	env, c := deliveryModeFixture(t)
	ctx := context.Background()
	db := env.messageRepo.DB()
	ws := c.WorkspaceID
	sibling, other, org := uuid.NewString(), uuid.NewString(), uuid.NewString()
	seedWorkspace(t, db, sibling, "Sibling", "sibling", uuid.NewString())
	seedWorkspace(t, db, other, "Other", "other", uuid.NewString())
	mustExec(t, db, "UPDATE workspaces SET organization_id=? WHERE id IN (?,?)", org, ws, sibling)
	now := time.Now().UTC().Truncate(time.Second)
	// The same transport has primary, CC, and private recipients. Duplicated
	// webhooks must never trigger extra pauses or leak BCCs in the review list.
	to := *c.CustomerEmail
	recipients := []string{to, "one@recipient.test", "two@recipient.test", "three@recipient.test", "private@recipient.test"}
	log := model.SupportEmailLog{ID: uuid.NewString(), WorkspaceID: ws, ConversationID: c.ID, Direction: "outbound", ToEmail: to,
		CCEmails: model.DocsStringArray(recipients[1:4]), BCCEmails: model.DocsStringArray(recipients[4:]),
		MessageIDs: model.DocsStringArray{uuid.NewString()}, PostmarkMessageID: strPtr("provider"), CreatedAt: now.Add(-time.Hour), Status: "sent"}
	if err := env.emailLogRepo.Create(ctx, &log); err != nil {
		t.Fatal(err)
	}
	bounce := func(a string) {
		t.Helper()
		for i := 0; i < 2; i++ {
			if err := env.service.ProcessBounceEvent(ctx, model.PostmarkBouncePayload{MessageID: "provider", Email: a, Type: "HardBounce", BouncedAt: now.Format(time.RFC3339)}, ""); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, a := range recipients[:4] {
		bounce(a)
	}
	check := func(id string) error { return checkDeliveryAddresses(db, id, []string{"new@recipient.test"}) }
	if err := check(sibling); err != nil {
		t.Fatal(err)
	}
	bounce(recipients[4])
	if !errors.Is(check(sibling), ErrEmailSendingPaused) || !errors.Is(check(ws), ErrEmailSendingPaused) || check(other) != nil {
		t.Fatal("pause did not cover just the organization")
	}
	if err := checkReplyPolicy(ctx, db, c, model.CreateMessageRequest{DeliveryMode: model.SupportDeliveryChatOnly}); err != nil {
		t.Fatal(err)
	}
	var changes []model.SupportEmailHealthChange
	if err := db.Order("created_at").Find(&changes).Error; err != nil || len(changes) != 2 || changes[0].Status != "warning" || changes[1].Status != "paused" || changes[1].Burst != 5 || changes[1].Bounced != 5 || changes[1].Sent != 5 {
		t.Fatalf("changes=%+v err=%v", changes, err)
	}
	inbox := env.service.supportInboxService
	as := func(role string) context.Context {
		authz := authorization.NewAuthzService(db, deliveryTestMember{role: role}, nil)
		inbox.SetAuthzService(authz)
		a, err := authz.ResolveActor(ctx, ws, "22222222-2222-2222-2222-222222222222")
		if err != nil {
			t.Fatal(err)
		}
		return authorization.WithActor(ctx, a)
	}
	member := as(model.RoleMember)
	if v, err := inbox.EmailHealth(member, ws, false, 0); err != nil || !v.Paused || v.CanReview || v.Metrics != nil || len(v.Bounces) != 0 {
		t.Fatalf("member status: %+v %v", v, err)
	}
	if _, err := inbox.EmailHealth(member, ws, true, 0); err == nil {
		t.Fatal("member saw details")
	}
	admin := as(model.RoleAdmin)
	v, err := inbox.EmailHealth(admin, ws, true, 0)
	if err != nil || !v.Paused || !v.Organization || len(v.Bounces) != 4 || v.Metrics.Sent != 5 {
		t.Fatalf("admin view: %+v %v", v, err)
	}
	for _, item := range v.Bounces {
		if item.Address == recipients[4] || item.ConversationID != c.ID {
			t.Fatalf("leaked recipient: %+v", item)
		}
	}
	pauses, err := env.service.PausedEmails(ctx)
	if err != nil || len(pauses) != 1 || pauses[0].WorkspaceName != "Acme" {
		t.Fatalf("pauses=%+v err=%v", pauses, err)
	}
	restore := func(reason string) error {
		return env.service.RestoreEmailSending(ctx, changes[1].ID, "operator", reason)
	}
	if restore("") == nil || restore("Reviewed delivery") != nil || restore("Stale action") == nil {
		t.Fatal("invalid review or replay")
	}
	if check(ws) != nil || check(sibling) != nil || !errors.Is(checkDeliveryAddresses(db, ws, []string{to}), ErrEmailRecipientBlocked) {
		t.Fatal("restoration changed address eligibility")
	}
	if rows, err := env.service.PausedEmails(ctx); err != nil || len(rows) != 0 {
		t.Fatal("stale pause")
	}
	if err := evaluateEmailHealth(db, ws, time.Now().UTC()); err != nil || check(ws) != nil {
		t.Fatal("reviewed incident immediately reopened")
	}
}

func TestEmailHealthRecipientBudgetAndRepeatLimit(t *testing.T) {
	env, c := deliveryModeFixture(t)
	db := env.messageRepo.DB()
	ws, addr := c.WorkspaceID, *c.CustomerEmail
	now := time.Now().UTC()
	log := model.SupportEmailLog{ID: uuid.NewString(), WorkspaceID: ws, ConversationID: c.ID, Direction: "outbound", ToEmail: addr, PostmarkMessageID: strPtr("id"), CreatedAt: now}
	for i := 1; i < emailRecipientLimit; i++ {
		log.BCCEmails = append(log.BCCEmails, fmt.Sprintf("a%d@example.com", i))
	}
	if err := db.Create(&log).Error; err != nil {
		t.Fatal(err)
	}
	if err := enforceEmailBudget(db, ws, []string{addr}, &now, now); err != nil {
		t.Fatal(err)
	}
	if err := enforceEmailBudget(db, ws, []string{addr, "new@example.com"}, &now, now); !errors.Is(err, ErrEmailThrottled) {
		t.Fatalf("no throttle: %v", err)
	}
	if err := enforceEmailBudget(db, ws, []string{"new@example.com"}, &now, now.Add(61*time.Second)); err != nil {
		t.Fatal(err)
	}
	for i, d := range []int{31, 10, 5, 1} {
		e := model.SupportDeliveryEvent{ID: uuid.NewString(), WorkspaceID: ws, Address: addr, Kind: "bounce", Reason: "hard_bounce", OccurredAt: now.Add(-time.Duration(d) * 24 * time.Hour)}
		if err := db.Create(&e).Error; err != nil {
			t.Fatal(err)
		}
		states, err := deliveryPolicy(db, ws, []string{addr})
		if err != nil {
			t.Fatal(err)
		}
		reason := env.service.supportInboxService.unblockRestriction(states[addr], true)
		if (reason == "repeat_limit") != (i == 3) {
			t.Fatalf("day=%d reason=%s", d, reason)
		}
	}
}

func TestEmailHealthAlertEmailAndReplay(t *testing.T) {
	db := newNotificationServiceTestDB(t)
	ctx, now := context.Background(), time.Now().UTC()
	seedNotificationServiceWorkspace(t, db, "ws-1", "Acme", now)
	seedNotificationServiceUser(t, db, "user-1", "recipient@example.com", "Admin", now)
	seedNotificationServiceUserSettings(t, db, "user-1", true, "weekly", nil, now)
	mailer := &stubEmailSender{}
	n := NewNotificationService(repository.NewNotificationRepository(db), repository.NewNotificationPreferenceRepository(db), repository.NewUserNotificationSettingsRepository(db), repository.NewFollowerRepository(db), repository.NewUserRepository(db), repository.NewWorkspaceRepository(db), nil, mailer, "https://app.example.org")
	for _, status := range []string{"warning", "paused", "restored"} {
		e := emailHealthAlert(model.SupportEmailHealthChange{ID: uuid.NewString(), Status: status, Sent: 250, Bounced: 8})
		e.WorkspaceID = "ws-1"
		e.ExplicitRecipients = []string{"user-1"}
		for i := 0; i < 2; i++ {
			if err := n.Emit(ctx, e); err != nil {
				t.Fatal(err)
			}
		}
	}
	var count int64
	if err := db.Model(&model.Notification{}).Where("status='unread'").Count(&count).Error; err != nil || count != 3 || len(mailer.sent) != 3 {
		t.Fatalf("notifications=%d mail=%v err=%v", count, mailer.sent, err)
	}
	if !strings.Contains(mailer.sent[0].textBody, "3.2%") || !strings.Contains(mailer.sent[0].textBody, "/settings/email-delivery?type=support") {
		t.Fatal("missing rate or link")
	}
	seedNotificationServiceUser(t, db, "user-2", "other@example.com", "Admin", now)
	seedNotificationServiceUserSettings(t, db, "user-2", false, "immediate", nil, now)
	e := emailHealthAlert(model.SupportEmailHealthChange{ID: uuid.NewString(), Status: "paused"})
	e.WorkspaceID = "ws-1"
	e.ExplicitRecipients = []string{"user-2"}
	if err := n.Emit(ctx, e); err != nil || len(mailer.sent) != 3 {
		t.Fatalf("email opt-out ignored: %v", err)
	}
	assertNotificationServiceCount(t, db, "notifications", 4)
}

func TestEmailHealthQueuedBeforePause(t *testing.T) {
	for _, restored := range []bool{false, true} {
		t.Run(fmt.Sprintf("restored=%t", restored), func(t *testing.T) {
			env, c := deliveryModeFixture(t)
			ws, inbox := c.WorkspaceID, env.service.supportInboxService
			ctx := postmarkRecoveryActor(t, env, ws, model.RoleAdmin)
			user := "22222222-2222-2222-2222-222222222222"
			msg, err := inbox.CreateConversationMessage(ctx, ws, c.ID, explicitDeliveryRequest(t, "email_only"), "user", &user, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			db := env.messageRepo.DB()
			change := model.SupportEmailHealthChange{ID: uuid.NewString(), Scope: "workspace:" + ws, WorkspaceID: ws, Status: "paused", CreatedAt: time.Now().UTC()}
			if err := db.Create(&change).Error; err != nil {
				t.Fatal(err)
			}
			if _, err := inbox.CreateConversationMessage(ctx, ws, c.ID, explicitDeliveryRequest(t, "email_only"), "user", &user, nil, nil); !errors.Is(err, ErrEmailSendingPaused) {
				t.Fatalf("expected pause before enqueue: %v", err)
			}
			restore := func() {
				if err := env.service.RestoreEmailSending(ctx, change.ID, "support", "reviewed"); err != nil {
					t.Fatal(err)
				}
			}
			if restored {
				restore()
			}
			env.service.now = func() time.Time { return time.Now().UTC().Add(2 * time.Minute) }
			env.service.emailClient.SetHTTPClient(&http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				t.Fatal("queued email reached Postmark")
				return nil, nil
			})})
			if err := env.service.fireEmail(ctx, c.ID, []string{msg.ID}); err != nil {
				t.Fatal(err)
			}
			current, err := env.messageRepo.GetByID(ctx, msg.ID)
			if err != nil || current.EmailNotifiedAt != nil || explicitDeliveryMetadata(*current).Status != "blocked" {
				t.Fatalf("missing blocked status: %+v %v", current, err)
			}
			if !restored {
				restore()
			}
			view, err := inbox.DeliveryHistory(ctx, ws, c.ID, false)
			if err != nil || !view.Unsent[msg.ID].CanSend {
				t.Fatalf("manual send unavailable: %+v %v", view, err)
			}
			// A pause between an authorized retry and worker dispatch must not
			// consume the single safe attempt permanently.
			queue := func() error {
				return inbox.QueueEmailAttempt(ctx, ws, c.ID, msg.ID, EmailAttemptRequest{Attempt: msg.ID, Key: uuid.NewString()})
			}
			if err := queue(); err != nil {
				t.Fatal(err)
			}
			change.ID = uuid.NewString()
			change.CreatedAt = time.Now().UTC().Add(time.Millisecond)
			if err := db.Create(&change).Error; err != nil {
				t.Fatal(err)
			}
			env.service.processRecoveryQueue(ctx)
			if err := queue(); !errors.Is(err, ErrEmailSendingPaused) {
				t.Fatalf("expected retry pause, got %v", err)
			}
			restore()
			if err := queue(); err != nil {
				t.Fatalf("safe retry after restoration: %v", err)
			}
		})
	}
}

type healthNotificationRecorder struct {
	events []model.NotificationEventInput
}

func (r *healthNotificationRecorder) Emit(_ context.Context, e model.NotificationEventInput) error {
	r.events = append(r.events, e)
	return nil
}

func TestEmailHealthAlertAudience(t *testing.T) {
	env, c := deliveryModeFixture(t)
	db := env.messageRepo.DB()
	ws, second, org := c.WorkspaceID, uuid.NewString(), uuid.NewString()
	seedWorkspace(t, db, second, "Other", "other", uuid.NewString())
	mustExec(t, db, "UPDATE workspaces SET organization_id=? WHERE id IN (?,?)", org, ws, second)
	for _, id := range []string{ws, second} {
		seedWorkspaceMember(t, db, uuid.NewString(), id, "owner", "owner@example.com", "Owner", model.RoleOwner)
		seedWorkspaceMember(t, db, uuid.NewString(), id, "member", "member@example.com", "Member", model.RoleMember)
	}
	seedWorkspaceMember(t, db, uuid.NewString(), second, "admin", "admin@example.com", "Admin", model.RoleAdmin)
	n := &healthNotificationRecorder{}
	change := model.SupportEmailHealthChange{ID: uuid.NewString(), WorkspaceID: ws, Scope: "organization:" + org, Status: "paused"}
	if err := notifyEmailAdmins(context.Background(), db, n, change); err != nil {
		t.Fatal(err)
	}
	emails := map[string]int{}
	for _, event := range n.events {
		if !event.SkipFollowers || len(event.ExplicitRecipients) != 1 || event.ExplicitRecipients[0] == "member" {
			t.Fatalf("audience: %+v", event)
		}
		if !event.SkipEmailDelivery {
			emails[event.ExplicitRecipients[0]]++
		}
	}
	if len(n.events) != 3 || emails["owner"] != 1 || emails["admin"] != 1 {
		t.Fatalf("events=%+v emails=%v", n.events, emails)
	}
}

func TestEmailHealthRollingWindowAndOpsAlert(t *testing.T) {
	env, c := deliveryModeFixture(t)
	ctx, db, ws := context.Background(), env.messageRepo.DB(), c.WorkspaceID
	now := time.Now().UTC().Truncate(time.Second)
	// The success cohort expires first. No additional receipt is needed for
	// the five remaining failures to cross the five percent threshold.
	for i := 0; i < 6; i++ {
		log := model.SupportEmailLog{ID: uuid.NewString(), WorkspaceID: ws, ConversationID: c.ID, Direction: "outbound", ToEmail: fmt.Sprintf("a%d@example.com", i), PostmarkMessageID: strPtr(uuid.NewString()), CreatedAt: now.Add(-time.Hour)}
		n := 19
		if i == 0 {
			log.CreatedAt = now.Add(-23 * time.Hour)
			n = 150
		}
		for j := 0; j < n; j++ {
			log.CCEmails = append(log.CCEmails, fmt.Sprintf("member%d@example.com", j))
		}
		if err := db.Create(&log).Error; err != nil {
			t.Fatal(err)
		}
		if i != 0 {
			e := model.SupportDeliveryEvent{ID: uuid.NewString(), WorkspaceID: ws, ConversationID: c.ID, Address: log.ToEmail, LogID: log.ID, Kind: "bounce", Reason: "hard_bounce", OccurredAt: now.Add(-time.Duration(i+10) * time.Minute)}
			if err := db.Create(&e).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	s := env.service
	s.refreshEmailHealth(ctx, now)
	if rows, err := s.PausedEmails(ctx); err != nil || len(rows) != 0 {
		t.Fatal("paused before rate crossed")
	}
	now = now.Add(2 * time.Hour)
	s.refreshEmailHealth(ctx, now)
	rows, err := s.PausedEmails(ctx)
	if err != nil || len(rows) != 1 || rows[0].Reason != "rate" || rows[0].Sent != 100 || rows[0].Bounced != 5 {
		t.Fatalf("missing pause: %+v %v", rows, err)
	}
	mailer := &stubEmailSender{}
	// This workspace has no admin memberships. Operator alerts still go out.
	s.SetNotificationService(&NotificationService{})
	for i := 0; i < 2; i++ {
		s.deliverEmailAlerts(ctx, now, mailer, []string{"ops@example.com"})
	}
	if len(mailer.sent) != 1 || mailer.sent[0].to != "ops@example.com" || !strings.Contains(mailer.sent[0].textBody, rows[0].ID) {
		t.Fatalf("ops alerts: %+v", mailer.sent)
	}
	s.refreshEmailHealth(ctx, now.Add(48*time.Hour))
	if rows, err := s.PausedEmails(ctx); err != nil || len(rows) != 1 {
		t.Fatal("pause expired without manual review")
	}
}
