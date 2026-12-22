//go:build integration

package service

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

// Uses a disposable schema. Never run migrations against the supplied database's application schema.
func TestSupportWaitingPostgresCounters(t *testing.T) {
	dsn := os.Getenv("SUPPORT_WAITING_TEST_DSN")
	if dsn == "" {
		t.Skip("SUPPORT_WAITING_TEST_DSN required")
	}
	base, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	schema := "waiting_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := base.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := base.Exec("DROP SCHEMA " + schema + " CASCADE").Error; err != nil {
			t.Error(err)
		}
		sqlDB, err := base.DB()
		if err == nil {
			if err := sqlDB.Close(); err != nil {
				t.Error(err)
			}
		}
	})
	db, err := gorm.Open(postgres.Open(dsn+" search_path="+schema), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		sqlDB, err := db.DB()
		if err == nil {
			if err := sqlDB.Close(); err != nil {
				t.Error(err)
			}
		}
	})
	exec := func(sql string, args ...any) {
		t.Helper()
		if err := db.Exec(sql, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE workspaces(id uuid PRIMARY KEY); CREATE TABLE users(id uuid PRIMARY KEY); CREATE TABLE support_inbox_views(id uuid PRIMARY KEY, filters jsonb, view_type text)`)
	if err := db.AutoMigrate(&model.SupportConversation{}, &model.SupportMessage{}); err != nil {
		t.Fatal(err)
	}
	migrate := func(name string) {
		t.Helper()
		migration, err := os.ReadFile("../dbmigrate/sql/" + name)
		if err != nil {
			t.Fatal(err)
		}
		exec(string(migration))
	}
	migrate("202609020003_support_inbox_state_foundation.sql")
	migrate("202609020007_support_inbox_core_counters.sql")
	ws, user, conv, legacy, mailbox := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO workspaces VALUES (?)`, ws)
	exec(`INSERT INTO users VALUES (?)`, user)
	for _, row := range []struct{ id, status, sender string }{{conv, "open", "user"}, {legacy, "waiting_on_customer", "user"}} {
		exec(`INSERT INTO support_conversations(id, workspace_id, display_id, subject, status, last_public_sender_type, customer_awaiting_response, needs_human_reply, assigned_user_id, support_state_version)
    VALUES (?, ?, 1, 'Waiting test', ?, ?, FALSE, FALSE, ?, 1)`, row.id, ws, row.status, row.sender, user)
		exec(`INSERT INTO support_conversation_user_states(workspace_id, conversation_id, user_id, manually_unread, relevance_mask) VALUES (?, ?, ?, TRUE, 1)`, ws, row.id, user)
	}
	exec(`INSERT INTO support_inbox_state_rollouts(workspace_id, mode) VALUES (?, 'v2')`, ws)
	check := func(total, unread int, scope *string) {
		t.Helper()
		// Both the production counter read and rollout fallback must agree.
		for _, mode := range []string{"v2", "legacy"} {
			exec(`UPDATE support_inbox_state_rollouts SET mode=? WHERE workspace_id=?`, mode, ws)
			stats, err := repository.NewSupportConversationRepository(db).GetUnreadStats(context.Background(), ws, user, "", model.RoleOwner, scope)
			if err != nil {
				t.Fatal(err)
			}
			if stats.WaitingTotal != total || (mode == "v2" && stats.Waiting != unread) || stats.WaitingNeedsHumanReply != 0 {
				t.Fatalf("%s stats: %+v, want total %d unread %d", mode, stats, total, unread)
			}
		}
	}
	// Existing legacy counters only know about the explicit Waiting status.
	var before int
	if err := db.Raw(`SELECT total_count FROM support_inbox_counter_buckets WHERE bucket_id='waiting' AND audience_type='shared'`).Scan(&before).Error; err != nil {
		t.Fatal(err)
	}
	if before != 1 {
		t.Fatalf("pre-migration total = %d", before)
	}
	historical := uuid.NewString()
	exec(`INSERT INTO support_conversations(id,workspace_id,display_id,subject,status,support_state_version) VALUES (?, ?, 2, 'Historical', 'open', 0)`, historical, ws)
	exec(`INSERT INTO support_messages(id,workspace_id,conversation_id,sender_type,message_type,content,is_internal,created_at) VALUES (?, ?, ?, 'user','reply','Public answer',FALSE,'2026-09-11T09:00:00Z'), (?, ?, ?, 'user','reply','Internal note',TRUE,'2026-09-11T09:01:00Z')`, uuid.NewString(), ws, historical, uuid.NewString(), ws, historical)
	migrate("202609110002_support_waiting_view.sql")
	migrate("202610250005_support_snooze_and_sla.sql")
	migrate("20261217220736491769_support_snoozed_total.sql")
	exec("UPDATE support_conversations SET snoozed_until=now()+interval '1 hour' WHERE id=?", legacy)
	exec("INSERT INTO support_conversation_slas (conversation_id,workspace_id,paused_since,paused_seconds) VALUES (?,?,now(),3600)", conv, ws)
	exec("INSERT INTO support_inbox_views VALUES (?, jsonb_build_object('states','open,waiting_on_customer','nav_filter','inbox'), 'default')", uuid.NewString())
	const migration = "20261218110000000000_support_explicit_waiting.sql"
	migrate(migration)
	check(0, 0, nil)
	var old model.SupportConversation
	if err := db.First(&old, "id = ?", legacy).Error; err != nil || old.Status != "open" || old.SnoozedUntil == nil || old.WaitingSince != nil {
		t.Fatalf("legacy wait: %+v %v", old, err)
	}
	var count int
	if err := db.Raw("SELECT count(*) FROM support_inbox_views WHERE filters->>'states' IS NOT NULL").Scan(&count).Error; err != nil || count != 0 {
		t.Fatalf("stale built-in filters: %d %v", count, err)
	}
	if err := db.Raw("SELECT count(*) FROM support_sla_work JOIN support_conversation_slas USING(conversation_id) WHERE conversation_id=? AND paused_seconds=3600", conv).Scan(&count).Error; err != nil || count != 1 {
		t.Fatalf("missed pause: %d %v", count, err)
	}
	exec("UPDATE support_conversations SET status='waiting_on_customer' WHERE id=?", conv)
	check(1, 1, nil)
	var first, again model.SupportConversation
	if err := db.First(&first, "id = ?", conv).Error; err != nil || first.WaitingSince == nil {
		t.Fatalf("no start: %v", err)
	}
	exec("UPDATE support_conversations SET status='waiting_on_customer', last_public_sender_type='user' WHERE id=?", conv)
	migrate(migration)
	if err := db.First(&again, "id = ?", conv).Error; err != nil || again.WaitingSince == nil || !first.WaitingSince.Equal(*again.WaitingSince) {
		t.Fatalf("follow-up changed wait: %+v %v", again, err)
	}
	exec("UPDATE support_conversations SET status='waiting_on_team',mailbox_id=? WHERE id=?", mailbox, conv)
	check(1, 1, &mailbox)
	shared := ""
	check(0, 0, &shared)
	exec("UPDATE support_conversations SET snoozed_until=now()+interval '1 hour' WHERE id=?", conv)
	check(0, 0, nil)
	exec("UPDATE support_conversations SET snoozed_until=NULL WHERE id=?", conv)
	check(1, 1, nil)
	exec("UPDATE support_conversations SET status='resolved' WHERE id=?", conv)
	check(0, 0, nil)
	var resolved model.SupportConversation
	if err := db.First(&resolved, "id = ?", conv).Error; err != nil || resolved.WaitingSince != nil {
		t.Fatalf("stale wait: %+v %v", resolved, err)
	}
}
