package service

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestSupportEmailAttachmentRenewalOnlyMailsOriginalTo(t *testing.T) {
	ctx := context.Background()
	env, msg, sent := setupSupportAttachmentEmail(t, "email_only")
	files := env.service.attachmentService
	inbox := env.service.supportInboxService
	db := env.convRepo.DB()
	now := time.Now().UTC().Truncate(time.Second)
	files.emailLinks.now = func() time.Time { return now }
	metadata := `{"delivery_mode":"email_only","email_cc":["copy@recipient.test"],"email_bcc":["private@recipient.test"]}`
	if err := db.Model(msg).Update("metadata", metadata).Error; err != nil {
		t.Fatal(err)
	}
	old := sendSupportAttachmentEmail(t, env, msg, sent)
	if sent.CC != "copy@recipient.test" || sent.BCC != "private@recipient.test" {
		t.Fatal("original reply did not include both copied recipients")
	}
	if err := inbox.RequestEmailAttachmentLink(ctx, old); !errors.Is(err, ErrSupportAttachmentNotFound) || sent.Count != 1 {
		t.Fatal("only expired links may be renewed")
	}
	now = now.Add(42 * 24 * time.Hour)
	if err := inbox.RequestEmailAttachmentLink(ctx, old); err != nil {
		t.Fatal(err)
	}
	if sent.Count != 2 || sent.To != "customer@recipient.test" || sent.CC != "" || sent.BCC != "" ||
		len(sent.Attachments) != 0 || sent.ReplyTo == "" {
		t.Fatal("renewal must go only to the original primary customer")
	}
	_, tail, ok := strings.Cut(sent.TextBody, testEmailDownloadPrefix)
	fresh, _, _ := strings.Cut(tail, "\n")
	if !ok || fresh == "" || fresh == old || !strings.Contains(sent.HtmlBody, `href="`+testEmailDownloadPrefix+fresh+`"`) {
		t.Fatal("expected a fresh link in both email formats")
	}
	for _, body := range []string{sent.TextBody, sent.HtmlBody} {
		if !strings.Contains(body, formatSupportTranscriptTimestamp(now.Add(30*24*time.Hour))) ||
			strings.Contains(body, msg.Content) || strings.Contains(body, "report.pdf") || strings.Contains(body, "X-Amz-") {
			t.Error("expected a dated link without the reply, storage credentials or other files")
		}
	}
	logs, err := env.emailLogRepo.ListByConversation(ctx, msg.WorkspaceID, msg.ConversationID)
	if err != nil || len(logs) != 2 || len(logs[1].MessageIDs) != 0 || logs[1].ToEmail != sent.To ||
		logs[1].PostmarkMessageID == nil || logs[1].HTMLBody != "" || logs[1].StrippedText != "" {
		t.Fatal("expected a separate delivery receipt without the download credential")
	}
	if target, err := files.ResolveEmailDownload(ctx, old); target != "" || !errors.Is(err, ErrSupportEmailLinkExpired) {
		t.Fatal("old link should stay expired")
	}
	now = now.Add(30*24*time.Hour - time.Minute)
	if target, err := files.ResolveEmailDownload(ctx, fresh); err != nil || !strings.Contains(target, "/private/demo.mp4?") ||
		!strings.Contains(target, "X-Amz-Expires=60") {
		t.Fatal("replacement link must open only the original object for 30 more days")
	}
	now = now.Add(time.Minute)
	if target, err := files.ResolveEmailDownload(ctx, fresh); target != "" || !errors.Is(err, ErrSupportEmailLinkExpired) {
		t.Fatal("renewed link should expire after 30 days")
	}
	env.redisServer.FastForward(SupportEmailLinkCooldown)
	if err := inbox.RequestEmailAttachmentLink(ctx, fresh); err != nil || sent.Count != 3 || sent.To != "customer@recipient.test" {
		t.Fatalf("second renewal should retain the same destination: %v", err)
	}
	if err := inbox.RequestEmailAttachmentLink(ctx, old); !errors.Is(err, ErrSupportEmailLinkLimited) || sent.Count != 3 {
		t.Fatal("changing the expired token must not bypass the cooldown")
	}
}

func TestSupportEmailAttachmentRenewalRechecksAvailability(t *testing.T) {
	ctx := context.Background()
	for _, test := range []struct{ name, change string }{
		{"missing original email", "DELETE FROM support_email_logs"},
		{"unrelated delivery", "UPDATE support_email_logs SET id = 'different-log'"},
		{"unrelated reply", "UPDATE support_email_logs SET message_ids = '{other}'"},
		{"changed customer", "UPDATE support_conversations SET customer_email = 'other@recipient.test'"},
		{"changed log", "UPDATE support_email_logs SET to_email = 'other@recipient.test'"},
		{"anonymized", "UPDATE support_conversations SET anonymized_at = CURRENT_TIMESTAMP"},
		{"merged", "UPDATE support_conversations SET merge_revision = 1"},
		{"unconfirmed", "UPDATE support_conversations SET primary_recipient_state = 'unconfirmed'"},
		{"unsubscribed", "UPDATE support_conversations SET email_unsubscribed = true"},
		{"spam", "UPDATE support_conversations SET status = 'spam'"},
		{"bounced", "UPDATE support_email_logs SET status = 'bounced'"},
		{"removed message", "UPDATE support_messages SET deleted_at = CURRENT_TIMESTAMP"},
		{"private message", "UPDATE support_messages SET is_internal = true"},
		{"different file", "UPDATE support_attachments SET storage_key = 'private/report.pdf'"},
		{"removed file", "DELETE FROM support_attachments WHERE id = 'video'"},
	} {
		t.Run(test.name, func(t *testing.T) {
			env, msg, sent := setupSupportAttachmentEmail(t, "email_only")
			token := sendSupportAttachmentEmail(t, env, msg, sent)
			files := env.service.attachmentService
			files.emailLinks.now = func() time.Time { return time.Now().Add(31 * 24 * time.Hour) }
			if _, err := files.ResolveEmailDownload(ctx, token); !errors.Is(err, ErrSupportEmailLinkExpired) {
				t.Fatal("expected valid renewal form before change")
			}
			result := env.convRepo.DB().Exec(test.change)
			if result.Error != nil || result.RowsAffected == 0 {
				t.Fatalf("failed to apply change: %v", result.Error)
			}
			if err := env.service.supportInboxService.RequestEmailAttachmentLink(ctx, token); !errors.Is(err, ErrSupportAttachmentNotFound) || sent.Count != 1 {
				t.Fatalf("renewal should be revoked, got %v and %d emails", err, sent.Count)
			}
			if _, err := files.ResolveEmailDownload(ctx, token); !errors.Is(err, ErrSupportAttachmentNotFound) {
				t.Fatalf("unavailable link must not offer a new one: %v", err)
			}
		})
	}
}

func TestSupportEmailAttachmentRemovedFromStorage(t *testing.T) {
	ctx := context.Background()
	env, msg, sent := setupSupportAttachmentEmail(t, "email_only")
	token := sendSupportAttachmentEmail(t, env, msg, sent)
	files := env.service.attachmentService
	if err := files.s3Client.DeleteObject(ctx, "private/demo.mp4"); err != nil {
		t.Fatal(err)
	}
	for _, age := range []time.Duration{time.Hour, 31 * 24 * time.Hour} {
		files.emailLinks.now = func() time.Time { return time.Now().Add(age) }
		if target, err := files.ResolveEmailDownload(ctx, token); !errors.Is(err, ErrSupportAttachmentNotFound) || target != "" {
			t.Fatalf("missing object should show the unavailable page at age %v: %v", age, err)
		}
	}
	if err := env.service.supportInboxService.RequestEmailAttachmentLink(ctx, token); !errors.Is(err, ErrSupportAttachmentNotFound) || sent.Count != 1 {
		t.Fatal("no renewal allowed for a missing object")
	}
}

func TestSupportEmailAttachmentRenewalRequiresExactLegacyLink(t *testing.T) {
	ctx := context.Background()
	env, msg, sent := setupSupportAttachmentEmail(t, "email_only")
	original := sendSupportAttachmentEmail(t, env, msg, sent)
	files := env.service.attachmentService
	grant, err := files.emailGrant(original)
	if err != nil {
		t.Fatal(err)
	}
	grant.DeliveryID = ""
	legacyURL, _, err := files.emailLinks.seal(*grant)
	if err != nil {
		t.Fatal(err)
	}
	token := strings.TrimPrefix(legacyURL, testEmailDownloadPrefix)
	files.emailLinks.now = func() time.Time { return time.Now().Add(31 * 24 * time.Hour) }
	inbox := env.service.supportInboxService
	if err := inbox.RequestEmailAttachmentLink(ctx, token); !errors.Is(err, ErrSupportAttachmentNotFound) || sent.Count != 1 {
		t.Fatal("a different token for the same message cannot supply a recipient")
	}
	text := strings.ReplaceAll(sent.TextBody, original, token)
	if err := env.convRepo.DB().Exec("UPDATE support_email_logs SET stripped_text = ?", text).Error; err != nil {
		t.Fatal(err)
	}
	if err := inbox.RequestEmailAttachmentLink(ctx, token); err != nil || sent.Count != 2 {
		t.Fatalf("exact managed link should remain renewable: %v", err)
	}
}

func TestSupportEmailAttachmentRenewalHonorsSuppression(t *testing.T) {
	env, msg, sent := setupSupportAttachmentEmail(t, "email_only")
	token := sendSupportAttachmentEmail(t, env, msg, sent)
	env.service.attachmentService.emailLinks.now = func() time.Time { return time.Now().Add(31 * 24 * time.Hour) }
	if err := env.convRepo.DB().Create(&model.SupportDeliveryEvent{
		ID: "block", WorkspaceID: msg.WorkspaceID, Address: sent.To, Kind: "bounce", Reason: "hard_bounce", OccurredAt: time.Now(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := env.service.supportInboxService.RequestEmailAttachmentLink(context.Background(), token); !errors.Is(err, ErrSupportAttachmentNotFound) || sent.Count != 1 {
		t.Fatalf("blocked recipients must not receive renewal mail: %v", err)
	}
}

func TestSupportEmailAttachmentRenewalRequiresProviderAcceptance(t *testing.T) {
	env, msg, sent := setupSupportAttachmentEmail(t, "email_only")
	token := sendSupportAttachmentEmail(t, env, msg, sent)
	env.service.attachmentService.emailLinks.now = func() time.Time { return time.Now().Add(31 * 24 * time.Hour) }
	env.service.emailClient.SetHTTPClient(&http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("unavailable")
	})})
	ctx := context.Background()
	if err := env.service.supportInboxService.RequestEmailAttachmentLink(ctx, token); err == nil {
		t.Fatal("unconfirmed delivery reported success")
	}
	logs, err := env.emailLogRepo.ListByConversation(ctx, msg.WorkspaceID, msg.ConversationID)
	if err != nil || len(logs) != 1 {
		t.Fatal("provider failure must not create an accepted receipt")
	}
}

func TestSupportEmailAttachmentRenewalStopsWithoutRateLimit(t *testing.T) {
	env, msg, sent := setupSupportAttachmentEmail(t, "email_only")
	token := sendSupportAttachmentEmail(t, env, msg, sent)
	env.service.attachmentService.emailLinks.now = func() time.Time { return time.Now().Add(31 * 24 * time.Hour) }
	if err := env.redis.Close(); err != nil {
		t.Fatal(err)
	}
	if err := env.service.supportInboxService.RequestEmailAttachmentLink(context.Background(), token); err == nil || sent.Count != 1 {
		t.Fatal("renewal must stop when the rate limit cannot be enforced")
	}
}
