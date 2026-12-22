package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
)

func trackSampleConversation(t *testing.T, db *gorm.DB, ws, id string) {
	t.Helper()
	mustExec(t, db, "INSERT INTO sample_data_items(workspace_id, entity_type, entity_id) VALUES(?,?,?)",
		ws, model.SampleEntitySupportConversation, id)
}

func TestSupportSampleTranscriptDestinations(t *testing.T) {
	inbox, c, sent := setupSupportTranscriptTest(t)
	ctx := context.Background()
	send := func(address string) error {
		t.Helper()
		_, err := inbox.SendSupportConversationTranscript(ctx, c.WorkspaceID, c.ID, address, "")
		return err
	}
	samples := []string{" User@ExAmPlE.CoM ", "qa@a.b.example.org", "mail@example.net", "user@team.example"}
	for _, sample := range sampleConversations {
		samples = append(samples, sample.customerEmail)
	}
	for _, address := range samples {
		if err := send(address); !errors.Is(err, ErrEmailRecipientBlocked) || sent.To != "" {
			t.Fatalf("sample %q reached sender or got wrong result: %v, sent=%q", address, err, sent.To)
		}
	}
	for _, address := range []string{"example@recipient.test", "qa@notexample.com", "qa@example.org.customer.test"} {
		if err := send(address); err != nil || sent.To != address {
			t.Fatalf("lookalike %q: %v, sent=%q", address, err, sent.To)
		}
	}
}

func TestSupportSampleThreadRejectsTranscriptOverride(t *testing.T) {
	inbox, c, sent := setupSupportTranscriptTest(t)
	trackSampleConversation(t, inbox.conversationRepo.DB(), c.WorkspaceID, c.ID)
	_, err := inbox.SendSupportConversationTranscript(context.Background(), c.WorkspaceID, c.ID, "real@recipient.test", "")
	if !errors.Is(err, ErrEmailRecipientBlocked) || sent.To != "" {
		t.Fatalf("demo transcript: err=%v sent=%q", err, sent.To)
	}
}

func TestSupportSampleSharedSenderNotice(t *testing.T) {
	env, _ := deliveryModeFixture(t)
	sent := capturePostmark(t, env)
	payload := sharedSenderPayload("sample", "Help", "Question", sharedTestAuthenticated)
	payload.From = "sample@shop.example.net"
	payload.FromFull.Email = payload.From
	result := env.service.sendSharedSenderNotice(context.Background(), sharedTestSender, payload)
	if !strings.Contains(result, "sample address") || len(*sent) != 0 {
		t.Fatalf("sample notice: %s, sent=%d", result, len(*sent))
	}
}

func TestSupportSampleFrozenCopiesRemovedAtDispatch(t *testing.T) {
	env, msg, sent := setupSupportAttachmentEmail(t, "email_only")
	metadata := `{"delivery_mode":"email_only","email_cc":["copy@example.org","ok@recipient.test"],"email_bcc":["private@example.net"]}`
	if err := env.messageRepo.DB().Model(msg).Update("metadata", metadata).Error; err != nil {
		t.Fatal(err)
	}
	sendSupportAttachmentEmail(t, env, msg, sent)
	if sent.Count != 1 || sent.To != "customer@recipient.test" || sent.CC != "ok@recipient.test" || sent.BCC != "" {
		t.Fatalf("legacy copies: to=%q cc=%q bcc=%q", sent.To, sent.CC, sent.BCC)
	}
}

func TestSupportSampleRecoveryKeepsPrivateCopiesPrivate(t *testing.T) {
	t.Setenv("SUPPORT_EMAIL_RECOVERY_SENDS", "on")
	env, c := deliveryModeFixture(t)
	ctx := postmarkRecoveryActor(t, env, c.WorkspaceID, model.RoleMember)
	inbox := env.service.supportInboxService
	actor := "22222222-2222-2222-2222-222222222222"
	msg, err := inbox.CreateConversationMessage(ctx, c.WorkspaceID, c.ID,
		explicitDeliveryRequest(t, "email_only"), "user", &actor, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a message held locally before the sample policy was deployed.
	meta := withSupportMessageMetadataValue(msg.Metadata, "email_delivery_status", "blocked")
	meta = withSupportMessageMetadataValue(meta, "email_delivery_error", ErrEmailSendingPaused.Error())
	meta = withSupportMessageMetadataValue(meta, "email_cc", []string{"copy@example.com"})
	setPrivate := func(address string) UnsentDelivery {
		t.Helper()
		data := withSupportMessageMetadataValue(meta, "email_bcc", []string{address})
		if err := env.messageRepo.UpdateMetadata(ctx, msg.ID, data); err != nil {
			t.Fatal(err)
		}
		view, err := inbox.DeliveryHistory(ctx, c.WorkspaceID, c.ID, false)
		if err != nil {
			t.Fatal(err)
		}
		return view.Unsent[msg.ID]
	}
	attempt := EmailAttemptRequest{Attempt: msg.ID, Key: uuid.NewString()}
	if state := setPrivate("private@recipient.test"); state.CanSend || !slices.Equal(state.Recipients, []string{*c.CustomerEmail}) {
		t.Fatalf("private address exposed or retry allowed: %+v", state)
	}
	if err := inbox.QueueEmailAttempt(ctx, c.WorkspaceID, c.ID, msg.ID, attempt); !errors.Is(err, ErrDeliveryUnavailable) {
		t.Fatalf("real private copy must prevent recovery: %v", err)
	}
	if state := setPrivate("private@example.com"); !state.CanSend || !slices.Equal(state.Recipients, []string{*c.CustomerEmail}) {
		t.Fatalf("incorrect recovery audience: %+v", state)
	}
	if err := inbox.QueueEmailAttempt(ctx, c.WorkspaceID, c.ID, msg.ID, attempt); err != nil {
		t.Fatal(err)
	}
	sent := captureExplicitDeliveryEmails(t, env)
	env.service.now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	env.service.processRecoveryQueue(ctx)
	if len(*sent) != 1 || (*sent)[0].To != *c.CustomerEmail || (*sent)[0].CC != "" || (*sent)[0].BCC != "" {
		t.Fatalf("unexpected recovery audience: %+v", *sent)
	}
}

func TestSupportSampleCopiesDoNotBypassRealBlocks(t *testing.T) {
	env, c := deliveryModeFixture(t)
	db := env.messageRepo.DB()
	const blocked = "blocked@recipient.test"
	recordDirectEmailBlock(t, db, c.WorkspaceID, blocked, "spam_complaint", "complaint")
	req := explicitDeliveryRequest(t, "email_only")
	req.CCEmails = []string{"demo@Example.org", blocked}
	req.BCCEmails = []string{"training@example.net"}
	var conflict *BlockedRecipientsError
	err := checkReplyPolicy(context.Background(), db, c, req)
	if !errors.As(err, &conflict) || !slices.Equal(conflict.Addresses, []string{blocked}) {
		t.Fatalf("expected just the real complaint, got %+v (%v)", conflict, err)
	}
	req.CCEmails = []string{"bad address@example.com"}
	if err := checkReplyPolicy(context.Background(), db, c, req); !errors.Is(err, errInvalidRecipient) {
		t.Fatalf("malformed copy was silently omitted: %v", err)
	}
}

func TestSupportSampleCopiesDoNotConsumeRecipientLimit(t *testing.T) {
	env, c := deliveryModeFixture(t)
	req := explicitDeliveryRequest(t, "email_only")
	for i := 0; i < 50; i++ {
		req.CCEmails = append(req.CCEmails, uuid.NewString()+"@example.com")
	}
	if err := checkReplyPolicy(context.Background(), env.messageRepo.DB(), c, req); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50; i++ {
		req.BCCEmails = append(req.BCCEmails, uuid.NewString()+"@recipient.test")
	}
	if err := checkReplyPolicy(context.Background(), env.messageRepo.DB(), c, req); !errors.Is(err, errTooManyRecipients) {
		t.Fatalf("real copies must count toward the limit, got %v", err)
	}
}

func TestSupportSampleOfflineFallback(t *testing.T) {
	for _, kind := range []string{"optional copy", "primary address", "demo"} {
		t.Run(kind, func(t *testing.T) {
			env, c := deliveryModeFixture(t)
			ctx := context.Background()
			sent := captureExplicitDeliveryEmails(t, env)
			c.EmailCC = model.DocsStringArray{"sample@example.com", "copy@recipient.test"}
			switch kind {
			case "primary address":
				c.CustomerEmail = strPtr("user@team.example.net")
			case "demo":
				trackSampleConversation(t, env.messageRepo.DB(), c.WorkspaceID, c.ID)
			}
			if err := env.convRepo.Update(ctx, c); err != nil {
				t.Fatal(err)
			}
			msg := &model.SupportMessage{
				ID: uuid.NewString(), WorkspaceID: c.WorkspaceID, ConversationID: c.ID,
				SenderType: "ai", MessageType: "reply", Content: "Offline reply",
				CreatedAt: time.Now().Add(-2 * time.Minute),
			}
			if err := env.messageRepo.Create(ctx, msg); err != nil {
				t.Fatal(err)
			}
			if err := env.service.fireEmail(ctx, c.ID, []string{msg.ID}); err != nil {
				t.Fatal(err)
			}
			if kind == "optional copy" {
				if len(*sent) != 1 || (*sent)[0].To != *c.CustomerEmail || (*sent)[0].CC != "copy@recipient.test" {
					t.Fatalf("incorrect fallback audience: %+v", *sent)
				}
			} else if len(*sent) != 0 {
				t.Fatal("sent a fallback from a demo or to a sample primary")
			}
		})
	}
}

func TestSupportSampleCopiesDoNotReachSenderOrDeliveryLog(t *testing.T) {
	env, c := deliveryModeFixture(t)
	ctx := postmarkRecoveryActor(t, env, c.WorkspaceID, model.RoleMember)
	inbox := env.service.supportInboxService
	sent := captureExplicitDeliveryEmails(t, env)
	const sample = "billing@example.com"
	const cc = "copy@recipient.test"
	const bcc = "private@recipient.test"
	c.EmailCC = model.DocsStringArray{sample, cc}
	if err := env.convRepo.Update(ctx, c); err != nil {
		t.Fatal(err)
	}
	view, err := inbox.DeliveryHistory(ctx, c.WorkspaceID, c.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if st := view.Addresses[sample]; st == nil || !st.Skipped || st.Reason != "reserved_domain" ||
		st.CanUnblock || st.BounceCount != 0 || len(st.History) != 0 {
		t.Fatalf("sample copy should be skipped without a bounce: %+v", st)
	}
	req := explicitDeliveryRequest(t, "email_only")
	req.ExpectedAudience = view.Audience
	req.BCCEmails = []string{"private@demo.example.org", bcc}
	msg, err := inbox.CreateConversationMessage(ctx, c.WorkspaceID, c.ID, req, "user", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(msg.Metadata, "example.") {
		t.Fatal("frozen email audience includes a sample copy")
	}
	env.service.now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	if err := env.service.fireEmail(ctx, c.ID, []string{msg.ID}); err != nil {
		t.Fatal(err)
	}
	if len(*sent) != 1 || (*sent)[0].To != *c.CustomerEmail || (*sent)[0].CC != cc || (*sent)[0].BCC != bcc {
		t.Fatalf("unexpected recipient envelope: %+v", *sent)
	}
	logs, err := env.emailLogRepo.ListByConversation(ctx, c.WorkspaceID, c.ID)
	if err != nil || len(logs) != 1 || !slices.Equal(logs[0].CCEmails, []string{cc}) || !slices.Equal(logs[0].BCCEmails, []string{bcc}) {
		t.Fatalf("incorrect accepted audience: %+v, %v", logs, err)
	}
	after, err := inbox.DeliveryHistory(ctx, c.WorkspaceID, c.ID, false)
	if err != nil || after.Audience != view.Audience || after.Addresses[bcc] != nil || after.Addresses[sample].BounceCount != 0 {
		t.Fatalf("default audience changed, Bcc exposed or bounce recorded: %v", err)
	}
}

func TestSupportSampleRequiredRecipientBlocksOnlyEmail(t *testing.T) {
	for _, role := range []string{"primary", "merged"} {
		t.Run(role, func(t *testing.T) {
			env, c := deliveryModeFixture(t)
			ctx := context.Background()
			c.EmailCC = model.DocsStringArray{"copy@recipient.test"}
			if role == "primary" {
				c.CustomerEmail = strPtr("sample@example.org")
			} else {
				c.MergeEmailRecipients = []string{"sample@example.org"}
			}
			for _, mode := range []string{"email_only", "chat_and_email"} {
				err := checkReplyPolicy(ctx, env.messageRepo.DB(), c, explicitDeliveryRequest(t, mode))
				var blocked *BlockedRecipientsError
				if !errors.As(err, &blocked) || !slices.Equal(blocked.Addresses, []string{"sample@example.org"}) {
					t.Fatalf("%s: wrong blocked recipient: %v", mode, err)
				}
			}
			if err := checkReplyPolicy(ctx, env.messageRepo.DB(), c, explicitDeliveryRequest(t, "chat_only")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSupportSamplePrimaryNeverPromotesACopyOnRetry(t *testing.T) {
	t.Setenv("SUPPORT_EMAIL_RECOVERY_SENDS", "on")
	env, c := deliveryModeFixture(t)
	ctx := postmarkRecoveryActor(t, env, c.WorkspaceID, model.RoleMember)
	inbox := env.service.supportInboxService
	c.CustomerEmail = strPtr("demo@example.com")
	c.EmailCC = model.DocsStringArray{"copy@recipient.test"}
	if err := env.convRepo.Update(ctx, c); err != nil {
		t.Fatal(err)
	}
	view, err := inbox.DeliveryHistory(ctx, c.WorkspaceID, c.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if st := view.Addresses[*c.CustomerEmail]; st == nil || !st.Blocked || st.Skipped || st.CanUnblock {
		t.Fatalf("wrong primary delivery status: %+v", st)
	}
	attempt := EmailAttemptRequest{Address: c.EmailCC[0], Attempt: uuid.NewString(), Key: uuid.NewString()}
	if err := inbox.QueueEmailAttempt(ctx, c.WorkspaceID, c.ID, uuid.NewString(), attempt); !errors.Is(err, ErrEmailRecipientBlocked) {
		t.Fatalf("retry should be blocked by the required recipient, got %v", err)
	}
}

func TestSupportSampleConversationCheckedAgainAtDispatch(t *testing.T) {
	for _, kind := range []string{"demo", "merged demo", "lookup failure"} {
		t.Run(kind, func(t *testing.T) {
			env, c := deliveryModeFixture(t)
			ctx := postmarkRecoveryActor(t, env, c.WorkspaceID, model.RoleMember)
			db, inbox := env.messageRepo.DB(), env.service.supportInboxService
			sent := captureExplicitDeliveryEmails(t, env)
			req := explicitDeliveryRequest(t, "email_only")
			msg, err := inbox.CreateConversationMessage(ctx, c.WorkspaceID, c.ID, req, "user", nil, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "demo":
				trackSampleConversation(t, db, c.WorkspaceID, c.ID)
			case "merged demo":
				child := &model.SupportConversation{
					ID: uuid.NewString(), WorkspaceID: c.WorkspaceID, MergedIntoID: &c.ID,
					Subject: "Practice", Status: "open",
				}
				if err := env.convRepo.Create(ctx, child); err != nil {
					t.Fatal(err)
				}
				trackSampleConversation(t, db, c.WorkspaceID, child.ID)
			case "lookup failure":
				mustExec(t, db, "ALTER TABLE sample_data_items RENAME TO unavailable_samples")
			}
			env.service.now = func() time.Time { return time.Now().Add(2 * time.Minute) }
			err = env.service.fireEmail(ctx, c.ID, []string{msg.ID})
			if len(*sent) != 0 {
				t.Fatal("a queued email escaped sample protection")
			}
			if kind == "lookup failure" {
				if err == nil {
					t.Fatal("expected a retryable lookup failure")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			view, err := inbox.DeliveryHistory(ctx, c.WorkspaceID, c.ID, false)
			if err != nil || !view.SampleConversation || len(view.Unsent) != 0 {
				t.Fatalf("expected a sample conversation without recovery, err=%v", err)
			}
			if _, err := inbox.CreateConversationMessage(ctx, c.WorkspaceID, c.ID, req, "user", nil, nil, nil); !errors.Is(err, ErrEmailRecipientBlocked) {
				t.Fatalf("email to a demo conversation: %v", err)
			}
			if _, err := inbox.CreateConversationMessage(ctx, c.WorkspaceID, c.ID, explicitDeliveryRequest(t, "chat_only"), "user", nil, nil, nil); err != nil {
				t.Fatalf("chat in a demo: %v", err)
			}
		})
	}
}
