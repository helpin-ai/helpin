package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
)

func setupEmailFollowUp(t *testing.T, provider *lifecycleJev) (*SupportFollowUpService, *gorm.DB, *model.AgentRun, model.SupportAIFollowUp, supportFollowUpDecision) {
	t.Helper()
	svc, db, run, e, decision := setupFollowUpTest(t)
	if provider != nil {
		attachLifecycleJev(t, db, svc.chat, provider)
	} else {
		seedWorkspace(t, db, "ws", "Example", "example", "owner")
	}
	mustExec(t, db, `UPDATE support_widget_installations SET settings=json_set(settings,'$.ai_reply_channels','both')`)
	mustExec(t, db, `UPDATE support_conversations SET customer_email='person@recipient.test'`)
	mustExec(t, db, `UPDATE support_messages SET via_channel='email',metadata='{"delivery_mode":"email_only"}'`)
	mustExec(t, db, `UPDATE support_ai_follow_ups SET sequence_version=2,second_delay_hours=24,close_hours=1`)
	decision.ClosureNotice = "We'll close this conversation shortly. Reply anytime to reopen it."
	recordFollowUpEmail(t, db, e.SourceMessageID, svc.now().Add(-24*time.Hour))
	return svc, db, run, e, decision
}

func recordFollowUpEmail(t *testing.T, db *gorm.DB, messageID string, at time.Time) {
	t.Helper()
	mustExec(t, db, `INSERT INTO support_email_logs(id,workspace_id,conversation_id,direction,message_ids,to_email,status,created_at)
 VALUES (?,'ws','conv','outbound',?,'person@recipient.test','sent',?)`, "log-"+messageID, model.DocsStringArray{"other", messageID}, at)
}

func assertFollowUpStopped(t *testing.T, db *gorm.DB, reason string, public int64) {
	t.Helper()
	var saved model.SupportAIFollowUp
	if err := db.First(&saved).Error; err != nil || saved.Status != "cancelled" || saved.Reason != reason {
		t.Fatalf("status=%s reason=%s err=%v", saved.Status, saved.Reason, err)
	}
	var count int64
	if err := db.Model(&model.SupportMessage{}).Where("NOT is_internal").Count(&count).Error; err != nil || count != public {
		t.Fatalf("public messages=%d want=%d err=%v", count, public, err)
	}
	if conv := readControlConversation(t, db); conv.Status != "open" || conv.AIEscalatedAt != nil {
		t.Fatal("delivery guard closed or escalated the conversation")
	}
}

func TestSupportFollowUpStopsBeforeAssessment(t *testing.T) {
	for _, tc := range []struct{ name, change, reason string }{
		{"blocked before dispatch", `UPDATE support_messages SET metadata='{"email_delivery_status":"blocked"}'`, "follow_up_delivery_failed"},
		{"bounce", `UPDATE support_email_logs SET bounced_at=CURRENT_TIMESTAMP`, "follow_up_delivery_failed"},
		{"failed", `UPDATE support_email_logs SET status='failed'`, "follow_up_delivery_failed"},
		{"primary changed", `UPDATE support_conversations SET customer_email='new@recipient.test'`, "follow_up_delivery_failed"},
		{"complaint", `UPDATE support_email_logs SET status='spam_complaint'`, "follow_up_delivery_failed"},
		{"recipient blocked", `INSERT INTO support_delivery_events(id,workspace_id,address,kind,reason,occurred_at) VALUES ('block','ws','person@recipient.test','bounce','hard_bounce',CURRENT_TIMESTAMP)`, "follow_up_recipient_blocked"},
		{"copy blocked", `UPDATE support_conversations SET email_cc='{"copy@recipient.test"}'; INSERT INTO support_delivery_events(id,workspace_id,address,kind,reason,occurred_at) VALUES ('block','ws','copy@recipient.test','spam_complaint','complaint',CURRENT_TIMESTAMP)`, "follow_up_recipient_blocked"},
		{"unconfirmed primary", `UPDATE support_conversations SET primary_recipient_state='unconfirmed'`, "follow_up_recipient_blocked"},
		{"paused", `INSERT INTO support_email_health_changes(id,scope,workspace_id,status,created_at) VALUES ('pause','workspace:ws','ws','paused',CURRENT_TIMESTAMP)`, "follow_up_email_held"},
		{"restored after scheduling", `INSERT INTO support_email_health_changes(id,scope,workspace_id,status,reset_at,created_at) VALUES ('restore','workspace:ws','ws','active','2026-09-10','2026-09-10')`, "follow_up_email_held"},
		{"customer replied", `UPDATE support_conversations SET last_public_sender_type='customer',last_public_message_id='reply'`, "conversation_changed"},
		{"teammate took over", `UPDATE support_conversations SET human_takeover=true`, "conversation_changed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &lifecycleJev{choice: "no_follow_up", probability: .99}
			svc, db, _, e, _ := setupEmailFollowUp(t, p)
			mustExec(t, db, `UPDATE support_ai_follow_ups SET status='scheduled'`)
			mustExec(t, db, tc.change)
			for range 2 {
				if err := svc.process(context.Background(), e, svc.now()); err != nil {
					t.Fatal(err)
				}
			}
			if p.calls != 0 {
				t.Fatalf("unexpected assessments: %d", p.calls)
			}
			assertFollowUpStopped(t, db, tc.reason, 1)
		})
	}
}

func TestSupportFollowUpWaitsForOriginalAcceptance(t *testing.T) {
	ctx := context.Background()
	p := &lifecycleJev{choice: "no_follow_up", probability: .99}
	svc, db, _, e, _ := setupEmailFollowUp(t, p)
	mustExec(t, db, `UPDATE support_ai_follow_ups SET status='scheduled'`)
	mustExec(t, db, `UPDATE support_email_logs SET message_ids='{"source-other"}'`)
	if err := svc.process(ctx, e, svc.now()); err != nil {
		t.Fatal(err)
	}
	row, err := svc.repo.Latest(ctx, "ws", "conv")
	if err != nil || row.Status != "scheduled" || row.LeaseUntil == nil || !row.LeaseUntil.After(svc.now()) || p.calls != 0 {
		t.Fatalf("missing receipt consumed an assessment: %+v err=%v calls=%d", row, err, p.calls)
	}
	accepted := svc.now().Add(time.Minute)
	mustExec(t, db, `UPDATE support_email_logs SET message_ids='{"source"}',created_at=?`, accepted)
	if err := svc.process(ctx, *row, *row.LeaseUntil); err != nil {
		t.Fatal(err)
	}
	row, err = svc.repo.Latest(ctx, "ws", "conv")
	if err != nil || !row.DueAt.Equal(accepted.Add(24*time.Hour)) || p.calls != 0 {
		t.Fatalf("late receipt did not reset the clock: %+v err=%v", row, err)
	}
	for range 2 {
		if err := svc.process(ctx, *row, row.DueAt); err != nil {
			t.Fatal(err)
		}
	}
	if p.calls != 1 {
		t.Fatalf("assessments after acceptance=%d", p.calls)
	}
}

func TestSupportFollowUpRechecksEmailAfterAssessment(t *testing.T) {
	t.Run("classifier", func(t *testing.T) {
		p := &lifecycleJev{choice: "team_owes_work", probability: .99}
		svc, db, _, e, _ := setupEmailFollowUp(t, p)
		p.during = func() { mustExec(t, db, `UPDATE support_email_logs SET status='bounced'`) }
		if err := svc.process(context.Background(), e, svc.now()); err != nil || p.calls != 1 {
			t.Fatalf("err=%v calls=%d", err, p.calls)
		}
		assertFollowUpStopped(t, db, "follow_up_delivery_failed", 1)
	})
	t.Run("runtime", func(t *testing.T) {
		svc, db, run, e, d := setupEmailFollowUp(t, nil)
		mustExec(t, db, `INSERT INTO support_delivery_events(id,workspace_id,address,kind,reason,occurred_at) VALUES ('block','ws','person@recipient.test','inactive','inactive',CURRENT_TIMESTAMP)`)
		if _, err := svc.Complete(context.Background(), run, e.ID, d); err != nil {
			t.Fatal(err)
		}
		assertFollowUpStopped(t, db, "follow_up_recipient_blocked", 1)
	})
}

func TestSupportFollowUpEmailSequence(t *testing.T) {
	for _, tc := range []string{"accepted", "blocked before final notice", "bounce before closure"} {
		t.Run(tc, func(t *testing.T) {
			svc, db, run, e, d := setupEmailFollowUp(t, nil)
			ctx := context.Background()
			mustExec(t, db, `INSERT INTO support_delivery_events(id,workspace_id,address,kind,reason,occurred_at) VALUES ('block','other','person@recipient.test','inactive','inactive',CURRENT_TIMESTAMP)`)
			for range 2 {
				if status, err := svc.Complete(ctx, run, e.ID, d); err != nil || status != "waiting" {
					t.Fatalf("first reminder=%s err=%v", status, err)
				}
			}
			for stage := 1; stage <= 2; stage++ {
				row, err := svc.repo.Latest(ctx, "ws", "conv")
				if err != nil {
					t.Fatal(err)
				}
				id, at := row.SentMessageID, row.SentAt
				if stage == 2 {
					id, at = row.SecondMessageID, row.SecondSentAt
				}
				if id == nil || at == nil {
					t.Fatalf("missing reminder %d: %+v", stage, row)
				}
				msg, err := svc.chat.messageRepo.GetByID(ctx, *id)
				if err != nil || msg.DeliveryMode() != model.SupportDeliveryEmailOnly || explicitDeliveryMetadata(*msg).Audience == "" || explicitDeliveryMetadata(*msg).To != "person@recipient.test" {
					t.Fatalf("unbound reminder %d: %+v err=%v", stage, msg, err)
				}
				mustExec(t, db, `UPDATE support_conversations SET last_public_message_id=?`, *id)
				recordFollowUpEmail(t, db, *id, *at)
				if stage == 1 && tc == "blocked before final notice" {
					mustExec(t, db, `INSERT INTO support_delivery_events(id,workspace_id,address,kind,reason,occurred_at) VALUES ('current','ws','person@recipient.test','inactive','inactive',CURRENT_TIMESTAMP)`)
				}
				if stage == 2 && tc == "bounce before closure" {
					mustExec(t, db, `UPDATE support_email_logs SET status='bounced' WHERE id='log-source'`)
				}
				if err := svc.process(ctx, *row, row.DueAt); err != nil {
					t.Fatal(err)
				}
				if stage == 1 && tc == "blocked before final notice" {
					assertFollowUpStopped(t, db, "follow_up_recipient_blocked", 2)
					return
				}
				if stage == 2 && tc == "bounce before closure" {
					assertFollowUpStopped(t, db, "follow_up_delivery_failed", 3)
					return
				}
			}
			if readControlConversation(t, db).Status != "resolved" {
				t.Fatal("accepted sequence did not finish")
			}
		})
	}
}

func TestSupportFollowUpPolicyLookupFailureRetriesWithoutAssessment(t *testing.T) {
	p := &lifecycleJev{choice: "no_follow_up", probability: .99}
	svc, db, _, e, _ := setupEmailFollowUp(t, p)
	mustExec(t, db, `UPDATE support_ai_follow_ups SET status='scheduled'`)
	mustExec(t, db, `ALTER TABLE support_delivery_events RENAME TO unavailable_events`)
	if err := svc.process(context.Background(), e, svc.now()); err == nil || p.calls != 0 {
		t.Fatalf("policy lookup failed open: %v calls=%d", err, p.calls)
	}
	mustExec(t, db, `ALTER TABLE unavailable_events RENAME TO support_delivery_events`)
	if err := svc.process(context.Background(), e, svc.now()); err != nil || p.calls != 1 {
		t.Fatalf("lookup recovery: %v calls=%d", err, p.calls)
	}
}

func TestSupportFollowUpWidgetAnswerSurvivesFailedOfflineCopy(t *testing.T) {
	svc, db, run, e, d := setupFollowUpTest(t)
	recordFollowUpEmail(t, db, e.SourceMessageID, svc.now())
	mustExec(t, db, `UPDATE support_email_logs SET status='failed'`)
	mustExec(t, db, `UPDATE support_messages SET metadata='{"email_delivery_status":"blocked"}'`)
	if status, err := svc.Complete(context.Background(), run, e.ID, d); err != nil || status != "waiting" {
		t.Fatalf("optional offline copy suppressed chat: status=%q err=%v", status, err)
	}
}

func TestSupportFollowUpDispatchRechecksQueuedReminder(t *testing.T) {
	for _, tc := range []struct {
		name, change string
		want         int
	}{
		{"current", "", 1},
		{"customer replied", `UPDATE support_conversations SET last_public_message_id='reply',last_public_sender_type='customer'`, 0},
		{"human takeover", `UPDATE support_conversations SET human_takeover=true`, 0},
		{"cancelled", `UPDATE support_ai_follow_ups SET status='cancelled'`, 0},
		{"policy disabled", `UPDATE support_widget_installations SET settings=json_set(settings,'$.ai_follow_up_enabled',json('false'))`, 0},
		{"late bounce", `UPDATE support_email_logs SET status='bounced'`, 0},
		{"address changed", `UPDATE support_conversations SET customer_email='new@recipient.test'`, 0},
		{"new block", `INSERT INTO support_delivery_events(id,workspace_id,address,kind,reason,occurred_at) SELECT 'block',workspace_id,customer_email,'bounce','hard_bounce',CURRENT_TIMESTAMP FROM support_conversations`, 0},
		{"fresh reply in same queue", `UPDATE support_conversations SET last_public_message_id='new',last_public_sender_type='user'`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			env, conv := deliveryModeFixture(t)
			db := env.messageRepo.DB()
			if err := db.AutoMigrate(&model.SupportAIFollowUp{}); err != nil {
				t.Fatal(err)
			}
			sent := captureExplicitDeliveryEmails(t, env)
			now := env.service.now()
			mustExec(t, db, `UPDATE support_widget_installations SET settings=json_set(settings,'$.ai_enabled',json('true'),'$.ai_response_mode','ai_first','$.ai_agent_id','agent','$.ai_reply_channels','both','$.ai_follow_up_enabled',json('true'))`)
			mustExec(t, db, `UPDATE support_conversations SET channel='email',flow_state='ai_handling',ai_state='pending',assigned_agent_id='agent',last_public_message_id='reminder',last_public_sender_type='ai'`)
			source := model.SupportMessage{ID: "answer", WorkspaceID: conv.WorkspaceID, ConversationID: conv.ID, SenderType: "ai", MessageType: "reply", Content: "Original answer", CreatedAt: now.Add(-24 * time.Hour)}
			if err := db.Create(&source).Error; err != nil {
				t.Fatal(err)
			}
			mustExec(t, db, `INSERT INTO support_email_logs(id,workspace_id,conversation_id,direction,message_ids,to_email,status,created_at)
 VALUES ('answer-log',?,?,'outbound','{"answer"}',?,'sent',?)`, conv.WorkspaceID, conv.ID, *conv.CustomerEmail, source.CreatedAt)
			msg := model.SupportMessage{ID: "reminder", WorkspaceID: conv.WorkspaceID, ConversationID: conv.ID, SenderType: "ai", MessageType: "reply", Content: "Old reminder", Metadata: `{"ai_reply_kind":"inactivity_follow_up","support_follow_up_id":"episode"}`, CreatedAt: now}
			if tc.name == "fresh reply in same queue" {
				// A stale widget copy and an ordinary reply share the legacy queue.
				mustExec(t, db, `UPDATE support_conversations SET channel='widget'`)
			} else {
				setSupportFollowUpEmailDelivery(&msg, conv, "email")
			}
			if err := db.Create(&msg).Error; err != nil {
				t.Fatal(err)
			}
			e := model.SupportAIFollowUp{ID: "episode", WorkspaceID: conv.WorkspaceID, ConversationID: conv.ID, SourceMessageID: source.ID, RunID: "run", SentMessageID: &msg.ID, SentAt: &now, Status: "waiting", CreatedAt: now}
			if err := db.Create(&e).Error; err != nil {
				t.Fatal(err)
			}
			if tc.change != "" {
				mustExec(t, db, tc.change)
			}
			ids := []string{msg.ID}
			if tc.name == "fresh reply in same queue" {
				next := model.SupportMessage{ID: "new", WorkspaceID: conv.WorkspaceID, ConversationID: conv.ID, SenderType: "user", MessageType: "reply", Content: "Fresh reply", CreatedAt: now.Add(time.Second)}
				if err := db.Create(&next).Error; err != nil {
					t.Fatal(err)
				}
				ids = append(ids, next.ID)
			}
			for range 2 {
				if err := env.service.fireEmail(ctx, conv.ID, ids); err != nil {
					t.Fatal(err)
				}
			}
			if len(*sent) != tc.want {
				t.Fatalf("Postmark calls=%d want=%d", len(*sent), tc.want)
			}
			if tc.name == "fresh reply in same queue" && (strings.Contains((*sent)[0].TextBody, "Old reminder") || !strings.Contains((*sent)[0].TextBody, "Fresh reply")) {
				t.Fatal("stale reminder affected a new reply")
			}
		})
	}
}
