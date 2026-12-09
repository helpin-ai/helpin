package service

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestReturnedReplyIsStaffDeliveryInformation(t *testing.T) {
	ctx := context.Background()
	env := setupEmailFallbackInboundTestEnv(t, model.DefaultSupportInboxSettings())
	workspace := "11111111-1111-1111-1111-111111111111"
	conv := model.SupportConversation{ID: uuid.NewString(), WorkspaceID: workspace, Subject: "Existing conversation", Status: "resolved", CustomerEmail: strPtr("buyer@example.test")}
	if err := env.convRepo.Create(ctx, &conv); err != nil {
		t.Fatal(err)
	}
	message := model.SupportMessage{ID: uuid.NewString(), WorkspaceID: workspace, ConversationID: conv.ID, MessageType: "reply", SenderType: "user", Content: "Team reply"}
	if err := env.messageRepo.Create(ctx, &message); err != nil {
		t.Fatal(err)
	}
	logID := uuid.NewString()
	rfc := "<helpin-" + logID + "@reply.example.test>"
	sent := model.SupportEmailLog{ID: logID, WorkspaceID: workspace, ConversationID: conv.ID, Direction: "outbound", Status: "sent", RFCMessageID: rfc, FromEmail: "team@example.test", ToEmail: *conv.CustomerEmail, CCEmails: model.DocsStringArray{"other@example.test"}, MessageIDs: model.DocsStringArray{message.ID}}
	if err := env.emailLogRepo.Create(ctx, &sent); err != nil {
		t.Fatal(err)
	}
	route := model.SupportEmailRoute{ID: uuid.NewString(), WorkspaceID: workspace, Active: true, InboundAddress: "inbox@route.example.test", RouteKey: "receipt-test"}
	if err := env.routeRepo.Create(ctx, &route); err != nil {
		t.Fatal(err)
	}
	p := model.PostmarkInboundPayload{From: sent.FromEmail, To: sent.ToEmail, Cc: "other@example.test", OriginalRecipient: route.InboundAddress, MessageID: "provider-copy", TextBody: "Copy body", Headers: []model.PostmarkHeader{{Name: "Message-ID", Value: rfc}}}
	if matched, err := env.service.captureReturnedEmail(ctx, uuid.NewString(), nil, p, "{}"); err != nil || matched {
		t.Fatalf("other workspace: matched=%v, error=%v", matched, err)
	}
	otherSender := p
	otherSender.From = "buyer@example.test"
	if matched, err := env.service.captureReturnedEmail(ctx, workspace, nil, otherSender, "{}"); err != nil || matched {
		t.Fatalf("different sender: matched=%v, error=%v", matched, err)
	}
	for i := 0; i < 2; i++ {
		if err := env.service.ProcessInboundEmail(ctx, p, ""); err != nil {
			t.Fatal(err)
		}
	}
	svc := env.service.supportInboxService
	log, err := env.emailLogRepo.GetByPostmarkMessageID(ctx, p.MessageID)
	if err != nil || log == nil {
		t.Fatalf("returned log: %+v, error=%v", log, err)
	}
	var owned int64
	if err := env.convRepo.DB().Model(&model.SupportEmailWebhookEvent{}).Where("postmark_message_id = ? AND email_log_id = ? AND conversation_id = ?", p.MessageID, log.ID, conv.ID).Count(&owned).Error; err != nil || owned != 2 {
		t.Fatalf("owned receipts: %d, error=%v", owned, err)
	}
	page, err := svc.ListConversationMessagePage(ctx, workspace, conv.ID, true, 20, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Data) != 1 || page.Data[0].ID != message.ID || page.Data[0].Content != "Team reply" || page.Data[0].EmailDeliveryStatus != "sent" || len(page.Data[0].ReturnedEmails) != 1 {
		t.Fatalf("staff messages: %+v", page.Data)
	}
	if copy := page.Data[0].ReturnedEmails[0]; copy.Recipient != route.InboundAddress || copy.MessageID != rfc {
		t.Fatalf("receipt: %+v", copy)
	}
	public, err := svc.ListConversationMessages(ctx, workspace, conv.ID, false)
	if err != nil || len(public) != 1 || len(public[0].ReturnedEmails) != 0 {
		t.Fatalf("public messages: %+v, error=%v", public, err)
	}
	updated, err := svc.GetConversation(ctx, workspace, conv.ID)
	if err != nil || updated.Status != "resolved" {
		t.Fatalf("returned copy reopened conversation: %+v, error=%v", updated, err)
	}

	// The customer writes back with the sent ID only in In-Reply-To.
	p.From, p.To, p.Cc, p.MessageID, p.TextBody = *conv.CustomerEmail, route.InboundAddress, "", "provider-customer", "A real follow-up"
	p.Headers = []model.PostmarkHeader{{Name: "Message-ID", Value: "<new@example.test>"}, {Name: "In-Reply-To", Value: rfc}}
	if err := env.service.ProcessInboundEmail(ctx, p, ""); err != nil {
		t.Fatal(err)
	}
	actual, err := env.messageRepo.ListByConversation(ctx, workspace, conv.ID, false)
	if err != nil || len(actual) != 2 || actual[1].SenderType != "customer" || actual[1].Content != "A real follow-up" {
		t.Fatalf("customer follow-up: %+v, error=%v", actual, err)
	}
}

func TestInboxAliasOnCustomerEmailWithBlindForwarding(t *testing.T) {
	ctx := context.Background()
	env := setupEmailFallbackInboundTestEnv(t, model.DefaultSupportInboxSettings())
	workspace := "11111111-1111-1111-1111-111111111111"
	route := &model.SupportEmailRoute{ID: uuid.NewString(), WorkspaceID: workspace, RouteKey: "blind-forwarding", InboundAddress: "inbox@route.example.test", Active: true, ProviderType: "forwarding"}
	if err := env.routeRepo.Create(ctx, route); err != nil {
		t.Fatal(err)
	}
	svc := env.service.supportInboxService
	if _, err := svc.SaveInboxAlias(ctx, workspace, "", model.InboxAliasRequest{Email: "hello@business.example"}); err != nil {
		t.Fatal(err)
	}
	p := model.PostmarkInboundPayload{From: "buyer@example.test", To: "Hello <hello@business.example>", Cc: "partner@business.example",
		Bcc: route.InboundAddress, OriginalRecipient: route.InboundAddress, Subject: "Payment question", MessageID: "blind-test", TextBody: "I have a question.",
		Headers: []model.PostmarkHeader{{Name: "Message-ID", Value: "<customer-new@example.test>"}, {Name: "In-Reply-To", Value: "<campaign@business.example>"}}}
	if err := env.service.ProcessInboundEmail(ctx, p, ""); err != nil {
		t.Fatal(err)
	}
	log, err := env.emailLogRepo.GetByPostmarkMessageID(ctx, p.MessageID)
	if err != nil || log == nil || log.Direction != "inbound" {
		t.Fatalf("inbound: %+v, error=%v", log, err)
	}
	conv, err := svc.GetConversation(ctx, workspace, log.ConversationID)
	if err != nil || derefString(conv.CustomerEmail) != p.From || !slices.Equal(conv.EmailCC, []string{p.Cc}) {
		t.Fatalf("reply recipients: %+v, error=%v", conv, err)
	}
}

func TestInboxAliasFiltersStaleRecipientsAtDelivery(t *testing.T) {
	env, conv := deliveryModeFixture(t)
	ctx := context.Background()
	svc := env.service.supportInboxService
	now := time.Now().UTC()
	env.service.now = func() time.Time { return now }
	req := explicitDeliveryRequest(t, "email_only")
	req.CCEmails = []string{"team@example.test", "buyer@example.test"}
	req.BCCEmails = []string{"private-team@example.test", "external@example.test"}
	message, err := svc.CreateConversationMessage(ctx, conv.WorkspaceID, conv.ID, req, "user", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, email := range []string{"TEAM@example.test", "private-team@example.test"} {
		if _, err := svc.SaveInboxAlias(ctx, conv.WorkspaceID, "", model.InboxAliasRequest{Email: email}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.SaveInboxAlias(ctx, conv.WorkspaceID, "", model.InboxAliasRequest{Email: "team@example.test"}); !errors.Is(err, ErrInboxAliasExists) {
		t.Fatalf("duplicate: %v", err)
	}
	if _, err := svc.SaveInboxAlias(ctx, conv.WorkspaceID, "", model.InboxAliasRequest{Email: "invalid"}); !errors.Is(err, ErrInboxAliasInvalid) {
		t.Fatalf("invalid address: %v", err)
	}
	sent := captureExplicitDeliveryEmails(t, env)
	now = now.Add(time.Minute)
	if err := env.service.fireEmail(ctx, conv.ID, []string{message.ID}); err != nil {
		t.Fatal(err)
	}
	if len(*sent) != 1 || (*sent)[0].To != *conv.CustomerEmail || (*sent)[0].CC != "buyer@example.test" || (*sent)[0].BCC != "external@example.test" {
		t.Fatalf("delivery: %+v", *sent)
	}

	if err := env.convRepo.UpdateFields(ctx, conv.WorkspaceID, conv.ID, map[string]any{"email_cc": model.DocsStringArray{"team@example.test", "buyer@example.test", "later@example.test"}}); err != nil {
		t.Fatal(err)
	}
	visible, err := svc.GetConversation(ctx, conv.WorkspaceID, conv.ID)
	if err != nil || !slices.Equal(visible.EmailCC, []string{"buyer@example.test", "later@example.test"}) {
		t.Fatalf("composer: %+v, error=%v", visible, err)
	}
	updated, err := svc.UpdateConversationEmailRecipients(ctx, conv.WorkspaceID, conv.ID, model.UpdateConversationEmailRecipientsRequest{RemoveCCEmail: strPtr("buyer@example.test")}, "")
	if err != nil || !slices.Contains(updated.EmailCC, "later@example.test") || slices.Contains(updated.EmailCC, "buyer@example.test") {
		t.Fatalf("remove one CC: %+v, error=%v", updated, err)
	}
	if !slices.Contains(updated.EmailThreadParticipants, "buyer@example.test") {
		t.Fatal("removed recipient can be reintroduced by old thread headers")
	}
	aliases, err := svc.ListInboxAliases(ctx, conv.WorkspaceID)
	if err != nil || len(aliases) != 2 {
		t.Fatalf("aliases: %+v, error=%v", aliases, err)
	}
	if _, err := svc.SaveInboxAlias(ctx, conv.WorkspaceID, aliases[1].ID, model.InboxAliasRequest{Email: aliases[0].Email}); !errors.Is(err, ErrInboxAliasExists) {
		t.Fatalf("editing to duplicate: %v", err)
	}
	if _, err := svc.SaveInboxAlias(ctx, uuid.NewString(), aliases[0].ID, model.InboxAliasRequest{Email: "new@example.test"}); err == nil {
		t.Fatal("edited alias in another workspace")
	}
	if _, err := svc.SaveInboxAlias(ctx, conv.WorkspaceID, aliases[0].ID, model.InboxAliasRequest{Email: "updated@example.test"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteInboxAlias(ctx, uuid.NewString(), aliases[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteInboxAlias(ctx, conv.WorkspaceID, aliases[1].ID); err != nil {
		t.Fatal(err)
	}
	remaining, err := svc.ListInboxAliases(ctx, conv.WorkspaceID)
	if err != nil || len(remaining) != 1 || remaining[0].ID != aliases[0].ID || remaining[0].Email != "updated@example.test" {
		t.Fatalf("remaining aliases: %+v, error=%v", remaining, err)
	}
}
