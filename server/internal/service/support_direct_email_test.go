package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// The same recipient history applies even when AI replies are disabled.
func recordDirectEmailBlock(t *testing.T, db *gorm.DB, workspaceID, address, kind, reason string) {
	t.Helper()
	event := model.SupportDeliveryEvent{
		ID: uuid.NewString(), WorkspaceID: workspaceID, Address: address,
		Kind: kind, Reason: reason, Source: "postmark", OccurredAt: time.Now().UTC(),
	}
	if err := db.Create(&event).Error; err != nil {
		t.Fatal(err)
	}
}

func TestDirectEmailTranscriptChecksActualDestination(t *testing.T) {
	svc, conv, sent := setupSupportTranscriptTest(t)
	db := svc.conversationRepo.DB()
	ctx := context.Background()
	const blocked = "other@recipient.test"
	recordDirectEmailBlock(t, db, conv.WorkspaceID, blocked, "bounce", "hard_bounce")
	_, err := svc.SendSupportConversationTranscript(ctx, conv.WorkspaceID, conv.ID, "Other@Recipient.test", "")
	if !errors.Is(err, ErrEmailRecipientBlocked) || sent.To != "" {
		t.Fatalf("blocked transcript, err=%v sent=%q", err, sent.To)
	}
	// A block in another workspace must not affect the default recipient here.
	recordDirectEmailBlock(t, db, "different-workspace", *conv.CustomerEmail, "inactive", "inactive")
	if _, err := svc.SendSupportConversationTranscript(ctx, conv.WorkspaceID, conv.ID, "", ""); err != nil {
		t.Fatal(err)
	}
	if sent.To != *conv.CustomerEmail {
		t.Fatalf("eligible recipient = %q", sent.To)
	}
}

func TestDirectEmailWidgetBlockPreservesAnonymousSession(t *testing.T) {
	svc, conv, sent := setupSupportTranscriptTest(t)
	ctx := context.Background()
	const visitor = "transcript-visitor"
	fields := map[string]any{"anonymous_id": visitor, "customer_email": nil}
	if err := svc.conversationRepo.UpdateFields(ctx, conv.WorkspaceID, conv.ID, fields); err != nil {
		t.Fatal(err)
	}
	session := &model.SupportWidgetSession{
		WorkspaceID: conv.WorkspaceID, SessionToken: "test-transcript-session",
		AnonymousID: visitor, IsAnonymous: true, ExpiresAt: time.Now().Add(2 * time.Hour),
	}
	if err := svc.sessionRepo.Create(ctx, session); err != nil {
		t.Fatal(err)
	}
	const address = "visitor@recipient.test"
	recordDirectEmailBlock(t, svc.conversationRepo.DB(), conv.WorkspaceID, address, "spam_complaint", "complaint")
	resp, err := svc.SendWidgetConversationTranscript(ctx, session.SessionToken, conv.ID, address)
	if !errors.Is(err, ErrEmailRecipientBlocked) || resp != nil || sent.To != "" {
		t.Fatalf("widget transcript, err=%v sent=%q", err, sent.To)
	}
	current, err := svc.GetWidgetSession(ctx, session.SessionToken)
	if err != nil || !current.IsAnonymous || current.CustomerEmail != nil {
		t.Fatalf("blocked request changed the visitor identity, err=%v", err)
	}
	updated, err := svc.conversationRepo.GetByID(ctx, conv.WorkspaceID, conv.ID, "", model.RoleOwner)
	if err != nil || updated.CustomerEmail != nil {
		t.Fatalf("blocked address was captured on the conversation, err=%v", err)
	}
}

type transcriptDownloadFunc func()

func (f transcriptDownloadFunc) DownloadContent(context.Context, model.SupportAttachmentPayload) ([]byte, error) {
	f()
	return []byte("receipt"), nil
}

func TestDirectEmailTranscriptChecksBeforeAndAfterAttachments(t *testing.T) {
	for _, tc := range []struct {
		name          string
		before        bool
		wantDownloads int
	}{
		{name: "already blocked", before: true},
		{name: "blocked during download", wantDownloads: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, conv, sent := setupSupportTranscriptTest(t)
			address := *conv.CustomerEmail
			block := func() {
				recordDirectEmailBlock(t, svc.conversationRepo.DB(), conv.WorkspaceID, address, "inactive", "inactive")
			}
			if tc.before {
				block()
			}
			downloads := 0
			svc.emailFallbackService.attachmentDownloader = transcriptDownloadFunc(func() {
				downloads++
				block()
			})
			messages := []model.SupportMessage{{
				SenderType: "user", MessageType: "reply", Content: "Receipt",
				Attachments: []model.SupportAttachmentPayload{{
					ID: "receipt", FileName: "receipt.pdf", FileKey: "support/receipt", FileSize: 7, FileType: "application/pdf",
				}},
			}}
			err := svc.sendConversationTranscript(context.Background(), conv.WorkspaceID, conv, address, "", messages)
			if !errors.Is(err, ErrEmailRecipientBlocked) || sent.To != "" || downloads != tc.wantDownloads {
				t.Fatalf("transcript, err=%v sent=%q downloads=%d", err, sent.To, downloads)
			}
		})
	}
}

func TestDirectEmailPortalPreservesRequestWithoutSending(t *testing.T) {
	for _, tc := range []struct {
		name     string
		eligible bool
		sample   bool
	}{
		{name: "plain receipt"},
		{name: "request confirmation", eligible: true},
		{name: "sample receipt", sample: true},
		{name: "sample confirmation", eligible: true, sample: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, db, sender, ws := setupCustomerPortalService(t)
			ctx := context.Background()
			address := "visitor@recipient.test"
			if tc.sample {
				address = "visitor@example.com"
			} else {
				recordDirectEmailBlock(t, db, ws.ID, address, "bounce", "hard_bounce")
			}
			if tc.eligible {
				setPortalContact(t, db, ws.ID, address, portalAccess(model.PortalAccessAllowed))
			}
			key, err := svc.StartAnonymousIntake(ctx, ws, address)
			if err != nil {
				t.Fatal(err)
			}
			if err := svc.CreateAnonymousRequest(ctx, ws, key, "Export", "Please help", nil, nil, PortalRequestFields{}); err != nil {
				t.Fatal(err)
			}
			var conv model.SupportConversation
			if err := db.Where("workspace_id = ? AND channel = 'portal'", ws.ID).First(&conv).Error; err != nil {
				t.Fatal(err)
			}
			var links int64
			if err := db.Model(&model.PortalMagicLink{}).Where("workspace_id = ?", ws.ID).Count(&links).Error; err != nil {
				t.Fatal(err)
			}
			if conv.PortalVisible || len(sender.sent) != 0 || links != 0 {
				t.Fatalf("visible=%t emails=%d links=%d", conv.PortalVisible, len(sender.sent), links)
			}
			if tc.eligible {
				if err := svc.ResendIntakeConfirmation(ctx, ws.ID, conv.ID, ""); !errors.Is(err, ErrPortalLinkNotSent) {
					t.Fatalf("manual confirmation, err=%v", err)
				}
				// Explicit sign-in remains an authentication operation.
				svc.RequestLink(ctx, ws, address)
				if len(sender.sent) != 1 || !strings.Contains(sender.sent[0].text, "token=") {
					t.Fatalf("expected one independent sign-in email, got %d", len(sender.sent))
				}
			}
		})
	}
}

func TestDirectEmailPortalCopyNotificationChecksEachRecipient(t *testing.T) {
	p := setupCompanyPortal(t)
	setCCMode(model.SupportPortalCCAny, p.bobIn)
	sender := p.svc.sender.(*recordingPortalSender)
	before := len(sender.sent)
	recordDirectEmailBlock(t, p.db, p.ws.ID, "alice@acme.test", "spam_complaint", "complaint")
	addresses := []string{"alice@acme.test", "colleague@acme.test"}
	if _, err := p.svc.SetRequestCC(context.Background(), p.bobIn, p.bobRequest.Reference, addresses, nil); err != nil {
		t.Fatal(err)
	}
	var notices int64
	if err := p.db.Model(&model.SupportPortalAuditEvent{}).Where("event_type = ?", model.SupportPortalAuditCCNotified).Count(&notices).Error; err != nil {
		t.Fatal(err)
	}
	if len(sender.sent) != before+1 || sender.sent[before].to != addresses[1] || notices != 1 {
		t.Fatalf("copy emails=%d audit entries=%d", len(sender.sent)-before, notices)
	}
}

func TestDirectEmailOrganizationPauseAndRestore(t *testing.T) {
	svc, conv, sent := setupSupportTranscriptTest(t)
	db := svc.conversationRepo.DB()
	ctx := context.Background()
	org, sibling := uuid.NewString(), uuid.NewString()
	seedWorkspace(t, db, sibling, "Sibling", "sibling", uuid.NewString())
	mustExec(t, db, "UPDATE workspaces SET organization_id=? WHERE id IN (?,?)", org, conv.WorkspaceID, sibling)
	pause := model.SupportEmailHealthChange{
		ID: uuid.NewString(), Scope: "organization:" + org,
		WorkspaceID: sibling, Status: "paused", CreatedAt: time.Now().UTC().Add(-time.Minute),
	}
	if err := db.Create(&pause).Error; err != nil {
		t.Fatal(err)
	}
	_, err := svc.SendSupportConversationTranscript(ctx, conv.WorkspaceID, conv.ID, "", "")
	if !errors.Is(err, ErrEmailSendingPaused) || sent.To != "" {
		t.Fatalf("paused transcript, err=%v sent=%q", err, sent.To)
	}
	reset := time.Now().UTC().Add(-time.Second)
	restore := model.SupportEmailHealthChange{
		ID: uuid.NewString(), Scope: pause.Scope, WorkspaceID: sibling,
		Status: "restored", ResetAt: &reset, CreatedAt: reset,
	}
	if err := db.Create(&restore).Error; err != nil {
		t.Fatal(err)
	}
	before := reset.Add(-time.Minute)
	if err := svc.checkDirectSupportEmail(ctx, conv.WorkspaceID, conv.ID, *conv.CustomerEmail, &before); !errors.Is(err, ErrDeliveryUnavailable) {
		t.Fatalf("pre-pause work after restore, err=%v", err)
	}
	if _, err := svc.SendSupportConversationTranscript(ctx, conv.WorkspaceID, conv.ID, "", ""); err != nil {
		t.Fatal(err)
	}
	if sent.To != *conv.CustomerEmail {
		t.Fatalf("fresh transcript after restore sent to %q", sent.To)
	}
}

func TestDirectEmailLookupFailureWithholdsMail(t *testing.T) {
	svc, db, sender, ws := setupCustomerPortalService(t)
	ctx := context.Background()
	const address = "visitor@recipient.test"
	key, err := svc.StartAnonymousIntake(ctx, ws, address)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate an unavailable policy store without affecting request storage.
	mustExec(t, db, "ALTER TABLE support_delivery_events RENAME TO unavailable_delivery_events")
	if err := svc.CreateAnonymousRequest(ctx, ws, key, "Export", "Please help", nil, nil, PortalRequestFields{}); err != nil {
		t.Fatal(err)
	}
	if len(sender.sent) != 0 {
		t.Fatal("sent a receipt without checking the destination")
	}
	if err := svc.inbox.checkDirectSupportEmail(ctx, ws.ID, uuid.NewString(), address, nil); !errors.Is(err, ErrDeliveryUnavailable) {
		t.Fatalf("policy lookup failed, got %v", err)
	}
}
