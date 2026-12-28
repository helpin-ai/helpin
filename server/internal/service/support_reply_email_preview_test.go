package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

const (
	_replyPreviewWorkspace = "11111111-1111-1111-1111-111111111111"
	_replyPreviewOwner     = "22222222-2222-2222-2222-222222222222"
	_replyPreviewConv      = "77777777-7777-7777-7777-777777777777"
)

type replyPreviewFixture struct {
	env   *emailFallbackTestEnv
	svc   *SupportInboxService
	sends []capturedPostmarkRequest
}

func setupReplyPreviewFixture(t *testing.T, verified bool) *replyPreviewFixture {
	t.Helper()
	settings := model.DefaultSupportInboxSettings()
	settings.EmailFallbackEnabled = true
	settings.EmailFallbackFromName = "Acme Support"
	env := setupEmailFallbackTestEnv(t, settings)
	db := env.convRepo.DB()
	// Delivery policy blocks the shared fixture's example.com address as a sample.
	mustExec(t, db, "UPDATE users SET email='owner@recipient.test' WHERE id=?", _replyPreviewOwner)
	if verified {
		mustExec(t, db, "UPDATE users SET email_verified_at=CURRENT_TIMESTAMP WHERE id=?", _replyPreviewOwner)
	}
	svc := env.service.supportInboxService
	svc.userRepo = repository.NewUserRepository(db)
	svc.SetEmailFallbackService(env.service)
	conv := &model.SupportConversation{
		ID: _replyPreviewConv, WorkspaceID: _replyPreviewWorkspace, DisplayID: 42,
		Subject: "Billing", Status: "open", CustomerEmail: strPtr("customer@recipient.test"),
	}
	if err := env.convRepo.Create(context.Background(), conv); err != nil {
		t.Fatalf("create conversation: %v", err)
	}
	fixture := &replyPreviewFixture{env: env, svc: svc}
	env.service.emailClient.SetHTTPClient(&http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		var captured capturedPostmarkRequest
		if err := json.Unmarshal(body, &captured); err != nil {
			return nil, err
		}
		fixture.sends = append(fixture.sends, captured)
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(
			`{"ErrorCode":0,"Message":"OK","MessageID":"pm-test","To":"owner@recipient.test"}`))}, nil
	})})
	return fixture
}

func TestPreviewReplyEmail_RendersWithoutSaving(t *testing.T) {
	f := setupReplyPreviewFixture(t, false)
	ctx := context.Background()
	req := model.SupportReplyEmailPreviewRequest{Content: "| A | B |\n| --- | --- |\n| 1 | <u>2</u> |", DeliveryMode: model.SupportDeliveryEmailOnly}
	preview, err := f.svc.PreviewReplyEmail(ctx, _replyPreviewWorkspace, _replyPreviewConv, _replyPreviewOwner, req)
	if err != nil {
		t.Fatalf("PreviewReplyEmail() error = %v", err)
	}
	if preview.Subject != "Billing" {
		t.Errorf("subject = %q, want Billing", preview.Subject)
	}
	if !strings.HasPrefix(preview.From, "Owner - Acme Support <") {
		t.Errorf("from = %q, want the teammate and workspace name", preview.From)
	}
	if !strings.Contains(preview.HTML, `<td style="border:1px solid #d0d7de;`) || !strings.Contains(preview.HTML, "<u>2</u>") {
		t.Errorf("html = %q, want styled table and underline", preview.HTML)
	}
	if strings.Contains(preview.Text, "<u>") || !strings.Contains(preview.Text, "A | B\n1 | 2") {
		t.Errorf("text = %q, want plain table rows", preview.Text)
	}
	if len(f.sends) != 0 {
		t.Errorf("preview sent %d emails, want 0", len(f.sends))
	}
	var count int64
	f.env.convRepo.DB().Model(&model.SupportMessage{}).Where("conversation_id = ?", _replyPreviewConv).Count(&count)
	if count != 0 {
		t.Errorf("preview saved %d messages, want 0", count)
	}
}

func TestPreviewReplyEmail_UsesSubjectOverride(t *testing.T) {
	f := setupReplyPreviewFixture(t, false)
	subject := "New subject"
	req := model.SupportReplyEmailPreviewRequest{Content: "Hi", DeliveryMode: model.SupportDeliveryChatAndEmail, EmailSubject: &subject}
	preview, err := f.svc.PreviewReplyEmail(context.Background(), _replyPreviewWorkspace, _replyPreviewConv, _replyPreviewOwner, req)
	if err != nil {
		t.Fatalf("PreviewReplyEmail() error = %v", err)
	}
	if preview.Subject != subject {
		t.Errorf("subject = %q, want %q", preview.Subject, subject)
	}
}

func TestPreviewReplyEmail_OtherWorkspaceIsNotFound(t *testing.T) {
	f := setupReplyPreviewFixture(t, false)
	_, err := f.svc.PreviewReplyEmail(context.Background(), "99999999-9999-9999-9999-999999999999", _replyPreviewConv, _replyPreviewOwner, model.SupportReplyEmailPreviewRequest{Content: "Hi"})
	if !errors.Is(err, ErrSupportInboxClearNotFound) {
		t.Errorf("error = %v, want ErrSupportInboxClearNotFound", err)
	}
}

func TestReplyEmailDraft_FollowsInboxAccess(t *testing.T) {
	f := setupReplyPreviewFixture(t, true)
	db := f.env.convRepo.DB()
	mailboxID := "88888888-8888-8888-8888-888888888888"
	mustExec(t, db, `INSERT INTO support_mailboxes (id, workspace_id, name, handle, icon, visibility_mode, assignment_mode, active, created_by_id)
		VALUES (?, ?, 'Billing', 'billing', 'inbox', 'members_only', 'manual', true, ?)`, mailboxID, _replyPreviewWorkspace, _replyPreviewOwner)
	mustExec(t, db, "UPDATE support_conversations SET mailbox_id = ? WHERE id = ?", mailboxID, _replyPreviewConv)
	ctx := authorization.WithActor(context.Background(), &authorization.Actor{
		UserID: _replyPreviewOwner, WorkspaceID: _replyPreviewWorkspace, WorkspaceMemberID: "wm-outsider", Role: model.RoleMember,
	})
	req := model.SupportReplyEmailPreviewRequest{Content: "Hi"}
	if _, err := f.svc.PreviewReplyEmail(ctx, _replyPreviewWorkspace, _replyPreviewConv, _replyPreviewOwner, req); !errors.Is(err, ErrSupportInboxClearNotFound) {
		t.Errorf("preview error = %v, want ErrSupportInboxClearNotFound", err)
	}
	if _, err := f.svc.SendReplyTestEmail(ctx, _replyPreviewWorkspace, _replyPreviewConv, _replyPreviewOwner, req); !errors.Is(err, ErrSupportInboxClearNotFound) {
		t.Errorf("test send error = %v, want ErrSupportInboxClearNotFound", err)
	}
	if len(f.sends) != 0 {
		t.Errorf("sent %d emails, want 0", len(f.sends))
	}
}

func TestReplyEmailDraft_RejectsOversizedInput(t *testing.T) {
	f := setupReplyPreviewFixture(t, true)
	ctx := context.Background()
	brokenSubject := "Hi\r\nBcc: other@recipient.test"
	for name, req := range map[string]model.SupportReplyEmailPreviewRequest{
		"long content":       {Content: strings.Repeat("a", _replyEmailDraftMaxBytes+1)},
		"too many files":     {Content: "Hi", AttachmentIDs: make([]string, _replyEmailDraftMaxFiles+1)},
		"subject line break": {Content: "Hi", DeliveryMode: model.SupportDeliveryEmailOnly, EmailSubject: &brokenSubject},
	} {
		if _, err := f.svc.SendReplyTestEmail(ctx, _replyPreviewWorkspace, _replyPreviewConv, _replyPreviewOwner, req); !errors.Is(err, ErrReplyEmailDraftInvalid) {
			t.Errorf("%s: error = %v, want ErrReplyEmailDraftInvalid", name, err)
		}
	}
	if len(f.sends) != 0 {
		t.Errorf("sent %d emails, want 0", len(f.sends))
	}
}

func TestSendReplyTestEmail_GoesOnlyToTeammate(t *testing.T) {
	f := setupReplyPreviewFixture(t, true)
	ctx := context.Background()
	req := model.SupportReplyEmailPreviewRequest{Content: "**Hello**", DeliveryMode: model.SupportDeliveryEmailOnly}
	result, err := f.svc.SendReplyTestEmail(ctx, _replyPreviewWorkspace, _replyPreviewConv, _replyPreviewOwner, req)
	if err != nil {
		t.Fatalf("SendReplyTestEmail() error = %v", err)
	}
	if result.SentTo != "owner@recipient.test" || result.RemainingToday != _replyTestEmailDailyLimit-1 {
		t.Errorf("result = %+v, want owner@recipient.test with one slot used", result)
	}
	if len(f.sends) != 1 {
		t.Fatalf("sent %d emails, want 1", len(f.sends))
	}
	sent := f.sends[0]
	if sent.To != "owner@recipient.test" || sent.CC != "" || sent.BCC != "" || sent.ReplyTo != "owner@recipient.test" {
		t.Errorf("recipients = to %q cc %q bcc %q reply-to %q, want only the teammate", sent.To, sent.CC, sent.BCC, sent.ReplyTo)
	}
	if sent.Subject != "[Test] Billing" {
		t.Errorf("subject = %q, want [Test] Billing", sent.Subject)
	}
	if strings.Contains(sent.From, "+conv-") {
		t.Errorf("from = %q, must not route replies into the conversation", sent.From)
	}
	logs, err := f.env.emailLogRepo.ListByConversation(ctx, _replyPreviewWorkspace, _replyPreviewConv)
	if err != nil || len(logs) != 0 {
		t.Errorf("email logs = %d (err %v), want none", len(logs), err)
	}
}

func (f *replyPreviewFixture) assertNothingSent(t *testing.T) {
	t.Helper()
	if len(f.sends) != 0 {
		t.Errorf("provider calls = %d, want 0", len(f.sends))
	}
	for _, key := range f.env.redisServer.Keys() {
		if strings.HasPrefix(key, "helpin:support:reply-test-email:") {
			t.Errorf("daily slot used: %s", key)
		}
	}
}

func TestSendReplyTestEmail_RespectsOrganizationPause(t *testing.T) {
	f := setupReplyPreviewFixture(t, true)
	db := f.env.convRepo.DB()
	org := uuid.NewString()
	mustExec(t, db, "UPDATE workspaces SET organization_id=? WHERE id=?", org, _replyPreviewWorkspace)
	pause := model.SupportEmailHealthChange{
		ID: uuid.NewString(), Scope: "organization:" + org,
		WorkspaceID: _replyPreviewWorkspace, Status: "paused", CreatedAt: time.Now().UTC().Add(-time.Minute),
	}
	if err := db.Create(&pause).Error; err != nil {
		t.Fatal(err)
	}
	_, err := f.svc.SendReplyTestEmail(context.Background(), _replyPreviewWorkspace, _replyPreviewConv, _replyPreviewOwner, model.SupportReplyEmailPreviewRequest{Content: "Hi"})
	if !errors.Is(err, ErrEmailSendingPaused) {
		t.Errorf("error = %v, want ErrEmailSendingPaused", err)
	}
	f.assertNothingSent(t)
}

func TestSendReplyTestEmail_RespectsRecipientBlock(t *testing.T) {
	f := setupReplyPreviewFixture(t, true)
	recordDirectEmailBlock(t, f.env.convRepo.DB(), _replyPreviewWorkspace, "owner@recipient.test", "spam_complaint", "complaint")
	_, err := f.svc.SendReplyTestEmail(context.Background(), _replyPreviewWorkspace, _replyPreviewConv, _replyPreviewOwner, model.SupportReplyEmailPreviewRequest{Content: "Hi"})
	if !errors.Is(err, ErrEmailRecipientBlocked) {
		t.Errorf("error = %v, want ErrEmailRecipientBlocked", err)
	}
	f.assertNothingSent(t)
}

func TestSendReplyTestEmail_RequiresVerifiedEmail(t *testing.T) {
	f := setupReplyPreviewFixture(t, false)
	_, err := f.svc.SendReplyTestEmail(context.Background(), _replyPreviewWorkspace, _replyPreviewConv, _replyPreviewOwner, model.SupportReplyEmailPreviewRequest{Content: "Hi"})
	if !errors.Is(err, ErrReplyTestEmailUnverified) {
		t.Errorf("error = %v, want ErrReplyTestEmailUnverified", err)
	}
	if len(f.sends) != 0 {
		t.Errorf("sent %d emails, want 0", len(f.sends))
	}
}

func TestSendReplyTestEmail_RejectsEmptyDraft(t *testing.T) {
	f := setupReplyPreviewFixture(t, true)
	_, err := f.svc.SendReplyTestEmail(context.Background(), _replyPreviewWorkspace, _replyPreviewConv, _replyPreviewOwner, model.SupportReplyEmailPreviewRequest{Content: "  "})
	if !errors.Is(err, ErrReplyTestEmailEmpty) {
		t.Errorf("error = %v, want ErrReplyTestEmailEmpty", err)
	}
}

func TestSendReplyTestEmail_DailyLimit(t *testing.T) {
	f := setupReplyPreviewFixture(t, true)
	ctx := context.Background()
	req := model.SupportReplyEmailPreviewRequest{Content: "Hi"}
	for i := 0; i < _replyTestEmailDailyLimit; i++ {
		if _, err := f.svc.SendReplyTestEmail(ctx, _replyPreviewWorkspace, _replyPreviewConv, _replyPreviewOwner, req); err != nil {
			t.Fatalf("send %d: %v", i+1, err)
		}
	}
	_, err := f.svc.SendReplyTestEmail(ctx, _replyPreviewWorkspace, _replyPreviewConv, _replyPreviewOwner, req)
	if !errors.Is(err, ErrReplyTestEmailLimit) {
		t.Errorf("error = %v, want ErrReplyTestEmailLimit", err)
	}
	if len(f.sends) != _replyTestEmailDailyLimit {
		t.Errorf("sent %d emails, want %d", len(f.sends), _replyTestEmailDailyLimit)
	}
	for _, key := range f.env.redisServer.Keys() {
		if strings.HasPrefix(key, "helpin:support:reply-test-email:") && f.env.redisServer.TTL(key) <= 0 {
			t.Errorf("counter %s has no expiry", key)
		}
	}
}
