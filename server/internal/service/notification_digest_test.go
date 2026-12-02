package service

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

type stubEmailSender struct {
	sent []sentEmail
	err  error
}

type sentEmail struct {
	to       string
	subject  string
	htmlBody string
	textBody string
}

func (s *stubEmailSender) SendEmail(to, subject, htmlBody, textBody string) error {
	if s.err != nil {
		return s.err
	}
	s.sent = append(s.sent, sentEmail{
		to:       to,
		subject:  subject,
		htmlBody: htmlBody,
		textBody: textBody,
	})
	return nil
}

func TestLatestDigestCutoff(t *testing.T) {
	now := time.Date(2026, time.March, 10, 8, 0, 0, 0, time.UTC)

	dailyCutoff := latestDigestCutoff(now, &model.UserNotificationSettings{
		EmailDigestFrequency: "daily",
		EmailDigestTime:      "09:00",
		Timezone:             "UTC",
	})
	expectedDaily := time.Date(2026, time.March, 9, 9, 0, 0, 0, time.UTC)
	if !dailyCutoff.Equal(expectedDaily) {
		t.Fatalf("daily cutoff = %s, want %s", dailyCutoff, expectedDaily)
	}

	weeklyCutoff := latestDigestCutoff(now, &model.UserNotificationSettings{
		EmailDigestFrequency: "weekly",
		EmailDigestTime:      "09:00",
		EmailDigestDay:       1,
		Timezone:             "UTC",
	})
	expectedWeekly := time.Date(2026, time.March, 9, 9, 0, 0, 0, time.UTC)
	if !weeklyCutoff.Equal(expectedWeekly) {
		t.Fatalf("weekly cutoff = %s, want %s", weeklyCutoff, expectedWeekly)
	}
}

func TestRenderDigestEmailLinksToNotificationPages(t *testing.T) {
	db := newNotificationDigestTestDB(t)
	if err := db.Exec(`CREATE TABLE workspaces (id TEXT PRIMARY KEY, name TEXT NOT NULL, slug TEXT NOT NULL)`).Error; err != nil {
		t.Fatal(err)
	}
	for _, workspace := range [][3]string{{"ws-1", "Acme", "acme"}, {"ws-2", "Beta", "beta"}} {
		if err := db.Exec(`INSERT INTO workspaces (id, name, slug) VALUES (?, ?, ?)`, workspace[0], workspace[1], workspace[2]).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc := NewNotificationService(nil, nil, nil, nil, nil, repository.NewWorkspaceRepository(db), nil, nil, "https://app.helpin.ai")
	items := []digestNotificationItem{
		{WorkspaceID: "ws-1", Title: "Task updated", EventCount: 1},
		{WorkspaceID: "ws-2", Title: "Conversation replied", EventCount: 1},
	}
	_, htmlBody, textBody := svc.renderDigestEmail(context.Background(), items)
	for _, link := range []string{
		"https://app.helpin.ai/w/acme/notifications",
		"https://app.helpin.ai/w/beta/notifications",
	} {
		if !strings.Contains(htmlBody, `href="`+link+`"`) || !strings.Contains(textBody, link) {
			t.Fatalf("digest missing workspace notification link %q", link)
		}
	}
	if strings.Contains(htmlBody, `href="https://app.helpin.ai/w/acme"`) {
		t.Fatal("digest links to workspace home instead of notifications")
	}
	_, singleHTML, singleText := svc.renderDigestEmail(context.Background(), items[:1])
	if !strings.Contains(singleHTML, `href="https://app.helpin.ai/w/acme/notifications"`) ||
		!strings.Contains(singleHTML, "View All Notifications") ||
		!strings.Contains(singleText, "View all notifications: https://app.helpin.ai/w/acme/notifications") {
		t.Fatal("single-workspace digest CTA does not open notifications")
	}

	_, immediateHTML, immediateText := svc.renderImmediateEmail(context.Background(), model.NotificationEventInput{
		WorkspaceID: "ws-1", EntityType: "support_conversation", EntityID: "conv-1", Title: "Customer replied",
	})
	conversationURL := "https://app.helpin.ai/w/acme/support/conv-1"
	if !strings.Contains(immediateHTML, `href="`+conversationURL+`"`) || !strings.Contains(immediateText, "View in Helpin: "+conversationURL) {
		t.Fatal("immediate notification does not open the conversation")
	}
}

func TestDigestEntriesShowPreviewAndOpenEachItem(t *testing.T) {
	db := newNotificationDigestTestDB(t)
	if err := db.Exec(`CREATE TABLE workspaces (id TEXT PRIMARY KEY, name TEXT NOT NULL, slug TEXT NOT NULL)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO workspaces (id, name, slug) VALUES ('ws', 'Acme', 'acme')`).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewNotificationService(nil, nil, nil, nil, nil, repository.NewWorkspaceRepository(db), nil, nil, "https://app.helpin.ai")
	items := []digestNotificationItem{{WorkspaceID: "ws", Title: "Mentioned you in the roadmap", Body: "Please review the Q4 goals", EntityType: "epic", EntityID: "epic-1", EventCount: 1}}
	_, htmlBody, textBody := svc.renderDigestEmail(context.Background(), items)
	link := "https://app.helpin.ai/w/acme/pm/epics/epic-1"
	if !strings.Contains(htmlBody, `href="`+link+`"`) || !strings.Contains(textBody, link) {
		t.Fatal("digest item does not link to its epic")
	}
	if !strings.Contains(htmlBody, "Please review the Q4 goals") || !strings.Contains(textBody, "Please review the Q4 goals") {
		t.Fatal("digest item missing preview")
	}
}

func TestDigestItemHTMLHighlightsOnlyActorAndLinksEntity(t *testing.T) {
	tests := []struct {
		name   string
		item   digestNotificationItem
		want   []string
		absent []string
	}{
		{name: "assignment", item: digestNotificationItem{Title: "Sam Lee assigned you to Fix billing", ActorName: "Sam Lee", EntityTitle: "Fix billing", EntityType: "task", EventCount: 1}, want: []string{`>Sam Lee</strong> assigned you to <a `, `>Fix billing</a>`}, absent: []string{">View task</a>", "<strong>Fix billing"}},
		{name: "status update and grouped count", item: digestNotificationItem{Title: "Sam Lee moved Fix billing to In Progress", ActorName: "Sam Lee", EntityTitle: "Fix billing", EventCount: 4}, want: []string{`>Sam Lee</strong> moved <a `, `>Fix billing</a> to In Progress`, `>(+3 more updates)</span>`}},
		{name: "escaped names", item: digestNotificationItem{Title: "Sam <Lee> assigned you to Fix <billing> & refunds", ActorName: "Sam <Lee>", EntityTitle: "Fix <billing> & refunds"}, want: []string{`>Sam &lt;Lee&gt;</strong>`, `>Fix &lt;billing&gt; &amp; refunds</a>`}, absent: []string{"<Lee>", "<billing>"}},
		{name: "legacy entry", item: digestNotificationItem{Title: "Sam Lee updated Fix billing", EntityType: "task"}, want: []string{"Sam Lee updated Fix billing", ">View task</a>"}, absent: []string{"<strong"}},
		{name: "renamed task", item: digestNotificationItem{Title: "Sam Lee updated Old name", ActorName: "Sam Lee", EntityTitle: "New name", EntityType: "task"}, want: []string{">Sam Lee</strong> updated Old name", ">View task</a>"}, absent: []string{">New name</a>"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := digestItemHTML(tt.item, "https://app.helpin.ai/w/acme/pm/tasks/task-1")
			for _, want := range tt.want {
				if !strings.Contains(got, want) {
					t.Errorf("missing %q in %s", want, got)
				}
			}
			for _, absent := range tt.absent {
				if strings.Contains(got, absent) {
					t.Errorf("unexpected %q in %s", absent, got)
				}
			}
		})
	}
}

func TestDigestTaskLinksAreVisiblyLinkedWithoutBoldText(t *testing.T) {
	db := newNotificationDigestTestDB(t)
	mustExecDigest(t, db, `CREATE TABLE workspaces (id TEXT PRIMARY KEY, name TEXT NOT NULL, slug TEXT NOT NULL)`)
	mustExecDigest(t, db, `INSERT INTO workspaces VALUES ('ws', 'Acme', 'acme')`)
	svc := NewNotificationService(nil, nil, nil, nil, nil, repository.NewWorkspaceRepository(db), nil, nil, "https://app.helpin.ai")
	_, htmlBody, textBody := svc.renderDigestEmail(context.Background(), []digestNotificationItem{{WorkspaceID: "ws", Title: "Sam updated <Task & one>", EntityType: "task", EntityID: "task-1", EventCount: 1}})
	link := "https://app.helpin.ai/w/acme/pm/tasks/task-1"
	want := `href="` + link + `" target="_blank" style="color:#2563eb;text-decoration:underline;font-weight:400;"`
	if !strings.Contains(htmlBody, want) || !strings.Contains(textBody, link) {
		t.Fatal("task must have a visible, normal-weight link in HTML and its URL in plain text")
	}
	if !strings.Contains(htmlBody, "Sam updated &lt;Task &amp; one&gt;") {
		t.Fatal("notification title must be escaped")
	}
}

func TestProcessPendingDigestsCombinesWorkspacesIntoOneEmail(t *testing.T) {
	db := newNotificationDigestTestDB(t)
	ctx := context.Background()
	now := time.Date(2026, time.March, 10, 10, 0, 0, 0, time.UTC)
	mustExecDigest(t, db, `INSERT INTO users (id, email, password_hash, full_name, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`, "user-1", "user@example.com", "hash", "Digest User", now, now)
	mustExecDigest(t, db, `INSERT INTO user_notification_settings (id, user_id, email_enabled, email_digest_frequency, email_digest_time, email_digest_day, do_not_disturb, badge_mode, timezone, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, "settings-1", "user-1", true, "daily", "09:00", 1, false, "all", "UTC", now, now)
	mustExecDigest(t, db, `CREATE TABLE workspaces (id TEXT PRIMARY KEY, name TEXT NOT NULL, slug TEXT NOT NULL)`)
	mustExecDigest(t, db, `INSERT INTO workspaces VALUES ('ws-1', 'Acme', 'acme'), ('ws-2', 'Beta', 'beta')`)
	seedNotificationDigestCase(t, db, now)
	mustExecDigest(t, db, `UPDATE notification_events SET title = 'Sam Lee updated Task A', actor_snapshot = '{"name":"Sam Lee"}' WHERE id = 'event-due-unread'`)
	mustExecDigest(t, db, `UPDATE notifications SET entity_snapshot = '{"title":"Task A"}' WHERE id = 'notif-due-unread'`)
	mustExecDigest(t, db, `UPDATE notifications SET status = 'unread', workspace_id = 'ws-2' WHERE id = 'notif-due-read'`)
	emailer := &stubEmailSender{}
	svc := NewNotificationService(repository.NewNotificationRepository(db), repository.NewNotificationPreferenceRepository(db), repository.NewUserNotificationSettingsRepository(db), nil, repository.NewUserRepository(db), repository.NewWorkspaceRepository(db), nil, emailer, "https://app.helpin.ai")
	if err := svc.ProcessPendingDigests(ctx, now); err != nil {
		t.Fatal(err)
	}
	if len(emailer.sent) != 1 {
		t.Fatalf("want one combined digest, got %d", len(emailer.sent))
	}
	for _, link := range []string{"https://app.helpin.ai/w/acme/pm/tasks/task-1", "https://app.helpin.ai/w/beta/pm/tasks/task-2"} {
		if !strings.Contains(emailer.sent[0].htmlBody, `href="`+link+`"`) || !strings.Contains(emailer.sent[0].textBody, link) {
			t.Fatalf("missing task link %s", link)
		}
	}
	if !strings.Contains(emailer.sent[0].htmlBody, `>Sam Lee</strong> updated <a `) || !strings.Contains(emailer.sent[0].htmlBody, `>Task A</a>`) {
		t.Fatal("actor and entity snapshots must reach digest formatting")
	}
	if !strings.Contains(emailer.sent[0].htmlBody, "All workspaces") || !strings.Contains(emailer.sent[0].htmlBody, "You have notifications enabled across 2 workspaces") {
		t.Fatal("combined digest footer must describe all workspaces")
	}
	assertDeliveryStatus(t, db, "delivery-due-unread", "delivered")
	assertDeliveryStatus(t, db, "delivery-due-read", "delivered")
	if err := svc.ProcessPendingDigests(ctx, now); err != nil {
		t.Fatal(err)
	}
	if len(emailer.sent) != 1 {
		t.Fatal("digest was sent again in the same period")
	}
}

func TestBuildDigestItemsKeepsItemContext(t *testing.T) {
	now := time.Now()
	items, _, _ := buildDigestItems([]repository.PendingDigestDelivery{{DeliveryID: "delivery", NotificationID: "notification", WorkspaceID: "ws", NotificationStatus: "unread", EventTitle: "Mentioned you", EventMetadata: model.JSONB{"digest_preview": "Please review"}, EntityType: "epic", EntityID: "epic-1", CreatedAt: now}}, now)
	if len(items) != 1 || items[0].Body != "Please review" || items[0].EntityType != "epic" || items[0].EntityID != "epic-1" {
		t.Fatalf("digest item context = %+v", items)
	}
}

func TestBuildDigestItemsDoesNotReuseOlderPreview(t *testing.T) {
	now := time.Now()
	deliveries := []repository.PendingDigestDelivery{
		{DeliveryID: "old", NotificationID: "notification", WorkspaceID: "ws", NotificationStatus: "unread", EventTitle: "Commented on Roadmap", EventMetadata: model.JSONB{"digest_preview": "Old private detail"}, EntityType: "epic", EntityID: "epic-1", CreatedAt: now},
		{DeliveryID: "new", NotificationID: "notification", WorkspaceID: "ws", NotificationStatus: "unread", EventTitle: "Roadmap updated", EntityType: "epic", EntityID: "epic-1", CreatedAt: now.Add(time.Minute)},
	}
	items, _, _ := buildDigestItems(deliveries, now.Add(time.Hour))
	if len(items) != 1 || items[0].Title != "Roadmap updated" || items[0].Body != "" {
		t.Fatalf("digest reused old preview: %+v", items)
	}
}

func TestProcessPendingDigests_SendsDueDigestAndSkipsResolvedNotifications(t *testing.T) {
	db := newNotificationDigestTestDB(t)
	ctx := context.Background()
	now := time.Date(2026, time.March, 10, 10, 0, 0, 0, time.UTC)

	mustExecDigest(t, db, `INSERT INTO users (id, email, password_hash, full_name, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		"user-1", "user@example.com", "hash", "Digest User", now, now)
	mustExecDigest(t, db, `INSERT INTO user_notification_settings (id, user_id, email_enabled, email_digest_frequency, email_digest_time, email_digest_day, do_not_disturb, badge_mode, timezone, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"settings-1", "user-1", true, "daily", "09:00", 1, false, "all", "UTC", now, now)

	seedNotificationDigestCase(t, db, now)

	emailer := &stubEmailSender{}
	service := NewNotificationService(
		repository.NewNotificationRepository(db),
		repository.NewNotificationPreferenceRepository(db),
		repository.NewUserNotificationSettingsRepository(db),
		nil,
		repository.NewUserRepository(db),
		nil,
		nil,
		emailer,
		"",
	)

	if err := service.ProcessPendingDigests(ctx, now); err != nil {
		t.Fatalf("ProcessPendingDigests: %v", err)
	}

	if len(emailer.sent) != 1 {
		t.Fatalf("expected 1 digest email, got %d", len(emailer.sent))
	}
	if got := emailer.sent[0].to; got != "user@example.com" {
		t.Fatalf("digest recipient = %q, want %q", got, "user@example.com")
	}
	if !strings.Contains(emailer.sent[0].textBody, "Task A was updated") {
		t.Fatalf("digest body missing due unread notification: %q", emailer.sent[0].textBody)
	}
	if strings.Contains(emailer.sent[0].textBody, "Task B was resolved") {
		t.Fatalf("digest body should not include read notification: %q", emailer.sent[0].textBody)
	}
	if strings.Contains(emailer.sent[0].textBody, "Task C will wait") {
		t.Fatalf("digest body should not include future notification: %q", emailer.sent[0].textBody)
	}

	assertDeliveryStatus(t, db, "delivery-due-unread", "delivered")
	assertDeliveryStatus(t, db, "delivery-due-read", "skipped")
	assertDeliveryStatus(t, db, "delivery-future-unread", "pending")
}

func TestProcessPendingDigests_RespectsCurrentWorkspaceEmailPreferences(t *testing.T) {
	db := newNotificationDigestTestDB(t)
	ctx := context.Background()
	now := time.Date(2026, time.March, 10, 10, 0, 0, 0, time.UTC)

	mustExecDigest(t, db, `INSERT INTO users (id, email, password_hash, full_name, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		"user-1", "user@example.com", "hash", "Digest User", now, now)
	mustExecDigest(t, db, `INSERT INTO user_notification_settings (id, user_id, email_enabled, email_digest_frequency, email_digest_time, email_digest_day, do_not_disturb, badge_mode, timezone, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"settings-1", "user-1", true, "daily", "09:00", 1, false, "all", "UTC", now, now)
	mustExecDigest(t, db, `INSERT INTO notification_preferences (id, user_id, workspace_id, mute_workspace, channel_preferences, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		"pref-1", "user-1", "ws-1", false, `{"comments":{"in_app":true,"email":false}}`, now, now)

	seedNotificationDigestCase(t, db, now)

	emailer := &stubEmailSender{}
	service := NewNotificationService(
		repository.NewNotificationRepository(db),
		repository.NewNotificationPreferenceRepository(db),
		repository.NewUserNotificationSettingsRepository(db),
		nil,
		repository.NewUserRepository(db),
		nil,
		nil,
		emailer,
		"",
	)

	if err := service.ProcessPendingDigests(ctx, now); err != nil {
		t.Fatalf("ProcessPendingDigests: %v", err)
	}

	if len(emailer.sent) != 0 {
		t.Fatalf("expected no digest email when workspace email category is disabled, got %d", len(emailer.sent))
	}

	assertDeliveryStatus(t, db, "delivery-due-unread", "skipped")
	assertDeliveryStatus(t, db, "delivery-due-read", "skipped")
	assertDeliveryStatus(t, db, "delivery-future-unread", "pending")
}

func TestProcessPendingDigests_SkipsWhenAccountEmailDisabled(t *testing.T) {
	db := newNotificationDigestTestDB(t)
	ctx := context.Background()
	now := time.Date(2026, time.March, 10, 10, 0, 0, 0, time.UTC)

	mustExecDigest(t, db, `INSERT INTO users (id, email, password_hash, full_name, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		"user-1", "user@example.com", "hash", "Digest User", now, now)
	mustExecDigest(t, db, `INSERT INTO user_notification_settings (id, user_id, email_enabled, email_digest_frequency, email_digest_time, email_digest_day, do_not_disturb, badge_mode, timezone, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"settings-1", "user-1", false, "daily", "09:00", 1, false, "all", "UTC", now, now)

	seedNotificationDigestCase(t, db, now)

	emailer := &stubEmailSender{}
	service := NewNotificationService(
		repository.NewNotificationRepository(db),
		repository.NewNotificationPreferenceRepository(db),
		repository.NewUserNotificationSettingsRepository(db),
		nil,
		repository.NewUserRepository(db),
		nil,
		nil,
		emailer,
		"",
	)

	if err := service.ProcessPendingDigests(ctx, now); err != nil {
		t.Fatalf("ProcessPendingDigests: %v", err)
	}

	if len(emailer.sent) != 0 {
		t.Fatalf("expected no digest email when account email is disabled, got %d", len(emailer.sent))
	}
	assertDeliveryStatus(t, db, "delivery-due-unread", "skipped")
	assertDeliveryStatus(t, db, "delivery-due-read", "skipped")
	assertDeliveryStatus(t, db, "delivery-future-unread", "skipped")
}

func TestProcessPendingDigests_SkipsWhenDNDUntilIsActive(t *testing.T) {
	db := newNotificationDigestTestDB(t)
	ctx := context.Background()
	now := time.Date(2026, time.March, 10, 10, 0, 0, 0, time.UTC)
	future := now.Add(30 * time.Minute)

	mustExecDigest(t, db, `INSERT INTO users (id, email, password_hash, full_name, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		"user-1", "user@example.com", "hash", "Digest User", now, now)
	mustExecDigest(t, db, `INSERT INTO user_notification_settings (id, user_id, email_enabled, email_digest_frequency, email_digest_time, email_digest_day, do_not_disturb, dnd_until, badge_mode, timezone, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"settings-1", "user-1", true, "daily", "09:00", 1, false, future, "all", "UTC", now, now)

	seedNotificationDigestCase(t, db, now)

	emailer := &stubEmailSender{}
	service := NewNotificationService(
		repository.NewNotificationRepository(db),
		repository.NewNotificationPreferenceRepository(db),
		repository.NewUserNotificationSettingsRepository(db),
		nil,
		repository.NewUserRepository(db),
		nil,
		nil,
		emailer,
		"",
	)

	if err := service.ProcessPendingDigests(ctx, now); err != nil {
		t.Fatalf("ProcessPendingDigests: %v", err)
	}

	if len(emailer.sent) != 0 {
		t.Fatalf("expected no digest email while dnd_until is active, got %d", len(emailer.sent))
	}
	assertDeliveryStatus(t, db, "delivery-due-unread", "skipped")
	assertDeliveryStatus(t, db, "delivery-due-read", "skipped")
	assertDeliveryStatus(t, db, "delivery-future-unread", "skipped")
}

func TestProcessPendingDigests_FailsWhenUserRepositoryMissing(t *testing.T) {
	db := newNotificationDigestTestDB(t)
	ctx := context.Background()
	now := time.Date(2026, time.March, 10, 10, 0, 0, 0, time.UTC)

	mustExecDigest(t, db, `INSERT INTO user_notification_settings (id, user_id, email_enabled, email_digest_frequency, email_digest_time, email_digest_day, do_not_disturb, badge_mode, timezone, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"settings-1", "user-1", true, "daily", "09:00", 1, false, "all", "UTC", now, now)

	seedNotificationDigestCase(t, db, now)

	service := NewNotificationService(
		repository.NewNotificationRepository(db),
		repository.NewNotificationPreferenceRepository(db),
		repository.NewUserNotificationSettingsRepository(db),
		nil,
		nil,
		nil,
		nil,
		&stubEmailSender{},
		"",
	)

	if err := service.ProcessPendingDigests(ctx, now); err != nil {
		t.Fatalf("ProcessPendingDigests: %v", err)
	}

	assertDeliveryStatus(t, db, "delivery-due-unread", "failed")
	assertDeliveryStatus(t, db, "delivery-due-read", "failed")
	assertDeliveryStatus(t, db, "delivery-future-unread", "pending")
}

func TestProcessPendingDigests_MarksIncludedRowsFailedOnSendError(t *testing.T) {
	db := newNotificationDigestTestDB(t)
	ctx := context.Background()
	now := time.Date(2026, time.March, 10, 10, 0, 0, 0, time.UTC)

	mustExecDigest(t, db, `INSERT INTO users (id, email, password_hash, full_name, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		"user-1", "user@example.com", "hash", "Digest User", now, now)
	mustExecDigest(t, db, `INSERT INTO user_notification_settings (id, user_id, email_enabled, email_digest_frequency, email_digest_time, email_digest_day, do_not_disturb, badge_mode, timezone, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"settings-1", "user-1", true, "daily", "09:00", 1, false, "all", "UTC", now, now)

	seedNotificationDigestCase(t, db, now)

	emailer := &stubEmailSender{err: fmt.Errorf("postmark timeout")}
	service := NewNotificationService(
		repository.NewNotificationRepository(db),
		repository.NewNotificationPreferenceRepository(db),
		repository.NewUserNotificationSettingsRepository(db),
		nil,
		repository.NewUserRepository(db),
		nil,
		nil,
		emailer,
		"",
	)

	if err := service.ProcessPendingDigests(ctx, now); err != nil {
		t.Fatalf("ProcessPendingDigests: %v", err)
	}

	assertDeliveryStatus(t, db, "delivery-due-unread", "failed")
	assertDeliveryStatus(t, db, "delivery-due-read", "skipped")
	assertDeliveryStatus(t, db, "delivery-future-unread", "pending")
}

func newNotificationDigestTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	dbName := fmt.Sprintf("file:notification-digest-%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dbName), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite db: %v", err)
	}

	statements := []string{
		`CREATE TABLE users (
			id TEXT PRIMARY KEY,
			email TEXT NOT NULL,
			password_hash TEXT NOT NULL,
			full_name TEXT NOT NULL,
			email_verified_at DATETIME,
			google_subject TEXT,
			avatar_url TEXT,
			avatar_style TEXT,
			avatar_seed TEXT,
			avatar_background_mode TEXT,
			avatar_background_color TEXT,
			default_workspace_id TEXT,
			totp_secret_encrypted TEXT,
			totp_verified BOOLEAN NOT NULL DEFAULT 0,
			recovery_codes_encrypted TEXT,
			is_platform_admin BOOLEAN NOT NULL DEFAULT 0,
			is_server_admin BOOLEAN NOT NULL DEFAULT 0,
			sessions_revoked_at DATETIME,
			platform_role TEXT,
			suspended_at DATETIME,
			admin_sessions_revoked_at DATETIME,
			admin_totp_last_step INTEGER,
			signup_verification_pending BOOLEAN NOT NULL DEFAULT 0,
			created_at DATETIME,
			updated_at DATETIME
		)`,
		`CREATE TABLE user_notification_settings (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			email_enabled BOOLEAN NOT NULL,
			email_digest_frequency TEXT NOT NULL,
			email_digest_time TEXT NOT NULL,
			email_digest_day INTEGER NOT NULL,
			do_not_disturb BOOLEAN NOT NULL,
			dnd_until DATETIME,
			badge_mode TEXT NOT NULL,
			timezone TEXT NOT NULL,
			created_at DATETIME,
			updated_at DATETIME
		)`,
		`CREATE TABLE notification_preferences (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			workspace_id TEXT NOT NULL,
			team_id TEXT,
			mute_workspace BOOLEAN NOT NULL,
			do_not_disturb BOOLEAN NOT NULL DEFAULT 0,
			dnd_until DATETIME,
			email_enabled BOOLEAN NOT NULL DEFAULT 1,
			email_digest_frequency TEXT,
			email_digest_time TEXT,
			email_digest_day INTEGER,
			timezone TEXT,
			channel_preferences TEXT,
			badge_mode TEXT,
			created_at DATETIME,
			updated_at DATETIME
		)`,
		`CREATE TABLE notifications (
			id TEXT PRIMARY KEY,
			workspace_id TEXT NOT NULL,
			recipient_id TEXT NOT NULL,
			actor_id TEXT,
			entity_type TEXT NOT NULL,
			entity_id TEXT NOT NULL,
			event_type TEXT NOT NULL,
			title TEXT NOT NULL,
			body TEXT,
			metadata TEXT,
			latest_event_category TEXT NOT NULL,
			actor_snapshot TEXT,
			entity_snapshot TEXT,
			parent_entity_snapshot TEXT,
			event_count INTEGER NOT NULL,
			last_event_at DATETIME,
			status TEXT NOT NULL,
			snoozed_until DATETIME,
			read_at DATETIME,
			archived_at DATETIME,
			priority TEXT NOT NULL,
			created_at DATETIME,
			updated_at DATETIME
		)`,
		`CREATE TABLE notification_events (
			id TEXT PRIMARY KEY,
			notification_id TEXT NOT NULL,
			actor_id TEXT,
			event_type TEXT NOT NULL,
			title TEXT NOT NULL,
			metadata TEXT,
			category TEXT NOT NULL,
			actor_snapshot TEXT,
			priority TEXT NOT NULL,
			created_at DATETIME
		)`,
		`CREATE TABLE notification_deliveries (
			id TEXT PRIMARY KEY,
			notification_event_id TEXT NOT NULL,
			channel TEXT NOT NULL,
			status TEXT NOT NULL,
			delivered_at DATETIME,
			error TEXT,
			external_message_id TEXT,
			created_at DATETIME,
			updated_at DATETIME
		)`,
	}

	for _, stmt := range statements {
		mustExecDigest(t, db, stmt)
	}

	return db
}

func seedNotificationDigestCase(t *testing.T, db *gorm.DB, now time.Time) {
	t.Helper()

	dueAt := time.Date(2026, time.March, 10, 8, 30, 0, 0, time.UTC)
	futureAt := time.Date(2026, time.March, 10, 9, 30, 0, 0, time.UTC)

	mustExecDigest(t, db, `INSERT INTO notifications (id, workspace_id, recipient_id, entity_type, entity_id, event_type, title, latest_event_category, event_count, last_event_at, status, priority, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"notif-due-unread", "ws-1", "user-1", "task", "task-1", "task.comment", "Task A was updated", "comments", 1, dueAt, "unread", "normal", dueAt, dueAt)
	mustExecDigest(t, db, `INSERT INTO notifications (id, workspace_id, recipient_id, entity_type, entity_id, event_type, title, latest_event_category, event_count, last_event_at, status, priority, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"notif-due-read", "ws-1", "user-1", "task", "task-2", "task.comment", "Task B was resolved", "comments", 1, dueAt, "read", "normal", dueAt, dueAt)
	mustExecDigest(t, db, `INSERT INTO notifications (id, workspace_id, recipient_id, entity_type, entity_id, event_type, title, latest_event_category, event_count, last_event_at, status, priority, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"notif-future-unread", "ws-1", "user-1", "task", "task-3", "task.comment", "Task C will wait", "comments", 1, futureAt, "unread", "normal", futureAt, futureAt)

	mustExecDigest(t, db, `INSERT INTO notification_events (id, notification_id, event_type, title, category, priority, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		"event-due-unread", "notif-due-unread", "task.comment", "Task A was updated", "comments", "normal", dueAt)
	mustExecDigest(t, db, `INSERT INTO notification_events (id, notification_id, event_type, title, category, priority, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		"event-due-read", "notif-due-read", "task.comment", "Task B was resolved", "comments", "normal", dueAt)
	mustExecDigest(t, db, `INSERT INTO notification_events (id, notification_id, event_type, title, category, priority, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		"event-future-unread", "notif-future-unread", "task.comment", "Task C will wait", "comments", "normal", futureAt)

	mustExecDigest(t, db, `INSERT INTO notification_deliveries (id, notification_event_id, channel, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		"delivery-due-unread", "event-due-unread", "digest", "pending", dueAt, dueAt)
	mustExecDigest(t, db, `INSERT INTO notification_deliveries (id, notification_event_id, channel, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		"delivery-due-read", "event-due-read", "digest", "pending", dueAt, dueAt)
	mustExecDigest(t, db, `INSERT INTO notification_deliveries (id, notification_event_id, channel, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		"delivery-future-unread", "event-future-unread", "digest", "pending", futureAt, now)
}

func assertDeliveryStatus(t *testing.T, db *gorm.DB, deliveryID, expectedStatus string) {
	t.Helper()

	var row struct {
		Status string
	}
	if err := db.Raw(`SELECT status FROM notification_deliveries WHERE id = ?`, deliveryID).Scan(&row).Error; err != nil {
		t.Fatalf("load delivery %s: %v", deliveryID, err)
	}
	if row.Status != expectedStatus {
		t.Fatalf("delivery %s status = %q, want %q", deliveryID, row.Status, expectedStatus)
	}
}

func mustExecDigest(t *testing.T, db *gorm.DB, query string, args ...any) {
	t.Helper()
	if err := db.Exec(query, args...).Error; err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}
