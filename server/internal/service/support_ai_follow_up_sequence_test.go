package service

import (
	"context"
	"github.com/helpin-ai/helpin/server/internal/model"
	"strings"
	"testing"
	"time"
)

func TestSupportFollowUpTwoRemindersThenAssumedClosure(t *testing.T) {
	svc, db, run, e, d := setupFollowUpTest(t)
	mustExec(t, db, `UPDATE support_ai_follow_ups SET sequence_version=2,second_delay_hours=24,close_hours=1`)
	d.ClosureNotice = "We haven't heard back, so we'll close this conversation shortly. Reply anytime to reopen it."
	if _, err := svc.Complete(context.Background(), run, e.ID, d); err != nil {
		t.Fatal(err)
	}
	first, _ := svc.repo.Latest(context.Background(), "ws", "conv")
	if first.CloseAt != nil || first.DueAt.Sub(*first.SentAt) != 24*time.Hour {
		t.Fatalf("wrong first stage: %+v", first)
	}
	var message model.SupportMessage
	db.First(&message, "id = ?", *first.SentMessageID)
	if strings.Contains(message.Content, "close") {
		t.Fatal("first question contained closing notice")
	}
	mustExec(t, db, `UPDATE support_conversations SET last_public_message_id=?`, *first.SentMessageID)
	if err := svc.process(context.Background(), *first, first.DueAt.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	before, _ := svc.repo.Latest(context.Background(), "ws", "conv")
	if before.SecondSentAt != nil {
		t.Fatal("sent second reminder early")
	}
	if err := svc.process(context.Background(), *first, first.DueAt); err != nil {
		t.Fatal(err)
	}
	second, _ := svc.repo.Latest(context.Background(), "ws", "conv")
	if second.SecondSentAt == nil || second.CloseAt == nil || second.CloseAt.Sub(*second.SecondSentAt) != time.Hour {
		t.Fatalf("wrong second stage: %+v", second)
	}
	mustExec(t, db, `UPDATE support_conversations SET last_public_message_id=?`, *second.SecondMessageID)
	if err := svc.process(context.Background(), *second, second.CloseAt.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	var conv model.SupportConversation
	db.First(&conv, "id = 'conv'")
	if conv.Status != "open" {
		t.Fatal("closed before internal wait elapsed")
	}
	if err := svc.process(context.Background(), *second, *second.CloseAt); err != nil {
		t.Fatal(err)
	}
	if err := svc.process(context.Background(), *second, *second.CloseAt); err != nil {
		t.Fatal(err)
	}
	db.First(&conv, "id = 'conv'")
	if conv.Status != "resolved" || derefString(conv.AIResolutionType) != "assumed" {
		t.Fatal("did not resolve as assumed")
	}
	var count int64
	db.Model(&model.SupportMessage{}).Where("id <> 'source'").Count(&count)
	if count != 2 {
		t.Fatalf("sent %d reminders", count)
	}
}

func TestSupportFollowUpHandoffMakesWaitingConversationActionable(t *testing.T) {
	svc, db, run, e, d := setupFollowUpTest(t)
	mustExec(t, db, `UPDATE support_conversations SET status='waiting_on_customer'`)
	d.Action = "handoff"
	if _, err := svc.Complete(context.Background(), run, e.ID, d); err != nil {
		t.Fatal(err)
	}
	var conv model.SupportConversation
	db.First(&conv, "id = 'conv'")
	if conv.Status != "open" || !conv.CustomerAwaitingResponse {
		t.Fatal("handoff did not make conversation actionable")
	}
}

func TestSupportFollowUpCustomerReplyCancelsEitherStage(t *testing.T) {
	for _, second := range []bool{false, true} {
		t.Run(map[bool]string{false: "first", true: "second"}[second], func(t *testing.T) {
			svc, db, run, e, d := setupFollowUpTest(t)
			mustExec(t, db, `UPDATE support_ai_follow_ups SET sequence_version=2,second_delay_hours=24,close_hours=1`)
			d.ClosureNotice = "We'll close this conversation shortly. Reply anytime to reopen it."
			if _, err := svc.Complete(context.Background(), run, e.ID, d); err != nil {
				t.Fatal(err)
			}
			row, _ := svc.repo.Latest(context.Background(), "ws", "conv")
			mustExec(t, db, `UPDATE support_conversations SET last_public_message_id=?`, *row.SentMessageID)
			if second {
				if err := svc.process(context.Background(), *row, row.DueAt); err != nil {
					t.Fatal(err)
				}
				row, _ = svc.repo.Latest(context.Background(), "ws", "conv")
			}
			mustExec(t, db, `UPDATE support_conversations SET last_public_message_id='customer-reply',last_public_sender_type='customer'`)
			if err := svc.process(context.Background(), *row, row.DueAt); err != nil {
				t.Fatal(err)
			}
			row, _ = svc.repo.Latest(context.Background(), "ws", "conv")
			if row.Status != "cancelled" {
				t.Fatalf("status %s", row.Status)
			}
		})
	}
}

func TestSupportFollowUpNewSequenceRejectsCustomerDeadline(t *testing.T) {
	svc, db, run, e, d := setupFollowUpTest(t)
	mustExec(t, db, `UPDATE support_ai_follow_ups SET sequence_version=2,second_delay_hours=24,close_hours=1`)
	if _, err := svc.Complete(context.Background(), run, e.ID, d); err == nil {
		t.Fatal("accepted a customer-visible deadline")
	}
}

func TestSupportFollowUpRejectsDeadlinesInEitherReminder(t *testing.T) {
	for _, tc := range []struct{ question, notice string }{
		{"Did it work? We will close in 1 hour.", "We'll close shortly. Reply anytime."},
		{"Did it work?", "We'll close by Friday. Reply anytime."},
		{"Did it work?", "We'll close at noon. Reply anytime."},
	} {
		if err := validateDeadlineFreeFollowUp(supportFollowUpDecision{Question: tc.question, ClosureNotice: tc.notice}); err == nil {
			t.Fatalf("accepted deadline: %+v", tc)
		}
	}
}

func TestSupportFollowUpInstructionsWriteEmailsOnEmail(t *testing.T) {
	chat := supportFollowUpInstructions("chat", true)
	if chat != supportFollowUpBaseInstructions {
		t.Fatal("chat follow-ups changed")
	}
	email := supportFollowUpInstructions("email", true)
	for _, want := range []string{"by email", "neutral greeting without a name", "a second short email", "Best regards", "Have a great day"} {
		if !strings.Contains(email, want) {
			t.Fatalf("email instructions miss %q", want)
		}
	}
	if legacy := supportFollowUpInstructions("email", false); !strings.Contains(legacy, "no greeting or sign-off") {
		t.Fatal("one-message episodes would repeat the greeting")
	}
}

// The email format the instructions ask for must pass the deadline guards,
// or every email follow-up would fail and hand off instead.
func TestSupportFollowUpEmailFormatPassesGuards(t *testing.T) {
	d := supportFollowUpDecision{
		Action:           "follow_up",
		Reason:           "Waiting for the customer to confirm the export works",
		Question:         "Hi,\n\nYou asked why the Notes column was missing from your CSV export. Did turning it on under Columns bring it back?\n\nIf anything is still missing, just reply to this email.\n\nBest regards,",
		ClosureNotice:    "Hi,\n\nWe haven't heard back from you, so we'll close this conversation shortly. You can reply anytime to reopen it.\n\nBest regards,",
		ObligationsClear: true,
		SourceMessageIDs: []string{"source"},
	}
	if err := validateSupportFollowUpDecision(d); err != nil {
		t.Fatal(err)
	}
	if err := validateDeadlineFreeFollowUp(d); err != nil {
		t.Fatal(err)
	}
}

func TestSupportFollowUpUnconfirmedEmailDoesNotAdvance(t *testing.T) {
	svc, db, run, e, d := setupFollowUpTest(t)
	mustExec(t, db, `UPDATE support_ai_follow_ups SET sequence_version=2,second_delay_hours=24,close_hours=1`)
	d.ClosureNotice = "We'll close this conversation shortly. Reply anytime to reopen it."
	if _, err := svc.Complete(context.Background(), run, e.ID, d); err != nil {
		t.Fatal(err)
	}
	row, _ := svc.repo.Latest(context.Background(), "ws", "conv")
	mustExec(t, db, `UPDATE support_conversations SET channel='email',last_public_message_id=?`, *row.SentMessageID)
	if err := svc.process(context.Background(), *row, row.DueAt); err != nil {
		t.Fatal(err)
	}
	row, _ = svc.repo.Latest(context.Background(), "ws", "conv")
	var conv model.SupportConversation
	db.First(&conv, "id = 'conv'")
	if row.SecondSentAt != nil || row.Status != "cancelled" || conv.Status != "open" || conv.AIEscalatedAt != nil || derefString(conv.AIState) != "pending" {
		t.Fatal("unconfirmed email did not stop safely without escalation")
	}
}

func TestSupportFollowUpTechnicalFailureDoesNotEscalate(t *testing.T) {
	svc, db, _, episode, _ := setupFollowUpTest(t)
	mustExec(t, db, `UPDATE support_ai_follow_ups SET assessment_attempts=3`)
	mustExec(t, db, `INSERT INTO agent_runs(id,workspace_id,target_id,target_type,status) VALUES ('run','ws','conv','support_conversation','completed')`)
	for range 2 {
		if err := svc.process(context.Background(), episode, svc.now()); err != nil {
			t.Fatal(err)
		}
	}
	var conv model.SupportConversation
	if err := db.First(&conv, "id = 'conv'").Error; err != nil {
		t.Fatal(err)
	}
	if derefString(conv.AIState) != "pending" || conv.AIEscalatedAt != nil || derefString(conv.FlowState) != "ai_handling" || derefString(conv.AssignedAgentID) != "agent" || conv.CustomerAwaitingResponse {
		t.Fatalf("technical failure changed routing: %+v", conv)
	}
	row, err := svc.repo.Latest(context.Background(), "ws", "conv")
	if err != nil || row.Status != "failed" {
		t.Fatalf("episode=%+v err=%v", row, err)
	}
	var notes []model.SupportMessage
	if err := db.Where("conversation_id='conv' AND is_internal=true").Find(&notes).Error; err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 || !strings.Contains(notes[0].Content, "follow-up stopped") {
		t.Fatalf("missing single private explanation: %+v", notes)
	}
	var publicCount int64
	db.Model(&model.SupportMessage{}).Where("conversation_id='conv' AND is_internal=false").Count(&publicCount)
	if publicCount != 1 {
		t.Fatalf("sent a customer-facing failure message: %d", publicCount)
	}
}

func TestSupportFollowUpAssessmentRetriesBeforeStopping(t *testing.T) {
	svc, db, _, episode, _ := setupFollowUpTest(t)
	mustExec(t, db, `UPDATE support_ai_follow_ups SET assessment_attempts=1`)
	mustExec(t, db, `INSERT INTO agent_runs(id,workspace_id,target_id,target_type,status) VALUES ('run','ws','conv','support_conversation','completed')`)
	if err := svc.process(context.Background(), episode, svc.now()); err != nil {
		t.Fatal(err)
	}
	row, err := svc.repo.Latest(context.Background(), "ws", "conv")
	if err != nil {
		t.Fatal(err)
	}
	if row.Status != "scheduled" || row.AssessmentAttempts != 2 || row.RunID == episode.RunID || !row.DueAt.Equal(svc.now().Add(5*time.Minute)) {
		t.Fatalf("bad retry: %+v", row)
	}
	var count int64
	db.Model(&model.SupportMessage{}).Where("is_internal=true").Count(&count)
	if count != 0 {
		t.Fatal("created failure note before retry exhausted")
	}
}

func TestSupportFollowUpIntentionalHandoffRecordsVisibleEventOnce(t *testing.T) {
	svc, db, run, episode, decision := setupFollowUpTest(t)
	decision.Action = "handoff"
	decision.Reason = "The customer is still waiting for our team to investigate."
	decision.Overview = &supportNoteOverview{Headline: "Shipment investigation pending", NextStep: "Check with dispatch."}
	for range 2 {
		if _, err := svc.Complete(context.Background(), run, episode.ID, decision); err != nil {
			t.Fatal(err)
		}
	}
	var events []model.SupportMessage
	if err := db.Where("system_event_type='ai_escalated'").Find(&events).Error; err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || !events[0].IsInternal || !strings.Contains(events[0].Content, decision.Reason) {
		t.Fatalf("missing handoff evidence: %+v", events)
	}
	var notes []model.SupportMessage
	if err := db.Where("message_type='note'").Find(&notes).Error; err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 || !notes[0].IsInternal || notes[0].WidgetVisible() || !strings.Contains(notes[0].Content, "Reason\nFollow-up assessment: "+decision.Reason) {
		t.Fatalf("missing private handoff brief: %+v", notes)
	}
	if card := handoffCardOf(t, &notes[0]); card.Reason == "" || card.Overview == nil || *card.Overview != *decision.Overview || !strings.Contains(notes[0].Metadata, `"support_follow_up_id"`) {
		t.Fatalf("follow-up handoff lost its card: %s", notes[0].Metadata)
	}
	if notes[0].CreatedAt.UnixMilli() <= events[0].CreatedAt.UnixMilli() {
		t.Fatal("handoff brief must sort after the escalation event")
	}

}

func TestSupportFollowUpEmailContinuationRequiresDeliveryConfirmation(t *testing.T) {
	svc, db, _, episode, _ := setupFollowUpTest(t)
	mustExec(t, db, `UPDATE support_messages SET via_channel='email',metadata='{"delivery_mode":"email_only"}' WHERE id=?`, episode.SourceMessageID)
	var conv model.SupportConversation
	if err := db.First(&conv, "id = ?", "conv").Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	_, failure, err := supportFollowUpDeliveryTime(context.Background(), db, &conv, episode.SourceMessageID, now)
	if err != nil || failure != "follow_up_delivery_unconfirmed" {
		t.Fatalf("failure=%q err=%v", failure, err)
	}
	past := now.Add(-time.Hour)
	episode.SentMessageID = &episode.SourceMessageID
	episode.SentAt = &past
	episode.CloseAt = &past
	if err := svc.closeIfDue(context.Background(), db, &conv, &episode, now); err != nil {
		t.Fatal(err)
	}
	var saved model.SupportAIFollowUp
	if err := db.First(&saved, "id = ?", episode.ID).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Status != "failed" || saved.Reason != "follow_up_delivery_unconfirmed" {
		t.Fatalf("status=%q reason=%q", saved.Status, saved.Reason)
	}
}
