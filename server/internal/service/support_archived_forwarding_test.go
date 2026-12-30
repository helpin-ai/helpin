package service

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func forwardingFixture(t *testing.T) (*emailFallbackTestEnv, *model.SupportEmailRoute, model.PostmarkInboundPayload) {
	t.Helper()
	env := setupEmailFallbackInboundTestEnv(t, model.DefaultSupportInboxSettings())
	inbox := env.service.supportInboxService
	box := &model.SupportMailbox{
		ID: uuid.NewString(), WorkspaceID: "11111111-1111-1111-1111-111111111111",
		CreatedByID: "22222222-2222-2222-2222-222222222222", Name: "Private", Handle: "private", Active: true,
	}
	if err := inbox.mailboxRepo.Create(t.Context(), box); err != nil {
		t.Fatal(err)
	}
	addr := "private@example.test"
	route, err := inbox.CreateEmailRoute(t.Context(), box.WorkspaceID, model.CreateSupportEmailRouteRequest{MailboxID: &box.ID, SourceAddress: &addr}, box.CreatedByID)
	if err != nil {
		t.Fatal(err)
	}
	p := model.PostmarkInboundPayload{MessageID: "archive-test", Subject: "Private", TextBody: "private body", From: "user@example.test", To: addr, OriginalRecipient: route.InboundAddress}
	return env, route, p
}

func archiveForwardingFixture(t *testing.T, env *emailFallbackTestEnv, r *model.SupportEmailRoute) {
	t.Helper()
	ctx := authorization.WithActor(t.Context(), &authorization.Actor{UserID: r.CreatedByID, WorkspaceID: r.WorkspaceID})
	if _, err := env.service.supportInboxService.ArchiveMailbox(ctx, r.WorkspaceID, *r.MailboxID); err != nil {
		t.Fatal(err)
	}
}

func TestArchivedForwardingSuppressesNewMail(t *testing.T) {
	for _, tc := range []struct {
		name                                   string
		queued, key, update, ccRoute, ccThread bool
	}{
		{name: "address and unrelated shared copy"}, {name: "route hash", key: true},
		{name: "cc route hash", ccRoute: true}, {name: "cc conversation hash", ccThread: true},
		{name: "queued before archive", queued: true}, {name: "archived from edit", update: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			env, r, p := forwardingFixture(t)
			svc := env.service
			db := env.convRepo.DB()
			shared, err := svc.supportInboxService.CreateEmailRoute(ctx, r.WorkspaceID, model.CreateSupportEmailRouteRequest{}, r.CreatedByID)
			if err != nil {
				t.Fatal(err)
			}
			p.Cc = shared.InboundAddress
			if tc.ccRoute {
				p.Cc = shared.RouteKey + "@routing.example.test"
			}
			if tc.ccThread {
				p.Cc = "conv-" + uuid.NewString() + "@routing.example.test"
			}
			p.Attachments = []model.PostmarkInboundAttachment{{Name: "private.txt", Content: "YQ=="}}
			if tc.key {
				p.MailboxHash = r.RouteKey
				p.OriginalRecipient = ""
			}
			if tc.queued {
				if err := svc.AcceptInboundEmail(ctx, p, ""); err != nil {
					t.Fatal(err)
				}
			}
			if tc.update {
				off := false
				if _, err := svc.supportInboxService.UpdateMailbox(ctx, r.WorkspaceID, *r.MailboxID, model.UpdateSupportMailboxRequest{Active: &off}); err != nil {
					t.Fatal(err)
				}
			} else {
				archiveForwardingFixture(t, env, r)
			}
			if tc.queued {
				if err := svc.processNextInboundJob(ctx, "email"); err != nil {
					t.Fatal(err)
				}
			}
			for i := 0; i < 2; i++ {
				if err := svc.AcceptInboundEmail(ctx, p, ""); err != nil {
					t.Fatal(err)
				}
				if err := svc.ProcessInboundEmail(ctx, p, ""); err != nil {
					t.Fatal(err)
				}
			}
			var job model.SupportInboundJob
			if err := db.First(&job).Error; err != nil {
				t.Fatal(err)
			}
			if job.Kind != "archived_forward" || job.Status != "completed" || job.Payload != "" || job.ConversationID != nil {
				t.Fatal("archived receipt retained content or created a conversation")
			}
			for _, table := range []string{"support_conversations", "support_messages", "support_attachments", "support_email_logs", "support_email_webhook_events"} {
				var count int64
				if err := db.Table(table).Count(&count).Error; err != nil || count != 0 {
					t.Fatalf("%s: count=%d, err=%v", table, count, err)
				}
			}
			boxes, err := svc.supportInboxService.ListMailboxesAdmin(ctx, r.WorkspaceID)
			if err != nil || len(boxes) != 1 || boxes[0].Active {
				t.Fatalf("expected one archived inbox: %v", err)
			}
			stats := boxes[0].ArchivedForwarding
			if stats == nil || stats.Count != 1 || stats.LastReceivedAt == nil || stats.InboundAddress != r.InboundAddress {
				t.Fatalf("wrong counters: %+v", stats)
			}
			routes, err := env.routeRepo.ListByWorkspace(ctx, r.WorkspaceID)
			if err != nil || len(routes) != 1 || routes[0].ID != shared.ID {
				t.Fatalf("expected shared route only: %v", err)
			}
		})
	}
}

func TestArchivedForwardingRemainsPausedUntilSetup(t *testing.T) {
	ctx := t.Context()
	env, r, p := forwardingFixture(t)
	inbox := env.service.supportInboxService
	args := model.CreateSupportEmailRouteRequest{MailboxID: r.MailboxID, SourceAddress: r.SourceAddress}
	db := env.convRepo.DB()
	mustExec(t, db, "INSERT INTO support_triage_rules (workspace_id,name,target_mailbox_id,created_by_id) VALUES (?,?,?,?)", r.WorkspaceID, "test", *r.MailboxID, r.CreatedByID)
	archiveForwardingFixture(t, env, r)
	var active bool
	if err := db.Raw("SELECT active FROM support_triage_rules").Scan(&active).Error; err != nil || active {
		t.Fatalf("target rule still active: %v", err)
	}
	if _, err := inbox.CreateEmailRoute(ctx, r.WorkspaceID, args, r.CreatedByID); err == nil {
		t.Fatal("enabled route while archived")
	}
	if err := env.routeRepo.Update(ctx, r); err != nil {
		t.Fatal(err)
	}
	on := true
	if _, err := inbox.UpdateMailbox(ctx, r.WorkspaceID, *r.MailboxID, model.UpdateSupportMailboxRequest{Active: &on}); err != nil {
		t.Fatal(err)
	}
	if err := env.service.AcceptInboundEmail(ctx, p, ""); err != nil {
		t.Fatal(err)
	}
	paused, err := env.routeRepo.GetByID(ctx, r.WorkspaceID, r.ID)
	if err != nil || paused.Active || paused.ArchivedInboundCount != 1 {
		t.Fatalf("restore reopened forwarding: %v", err)
	}
	enabled, err := inbox.CreateEmailRoute(ctx, r.WorkspaceID, args, r.CreatedByID)
	if err != nil || !enabled.Active || enabled.ArchivedAt != nil || enabled.ArchivedInboundCount != 0 || enabled.InboundAddress != r.InboundAddress {
		t.Fatalf("incorrect reactivation: %v", err)
	}
	p.MessageID = "after-setup"
	if err := env.service.ProcessInboundEmail(ctx, p, ""); err != nil {
		t.Fatal(err)
	}
	var conv model.SupportConversation
	if err := db.First(&conv).Error; err != nil || derefString(conv.MailboxID) != *r.MailboxID {
		t.Fatalf("new conversation failed: %v", err)
	}
}

func TestArchivedForwardingPreservesThread(t *testing.T) {
	for _, same := range []bool{true, false} {
		t.Run(map[bool]string{true: "same inbox", false: "unrelated shared thread"}[same], func(t *testing.T) {
			ctx := t.Context()
			env, r, p := forwardingFixture(t)
			c := &model.SupportConversation{ID: uuid.NewString(), WorkspaceID: r.WorkspaceID, Channel: "email", Source: "email", Subject: "Existing", Status: "open", CustomerEmail: &p.From}
			if same {
				c.MailboxID = r.MailboxID
			}
			if err := env.convRepo.Create(ctx, c); err != nil {
				t.Fatal(err)
			}
			entry := &model.SupportEmailLog{ID: uuid.NewString(), ConversationID: c.ID, WorkspaceID: c.WorkspaceID, Direction: "outbound", ToEmail: p.From, RFCMessageID: "<sent@example.test>", Status: "sent"}
			if err := env.emailLogRepo.Create(ctx, entry); err != nil {
				t.Fatal(err)
			}
			archiveForwardingFixture(t, env, r)
			p.Headers = []model.PostmarkHeader{{Name: "In-Reply-To", Value: entry.RFCMessageID}}
			if err := env.service.AcceptInboundEmail(ctx, p, ""); err != nil {
				t.Fatal(err)
			}
			if err := env.service.processNextInboundJob(ctx, "email"); err != nil {
				t.Fatal(err)
			}
			messages, err := env.messageRepo.ListByConversation(ctx, c.WorkspaceID, c.ID, false)
			if err != nil || (same && len(messages) != 1) || (!same && len(messages) != 0) {
				t.Fatalf("messages=%d err=%v", len(messages), err)
			}
		})
	}
}

func TestArchivedForwardingAdminReminders(t *testing.T) {
	ctx := context.Background()
	env, r, _ := forwardingFixture(t)
	db := env.convRepo.DB()
	for _, id := range []string{r.CreatedByID, "other"} {
		seedWorkspaceMember(t, db, uuid.NewString(), r.WorkspaceID, id, id+"@example.test", "Admin", model.RoleAdmin)
	}
	seedWorkspaceMember(t, db, uuid.NewString(), r.WorkspaceID, "regular", "regular@example.test", "Member", model.RoleMember)
	archiveForwardingFixture(t, env, r)
	n := &healthNotificationRecorder{}
	for i, step := range []struct{ hour, count, want int }{{1, 1, 1}, {25, 1, 1}, {25, 2, 2}, {48, 3, 2}, {170, 4, 3}, {180, 5, 3}} {
		row, err := env.routeRepo.GetByID(ctx, r.WorkspaceID, r.ID)
		if err != nil || row.ArchivedAt == nil {
			t.Fatalf("load archived route: %v", err)
		}
		received := row.ArchivedAt.Add(time.Duration(step.hour) * time.Hour)
		row.ArchivedLastInboundAt = &received
		row.ArchivedInboundCount = int64(step.count)
		if err := sendForwardingAlert(ctx, db, n, *row, received, nil, nil); err != nil {
			t.Fatal(err)
		}
		if len(n.events) != step.want {
			t.Fatalf("step %d: wanted %d events got %d", i, step.want, len(n.events))
		}
	}
	for i, e := range n.events {
		if !e.SkipFollowers || e.SkipEmailDelivery != (i == 0) || slices.Contains(e.ExplicitRecipients, "regular") ||
			!slices.Contains(e.ExplicitRecipients, r.CreatedByID) || slices.Contains(e.ExplicitRecipients, "other") != (i != 0) {
			t.Fatalf("wrong audience at stage %d: %+v", i, e)
		}
	}
}

func TestArchivedForwardingMonitor(t *testing.T) {
	ctx := t.Context()
	env, route, p := forwardingFixture(t)
	archiveForwardingFixture(t, env, route)
	db := env.convRepo.DB()
	if err := env.service.AcceptInboundEmail(ctx, p, ""); err != nil {
		t.Fatal(err)
	}
	var job model.SupportInboundJob
	if err := db.First(&job).Error; err != nil {
		t.Fatal(err)
	}
	now := job.AvailableAt.Add(time.Minute)
	mustExec(t, db, "UPDATE support_email_routes SET archived_inbound_count=?, archive_alert_stage=3 WHERE id=?", archivedForwardingOpsThreshold, route.ID)
	env.service.notificationService = &NotificationService{}
	m := &fakeInboundBacklogMailer{}
	for range 2 {
		env.service.deliverForwardingAlerts(ctx, now, m, []string{"ops@example.test"})
	}
	if len(m.sent) != 1 || m.sent[0].to != "ops@example.test" {
		t.Fatalf("expected one volume alert, got %+v", m.sent)
	}
	// The receipt expires independently from the aggregate. Other mail stays intact.
	other := &model.SupportInboundJob{ID: uuid.NewString(), Kind: "email", Status: "completed", AvailableAt: now}
	if err := db.Create(other).Error; err != nil {
		t.Fatal(err)
	}
	env.service.deliverForwardingAlerts(ctx, now.Add(31*24*time.Hour), m, nil)
	var jobs []model.SupportInboundJob
	if err := db.Find(&jobs).Error; err != nil || len(jobs) != 1 || jobs[0].ID != other.ID {
		t.Fatalf("unexpected receipts after pruning: %d, %v", len(jobs), err)
	}
}

func TestArchivedForwardingEmailDelivery(t *testing.T) {
	ctx := t.Context()
	now := time.Now().UTC()
	db := newNotificationServiceTestDB(t)
	mailer := &stubEmailSender{}
	svc := NewNotificationService(repository.NewNotificationRepository(db),
		repository.NewNotificationPreferenceRepository(db), repository.NewUserNotificationSettingsRepository(db),
		repository.NewFollowerRepository(db), repository.NewUserRepository(db), repository.NewWorkspaceRepository(db),
		nil, mailer, "")
	event := model.NotificationEventInput{
		WorkspaceID: "w", EntityType: archivedForwardingEntity, EntityID: uuid.NewString(),
		EventType: archivedForwardingEntity + ".detected", Title: "Forwarding alert",
		Metadata: model.JSONB{"source_address": "Source@example.test", "inbound_address": "inbound@example.test"},
	}
	for _, user := range []string{"source", "inbound", "optout", "admin"} {
		seedNotificationServiceUserSettings(t, db, user, user != "optout", "daily", nil, now)
		seedNotificationServiceUser(t, db, user, user+"@example.test", "Admin", now)
		plans, err := svc.buildDeliveryPlans(ctx, user, event, "high", now)
		if err != nil || len(plans) == 0 || plans[0].Channel != "in_app" || plans[0].Status != "delivered" {
			t.Fatalf("missing in-app alert for %s: %v, %v", user, plans, err)
		}
	}
	if len(mailer.sent) != 1 || mailer.sent[0].to != "admin@example.test" {
		t.Fatalf("unexpected delivery: %+v", mailer.sent)
	}
}
