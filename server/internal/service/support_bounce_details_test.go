package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/model"
)

func seedBounceMessage(t *testing.T, env *emailFallbackTestEnv, c *model.SupportConversation) string {
	t.Helper()
	msg := &model.SupportMessage{
		ID: uuid.NewString(), WorkspaceID: c.WorkspaceID, ConversationID: c.ID,
		SenderType: "user", SenderUserID: strPtr(uuid.NewString()), MessageType: "reply", Content: "Team reply",
	}
	if err := env.messageRepo.Create(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	return msg.ID
}

func seedBounceAttempt(t *testing.T, env *emailFallbackTestEnv, c *model.SupportConversation,
	messageID, providerID string, at time.Time, bcc ...string,
) {
	t.Helper()
	log := &model.SupportEmailLog{
		ID: uuid.NewString(), WorkspaceID: c.WorkspaceID, ConversationID: c.ID,
		Direction: "outbound", Status: "sent", CreatedAt: at,
		ToEmail: *c.CustomerEmail, BCCEmails: bcc, MessageIDs: model.DocsStringArray{messageID},
		PostmarkMessageID: &providerID,
	}
	if err := env.emailLogRepo.Create(context.Background(), log); err != nil {
		t.Fatal(err)
	}
}

func TestSupportDeliveryBounceDetailsPerAttempt(t *testing.T) {
	env, c := deliveryModeFixture(t)
	ctx := postmarkRecoveryActor(t, env, c.WorkspaceID, model.RoleViewer)
	inbox := env.service.supportInboxService
	messageID := seedBounceMessage(t, env, c)
	now := time.Now().UTC().Truncate(time.Second)
	for i, attempt := range []struct{ id, detail string }{
		{"initial", "452 4.2.2 Mailbox full"},
		{"retry", "421 4.7.0 Temporarily deferred"},
	} {
		at := now.Add(time.Duration(i) * time.Minute)
		seedBounceAttempt(t, env, c, messageID, attempt.id, at)
		p := model.PostmarkBouncePayload{
			RecordType: "Bounce", MessageID: attempt.id, Email: *c.CustomerEmail, MessageStream: "outbound",
			ID: "123", ServerID: "42", Type: "SoftBounce", Description: "Temporary issue",
			Details: attempt.detail, BouncedAt: at.Add(time.Second).Format(time.RFC3339),
		}
		if err := env.service.ProcessBounceEvent(ctx, p, ""); err != nil {
			t.Fatal(err)
		}
	}
	view, err := inbox.DeliveryHistory(ctx, c.WorkspaceID, c.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	activity := view.Messages[messageID]
	if activity == nil || len(activity.History) != 4 {
		t.Fatalf("unexpected activity: %+v", activity)
	}
	for i, want := range []string{"421 4.7.0 Temporarily deferred", "452 4.2.2 Mailbox full"} {
		bounce, sent := activity.History[2*i], activity.History[2*i+1]
		if bounce.Reason != "soft_bounce" || bounce.BounceDetails == nil ||
			bounce.BounceDetails.Type != "SoftBounce" || bounce.BounceDetails.Description != "Temporary issue" ||
			bounce.BounceDetails.Details != want || sent.BounceDetails != nil {
			t.Errorf("attempt %d: bounce=%+v details=%+v sent=%+v", i, bounce, bounce.BounceDetails, sent)
		}
	}
	detail, err := inbox.GetMessageEmailDetail(ctx, c.WorkspaceID, messageID)
	if err != nil || detail == nil || detail.ErrorMessage != "Email bounced" {
		t.Fatalf("ordinary email detail=%+v err=%v", detail, err)
	}
}

func TestSupportDeliveryBounceDetailsRespectRecipientVisibility(t *testing.T) {
	env, c := deliveryModeFixture(t)
	ctx := postmarkRecoveryActor(t, env, c.WorkspaceID, model.RoleMember)
	messageID := seedBounceMessage(t, env, c)
	const hidden = "private+recipient@example.com"
	seedBounceAttempt(t, env, c, messageID, "multi", time.Now(), hidden)
	for _, raw := range []string{
		`{"MessageID":"multi","Email":"private+recipient@example.com","Type":"SoftBounce","Details":"private failure"}`,
		`{"MessageID":"multi","Email":"customer@recipient.test","Type":"HardBounce","Details":"550 5.1.1 rejected\r\n<private+recipient@example.com> https://example.com/secret","Content":"private body","Metadata":{"token":"sensitive"}}`,
	} {
		var payload model.PostmarkBouncePayload
		if err := json.Unmarshal([]byte(raw), &payload); err != nil {
			t.Fatal(err)
		}
		if err := env.service.ProcessBounceEvent(ctx, payload, raw); err != nil {
			t.Fatal(err)
		}
	}
	view, err := env.service.supportInboxService.DeliveryHistory(ctx, c.WorkspaceID, c.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{hidden, "private failure", "private body", "sensitive", "secret", "raw_payload"} {
		if strings.Contains(string(body), forbidden) {
			t.Errorf("response leaked %q", forbidden)
		}
	}
	if strings.Count(string(body), `"bounce_details"`) != 1 || !strings.Contains(string(body), "550 5.1.1 rejected") {
		t.Fatalf("wanted one diagnostic on the visible message only: %s", body)
	}
}

func TestSupportDeliveryBounceDetailsOmitUnverifiedReceipts(t *testing.T) {
	env, c := deliveryModeFixture(t)
	ctx := postmarkRecoveryActor(t, env, c.WorkspaceID, model.RoleMember)
	messageID := seedBounceMessage(t, env, c)
	seedBounceAttempt(t, env, c, messageID, "original", time.Now())
	p := model.PostmarkBouncePayload{
		RecordType: "Bounce", MessageID: "original", Email: *c.CustomerEmail,
		ID: "101", Type: "SoftBounce", Details: "unverified",
	}
	if err := env.service.ProcessBounceEvent(ctx, p, ""); err != nil {
		t.Fatal(err)
	}
	db := env.messageRepo.DB()
	rows, err := env.webhookRepo.ListByConversation(ctx, c.WorkspaceID, c.ID)
	if err != nil || len(rows) != 1 {
		t.Fatalf("receipts=%d err=%v", len(rows), err)
	}
	if err := db.Model(&rows[0]).Update("projection_state", "quarantined").Error; err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*model.SupportEmailWebhookEvent){
		func(r *model.SupportEmailWebhookEvent) { r.WorkspaceID = strPtr(uuid.NewString()) },
		func(r *model.SupportEmailWebhookEvent) { r.ConversationID = strPtr(uuid.NewString()) },
		func(r *model.SupportEmailWebhookEvent) { r.EmailLogID = strPtr(uuid.NewString()) },
		func(r *model.SupportEmailWebhookEvent) { r.PostmarkMessageID = strPtr("other") },
		func(r *model.SupportEmailWebhookEvent) { r.EventType = "inbound" },
		func(r *model.SupportEmailWebhookEvent) { r.Provider = "other" },
		func(r *model.SupportEmailWebhookEvent) {
			r.RawPayload = strings.Replace(r.RawPayload, "Bounce", "Inbound", 1)
		},
		func(r *model.SupportEmailWebhookEvent) { r.RawPayload = "malformed" },
		func(r *model.SupportEmailWebhookEvent) { r.RawPayload = strings.ReplaceAll(r.RawPayload, "101", "102") },
		func(r *model.SupportEmailWebhookEvent) {
			r.RawPayload = strings.ReplaceAll(r.RawPayload, *c.CustomerEmail, "other@example.com")
		},
	} {
		row := rows[0]
		row.ID, row.ProjectionState = uuid.NewString(), "done"
		change(&row)
		if err := env.webhookRepo.Create(ctx, &row); err != nil {
			t.Fatal(err)
		}
	}
	view, err := env.service.supportInboxService.DeliveryHistory(ctx, c.WorkspaceID, c.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	activity := view.Messages[messageID]
	if activity == nil || len(activity.History) != 2 || len(activity.Recipients) != 1 || activity.Recipients[0].Status != "bounced" {
		t.Fatalf("missing generic delivery history: %+v", activity)
	}
	for _, item := range activity.History {
		if item.BounceDetails != nil {
			t.Errorf("unverified detail %+v", item.BounceDetails)
		}
	}
}

func TestSupportDeliveryBounceDetailsLookupFailureKeepsHistory(t *testing.T) {
	env, c := deliveryModeFixture(t)
	ctx := postmarkRecoveryActor(t, env, c.WorkspaceID, model.RoleViewer)
	messageID := seedBounceMessage(t, env, c)
	seedBounceAttempt(t, env, c, messageID, "original", time.Now())
	p := model.PostmarkBouncePayload{
		MessageID: "original", Email: *c.CustomerEmail, Type: "SoftBounce", Details: "421 Deferred",
	}
	if err := env.service.ProcessBounceEvent(ctx, p, ""); err != nil {
		t.Fatal(err)
	}
	if err := env.messageRepo.DB().Migrator().DropTable(&model.SupportEmailWebhookEvent{}); err != nil {
		t.Fatal(err)
	}
	view, err := env.service.supportInboxService.DeliveryHistory(ctx, c.WorkspaceID, c.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	activity := view.Messages[messageID]
	if activity == nil || len(activity.History) != 2 {
		t.Fatalf("missing delivery history: %+v", activity)
	}
	if item := activity.History[0]; item.Reason != "soft_bounce" || item.BounceDetails != nil {
		t.Errorf("expected a generic bounce: %+v", item)
	}
}

func TestBounceTextBoundsUntrustedResponse(t *testing.T) {
	got := bounceText("421\r\n"+strings.Repeat("迟", 1100), 1024)
	if !utf8.ValidString(got) || utf8.RuneCountInString(got) != 1024 || !strings.HasPrefix(got, "421 迟") {
		t.Fatalf("unexpected bounded text %q", got)
	}
}
