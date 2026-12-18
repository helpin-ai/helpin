package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/email"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

const testEmailDownloadPrefix = "https://api.example.test/api/support/email-attachments/download?token="

type supportAttachmentEmail struct {
	capturedPostmarkRequest
	Attachments []email.Attachment
	Count       int `json:"-"`
}

func setupSupportAttachmentEmail(t *testing.T, mode string) (*emailFallbackTestEnv, *model.SupportMessage, *supportAttachmentEmail) {
	t.Helper()
	env, conv := deliveryModeFixture(t)
	ctx := context.Background()
	msg := &model.SupportMessage{
		ID: "reply", WorkspaceID: conv.WorkspaceID, ConversationID: conv.ID,
		SenderType: "user", MessageType: "reply", Content: "Here are the files.",
		Metadata: `{"delivery_mode":"` + mode + `"}`, CreatedAt: time.Now().Add(-time.Minute),
	}
	if err := env.messageRepo.Create(ctx, msg); err != nil {
		t.Fatal(err)
	}
	repo := repository.NewSupportAttachmentRepository(env.convRepo.DB())
	for _, file := range []model.SupportAttachment{
		{ID: "video", FileName: "demo.mp4", ContentType: "video/mp4", FileSize: 9 << 20, StorageKey: "private/demo.mp4"},
		{ID: "report", FileName: "report.pdf", ContentType: "application/pdf", FileSize: 3, StorageKey: "private/report.pdf"},
	} {
		file.WorkspaceID, file.ConversationID, file.MessageID = conv.WorkspaceID, &conv.ID, &msg.ID
		file.IsUploaded, file.UploadedByType = true, "user"
		if err := repo.Create(ctx, &file); err != nil {
			t.Fatal(err)
		}
	}
	store := newTestSupportObjectStore(t, map[string][]byte{
		"private/report.pdf": []byte("pdf"),
		"private/demo.mp4":   []byte("video bytes"),
	})
	files := NewSupportAttachmentService(repo, store.client)
	files.ConfigureEmailLinks("attachment-test-secret", "https://api.example.test/")
	env.service.SetAttachmentService(files)
	sent := &supportAttachmentEmail{}
	env.service.emailClient.SetHTTPClient(&http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		*sent = supportAttachmentEmail{Count: sent.Count + 1}
		if err := json.NewDecoder(req.Body).Decode(sent); err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header),
			Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"ErrorCode":0,"MessageID":"test-email-%d"}`, sent.Count)))}, nil
	})})
	return env, msg, sent
}

func sendSupportAttachmentEmail(t *testing.T, env *emailFallbackTestEnv, msg *model.SupportMessage, sent *supportAttachmentEmail) string {
	t.Helper()
	if err := env.service.fireEmail(context.Background(), msg.ConversationID, []string{msg.ID}); err != nil {
		t.Fatal(err)
	}
	_, tail, ok := strings.Cut(sent.TextBody, testEmailDownloadPrefix)
	if !ok {
		t.Fatal("email missing the Helpin download link")
	}
	token, _, _ := strings.Cut(tail, "\n")
	if token == "" || !strings.Contains(sent.HtmlBody, `href="`+testEmailDownloadPrefix+token+`"`) {
		t.Fatal("HTML and plain text must contain the same token")
	}
	return token
}

type SupportEmailDownloadFixture struct {
	Files  *SupportAttachmentService
	Inbox  *SupportInboxService
	Link   string
	SetAge func(time.Duration)
	Sent   *supportAttachmentEmail
}

// NewSupportEmailDownloadFixture captures a real reply payload for HTTP tests.
func NewSupportEmailDownloadFixture(t *testing.T, mode string) SupportEmailDownloadFixture {
	t.Helper()
	env, msg, sent := setupSupportAttachmentEmail(t, mode)
	files := env.service.attachmentService
	start := time.Now().UTC().Truncate(time.Second).Add(-9 * time.Hour)
	now := start
	files.emailLinks.now = func() time.Time { return now }
	token := sendSupportAttachmentEmail(t, env, msg, sent)
	if len(sent.Attachments) != 1 || sent.Attachments[0].Name != "report.pdf" ||
		sent.Attachments[0].Content != base64.StdEncoding.EncodeToString([]byte("pdf")) {
		t.Fatal("small file was not attached as a real file")
	}
	for _, body := range []string{sent.TextBody, sent.HtmlBody} {
		if strings.Count(body, testEmailDownloadPrefix) != 1 || strings.Contains(body, "X-Amz-") ||
			strings.Contains(body, "private/") || strings.Contains(body, "report.pdf") {
			t.Error("unexpected email attachment links")
		}
		if !strings.Contains(body, "Download available until "+formatSupportTranscriptTimestamp(start.AddDate(0, 0, 30))) {
			t.Error("missing the 30-day deadline")
		}
	}
	return SupportEmailDownloadFixture{
		Files: files, Inbox: env.service.supportInboxService, Link: testEmailDownloadPrefix + token,
		SetAge: func(age time.Duration) { now = start.Add(age) }, Sent: sent,
	}
}

func TestSupportEmailDownloadDoesNotExtendOriginalExpiry(t *testing.T) {
	env, msg, sent := setupSupportAttachmentEmail(t, "chat_and_email")
	files := env.service.attachmentService
	now := time.Now().UTC().Truncate(time.Second)
	files.emailLinks.now = func() time.Time { return now }
	token := sendSupportAttachmentEmail(t, env, msg, sent)
	for _, test := range []struct {
		name    string
		age     time.Duration
		seconds string
	}{
		{name: "mail scanner", age: 0, seconds: "900"},
		{name: "recipient reopens weeks later", age: 29 * 24 * time.Hour, seconds: "900"},
		{name: "last minute", age: 30*24*time.Hour - time.Minute, seconds: "60"},
	} {
		t.Run(test.name, func(t *testing.T) {
			files.emailLinks.now = func() time.Time { return now.Add(test.age) }
			target, err := files.ResolveEmailDownload(context.Background(), token)
			if err != nil {
				t.Fatal(err)
			}
			u, err := url.Parse(target)
			if err != nil || u.Query().Get("X-Amz-Expires") != test.seconds {
				t.Errorf("expected storage link valid for %s seconds", test.seconds)
			}
		})
	}
	files.emailLinks.now = func() time.Time { return now.Add(30 * 24 * time.Hour) }
	if target, err := files.ResolveEmailDownload(context.Background(), token); target != "" || !errors.Is(err, ErrSupportEmailLinkExpired) {
		t.Error("link remained usable at the 30-day boundary")
	}
}

func TestSupportEmailDownloadRechecksAccess(t *testing.T) {
	for _, test := range []struct {
		name   string
		change string
	}{
		{name: "removed file", change: "DELETE FROM support_attachments WHERE id = 'video'"},
		{name: "unconfirmed upload", change: "UPDATE support_attachments SET is_uploaded = false"},
		{name: "changed object", change: "UPDATE support_attachments SET storage_key = 'private/report.pdf'"},
		{name: "different message", change: "UPDATE support_attachments SET message_id = 'other'"},
		{name: "different conversation", change: "UPDATE support_attachments SET conversation_id = 'other'"},
		{name: "different workspace", change: "UPDATE support_attachments SET workspace_id = 'other'"},
		{name: "internal reply", change: "UPDATE support_messages SET is_internal = true"},
		{name: "private note", change: "UPDATE support_messages SET message_type = 'note'"},
		{name: "deleted reply", change: "UPDATE support_messages SET deleted_at = CURRENT_TIMESTAMP"},
		{name: "anonymized conversation", change: "UPDATE support_conversations SET anonymized_at = CURRENT_TIMESTAMP"},
	} {
		t.Run(test.name, func(t *testing.T) {
			env, msg, sent := setupSupportAttachmentEmail(t, "email_only")
			token := sendSupportAttachmentEmail(t, env, msg, sent)
			files := env.service.attachmentService
			ctx := context.Background()
			if _, err := files.ResolveEmailDownload(ctx, token); err != nil {
				t.Fatal(err)
			}
			result := env.convRepo.DB().Exec(test.change)
			if result.Error != nil || result.RowsAffected == 0 {
				t.Fatalf("change not applied: %v", result.Error)
			}
			if target, err := files.ResolveEmailDownload(ctx, token); target != "" || !errors.Is(err, ErrSupportAttachmentNotFound) {
				t.Errorf("link should be revoked, got error %v", err)
			}
		})
	}
}

func TestSupportEmailDownloadRejectsInvalidTokens(t *testing.T) {
	env, msg, sent := setupSupportAttachmentEmail(t, "email_only")
	token := sendSupportAttachmentEmail(t, env, msg, sent)
	files := env.service.attachmentService
	decoded, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		t.Fatal(err)
	}
	decoded[len(decoded)/2] ^= 1
	for _, test := range []struct {
		name  string
		input string
	}{
		{name: "missing", input: ""},
		{name: "malformed", input: "bad%token"},
		{name: "oversized", input: strings.Repeat("x", 1025)},
		{name: "altered", input: base64.RawURLEncoding.EncodeToString(decoded)},
		{name: "truncated", input: token[:32]},
	} {
		t.Run(test.name, func(t *testing.T) {
			if target, err := files.ResolveEmailDownload(context.Background(), test.input); target != "" || !errors.Is(err, ErrSupportAttachmentNotFound) {
				t.Errorf("unexpected response to invalid token: %v", err)
			}
		})
	}
	files.ConfigureEmailLinks("rotated-secret", "https://api.example.test")
	if target, err := files.ResolveEmailDownload(context.Background(), token); target != "" || !errors.Is(err, ErrSupportAttachmentNotFound) {
		t.Fatal("link survived key rotation")
	}
}

func TestSupportEmailDownloadCannotFallBackToPreview(t *testing.T) {
	for _, test := range []struct{ name, secret, baseURL string }{
		{name: "no key", baseURL: "https://api.example.test"},
		{name: "no origin", secret: "test-secret"},
		{name: "invalid origin", secret: "test-secret", baseURL: "javascript:alert(1)"},
	} {
		t.Run(test.name, func(t *testing.T) {
			env, msg, sent := setupSupportAttachmentEmail(t, "chat_and_email")
			env.service.attachmentService.ConfigureEmailLinks(test.secret, test.baseURL)
			if err := env.service.fireEmail(context.Background(), msg.ConversationID, []string{msg.ID}); err == nil || sent.To != "" {
				t.Fatal("expected email delivery to stop before sending an unusable link")
			}
		})
	}
}

func TestSupportEmailDownloadWhenSmallFileCannotBeAttached(t *testing.T) {
	env, msg, sent := setupSupportAttachmentEmail(t, "email_only")
	db := env.convRepo.DB()
	if err := db.Exec("DELETE FROM support_attachments WHERE id = 'video'").Error; err != nil {
		t.Fatal(err)
	}
	env.service.attachmentDownloader = fakeSupportEmailAttachmentDownloader{err: errors.New("temporary download failure")}
	token := sendSupportAttachmentEmail(t, env, msg, sent)
	if len(sent.Attachments) != 0 || !strings.Contains(sent.HtmlBody, "report.pdf") {
		t.Fatal("expected a link for the unavailable file")
	}
	target, err := env.service.attachmentService.ResolveEmailDownload(context.Background(), token)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(target)
	if err != nil || u.Query().Get("response-content-disposition") != `attachment; filename="report.pdf"` {
		t.Fatal("expected the original file as a named download")
	}
}
