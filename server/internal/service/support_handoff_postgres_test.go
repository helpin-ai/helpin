//go:build integration

package service

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestSupportHandoffPostgresNeedsHumanReply(t *testing.T) {
	ctx := context.Background()
	db, migrate := setupSupportInboxProjections(t, "SUPPORT_HANDOFF_TEST_DSN")
	migrate("202609150001_support_email_notices.sql")
	migrate("202610250005_support_snooze_and_sla.sql")
	migrate("20261218110000000000_support_explicit_waiting.sql")
	if err := db.AutoMigrate(&model.SupportMailbox{}, &model.SupportWidgetSession{},
		&model.SupportWidgetInstallation{}, &model.AgentHandoff{}); err != nil {
		t.Fatal(err)
	}
	ws, user, other := uuid.NewString(), uuid.NewString(), uuid.NewString()
	mustExec(t, db, "INSERT INTO workspaces VALUES (?)", ws)
	mustExec(t, db, "INSERT INTO users VALUES (?), (?)", user, other)
	mustExec(t, db, "INSERT INTO support_inbox_state_rollouts(workspace_id,mode) VALUES (?, 'v2')", ws)
	mustExec(t, db, `INSERT INTO support_widget_installations
		(workspace_id,widget_key,secret_key,settings,active)
		VALUES (?, 'widget', 'test', '{"ai_enabled":true,"ai_response_mode":"ai_first"}', true)`, ws)
	ai := &SupportAIService{
		conversationRepo: repository.NewSupportConversationRepository(db),
		messageRepo:      repository.NewSupportMessageRepository(db),
		installationRepo: repository.NewSupportInboxInstallationRepository(db),
		handoffRepo:      repository.NewAgentHandoffRepository(db),
	}
	handoff := func() string {
		t.Helper()
		id := uuid.NewString()
		mustExec(t, db, `INSERT INTO support_conversations
			(id,workspace_id,display_id,subject,source,channel,ai_state,flow_state)
			VALUES (?,?,1,'Help','widget','widget','pending','ai_handling')`, id, ws)
		customer := model.SupportMessage{WorkspaceID: ws, ConversationID: id, SenderType: "customer",
			MessageType: "reply", Content: "Please help", CreatedAt: time.Now().Add(-time.Minute)}
		if err := ai.messageRepo.Create(ctx, &customer); err != nil {
			t.Fatal(err)
		}
		if _, err := ai.conversationRepo.MarkPersonalRead(ctx, ws, id, user, customer.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := ai.conversationRepo.MarkPersonalUnread(ctx, ws, id, other); err != nil {
			t.Fatal(err)
		}
		if err := ai.EscalateToHuman(ctx, ws, id, "cannot_answer"); err != nil {
			t.Fatal(err)
		}
		return id
	}
	check := func(id, sender string, needsReply bool, count int) {
		t.Helper()
		for _, viewer := range []struct {
			userID string
			unread int
		}{{user, 0}, {other, 1}} {
			conv, err := ai.conversationRepo.GetByIDForUser(ctx, ws, id, viewer.userID, "", model.RoleOwner)
			if err != nil || conv == nil {
				t.Fatalf("read Inbox conversation: %v", err)
			}
			if derefString(conv.LastMessageSenderType) != sender || conv.UnreadCount != viewer.unread ||
				conv.AwaitingReply != needsReply || conv.CustomerAwaitingResponse != needsReply ||
				conv.NeedsHumanReply != needsReply {
				t.Fatalf("sender %q, unread %d, awaiting %t/%t, needs reply %t, want %q, %d, %t",
					derefString(conv.LastMessageSenderType), conv.UnreadCount, conv.AwaitingReply,
					conv.CustomerAwaitingResponse, conv.NeedsHumanReply, sender, viewer.unread, needsReply)
			}
		}
		stats, err := ai.conversationRepo.GetUnreadStats(ctx, ws, user, "", model.RoleOwner, nil)
		if err != nil {
			t.Fatal(err)
		}
		if stats.InboxNeedsHumanReply != count || stats.Inbox != 0 {
			t.Fatalf("got %+v, want %d needing reply and zero unread", stats, count)
		}
	}

	const migration = "20261219000847420570_support_handoff_needs_reply.sql"
	existing := handoff()
	for range 2 {
		migrate(migration)
		check(existing, "ai", true, 1)
	}
	id := handoff()
	check(id, "ai", true, 2)
	mustExec(t, db, "UPDATE support_conversations SET assigned_user_id=? WHERE id=?", user, id)
	// Localizing the handoff brief rebuilds the projections from message history.
	mustExec(t, db, "UPDATE support_messages SET content='Translated' WHERE conversation_id=? AND message_type='note'", id)
	check(id, "ai", true, 2)
	mustExec(t, db, `INSERT INTO support_messages
		(workspace_id,conversation_id,sender_type,message_type,content,created_at)
		VALUES (?,?,'user','reply','I can help',now()+interval '1 second')`, ws, id)
	check(id, "user", false, 1)
	mustExec(t, db, "UPDATE support_conversations SET status='resolved' WHERE id=?", existing)
	migrate(migration)
	check(existing, "ai", false, 0)
	check(id, "user", false, 0)

	returned := handoff()
	check(returned, "ai", true, 1)
	mustExec(t, db, `UPDATE support_conversations SET ai_state='pending', flow_state='ai_handling',
		human_takeover=false, ai_resumed_at=now() WHERE id=?`, returned)
	check(returned, "ai", false, 0)
}
