package handler

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/service"
)

type verificationMailbox chan string

func (m verificationMailbox) SendVerificationEmail(_, _, link string) error { m <- link; return nil }
func (m verificationMailbox) SendPasswordResetEmail(_, _, _ string) error   { return nil }

func TestAuthVerificationRecovery(t *testing.T) {
	db := newAuthHandlerTestDB(t)
	if err := db.Exec(`CREATE TABLE email_verification_tokens (
 id TEXT PRIMARY KEY DEFAULT (lower(hex(randomblob(16)))), user_id TEXT NOT NULL,
 account_version INTEGER NOT NULL, token_hash TEXT NOT NULL UNIQUE,
 expires_at DATETIME, used_at DATETIME, created_at DATETIME, updated_at DATETIME)`).Error; err != nil {
		t.Fatal(err)
	}
	users := repository.NewUserRepository(db)
	user, err := users.Create(t.Context(), "alice@example.com", "unused", "Alice")
	if err != nil {
		t.Fatal(err)
	}
	mailbox := make(verificationMailbox, 4)
	svc := service.NewAuthService(users, nil, nil, nil, repository.NewEmailVerificationTokenRepository(db), nil, nil, mailbox, "", nil)
	h := NewAuthHandler(svc)
	request := func(address string) string {
		t.Helper()
		rec := httptest.NewRecorder()
		h.RequestEmailVerification(rec, newJSONRequest(t, http.MethodPost, "/api/auth/request-verification", map[string]string{"email": address}))
		if rec.Code != http.StatusAccepted {
			t.Fatalf("request: %d %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	response := request(user.Email)
	var token string
	select {
	case link := <-mailbox:
		u, err := url.Parse(link)
		if err != nil {
			t.Fatal(err)
		}
		token = u.Query().Get("token")
	case <-time.After(3 * time.Second):
		t.Fatal("no verification email")
	}
	resend := httptest.NewRecorder()
	h.ResendVerificationEmail(resend, newAuthedJSONRequest(t, http.MethodPost, "/api/auth/resend-verification", user.ID, nil))
	if resend.Code != 429 || resend.Header().Get("Retry-After") == "" {
		t.Fatalf("cooldown: %d %s", resend.Code, resend.Body.String())
	}

	verify := func(link string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		h.VerifyEmail(rec, newJSONRequest(t, http.MethodPost, "/api/auth/verify-email", map[string]string{"token": link}))
		return rec
	}
	for range 2 {
		rec := verify(token)
		if rec.Code != 200 || len(rec.Result().Cookies()) != 0 {
			t.Fatalf("link visit: %d %s", rec.Code, rec.Body.String())
		}
		var result map[string]any
		decodeJSONResponse(t, rec, &result)
		if len(result) != 3 || result["id"] != user.ID || result["email_verified"] != true || result["email_verified_at"] == nil {
			t.Fatalf("unexpected public response: %+v", result)
		}
	}
	if request("unknown@example.com") != response || request(user.Email) != response {
		t.Fatal("request response disclosed account status")
	}
	if verify("unknown").Code != http.StatusBadRequest {
		t.Fatal("invalid link should allow recovery")
	}
}

func TestAuthVerificationUnavailable(t *testing.T) {
	h, _ := newAuthHandlerTestFixture(t)
	rec := httptest.NewRecorder()
	h.VerifyEmail(rec, newJSONRequest(t, http.MethodPost, "/api/auth/verify-email", map[string]string{"token": "test"}))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected a retryable failure, got %d", rec.Code)
	}
	for _, req := range []map[string]string{{"email": "not an email"}, {"email": "alice@example.com", "token": "both"}, {}} {
		rec := httptest.NewRecorder()
		h.RequestEmailVerification(rec, newJSONRequest(t, http.MethodPost, "/api/auth/request-verification", req))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid request: %d", rec.Code)
		}
	}
}
