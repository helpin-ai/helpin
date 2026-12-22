package service_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/auth"
	"github.com/helpin-ai/helpin/server/internal/handler"
	"github.com/helpin-ai/helpin/server/internal/router"
	"github.com/helpin-ai/helpin/server/internal/service"
)

func TestSupportEmailDownloadAfterNineHours(t *testing.T) {
	for _, mode := range []string{"chat_and_email", "email_only", ""} {
		t.Run("mode="+mode, func(t *testing.T) {
			f := service.NewSupportEmailDownloadFixture(t, mode)
			h := router.Handlers{SupportAttachment: handler.NewSupportAttachmentHandler(f.Files, f.Inbox)}
			api := router.New(h, auth.NewJWTManager("test-secret"), nil, nil, nil)
			f.SetAge(9 * time.Hour)
			redirect := httptest.NewRecorder()
			api.ServeHTTP(redirect, httptest.NewRequest(http.MethodGet, f.Link, nil))
			if redirect.Code != http.StatusFound || !strings.Contains(redirect.Header().Get("Cache-Control"), "no-store") ||
				redirect.Header().Get("Referrer-Policy") != "no-referrer" {
				t.Fatalf("expected a private, non-cacheable redirect, got status %d", redirect.Code)
			}
			target := redirect.Header().Get("Location")
			u, err := url.Parse(target)
			if err != nil {
				t.Fatal(err)
			}
			q := u.Query()
			if u.Path != "/bucket/private/demo.mp4" || q.Get("X-Amz-Expires") != "900" ||
				q.Get("X-Amz-Signature") == "" || q.Get("response-content-disposition") != "inline" {
				t.Fatal("expected a short-lived URL for inline video playback")
			}
			response, err := http.Get(target)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			body, err := io.ReadAll(response.Body)
			if err != nil || string(body) != "video bytes" {
				t.Fatal("linked video was not accessible")
			}
			f.SetAge(30 * 24 * time.Hour)
			expired := httptest.NewRecorder()
			api.ServeHTTP(expired, httptest.NewRequest(http.MethodGet, f.Link, nil))
			if expired.Code != http.StatusGone || expired.Header().Get("Location") != "" ||
				!strings.Contains(expired.Body.String(), "Reply to the email") || !strings.Contains(expired.Body.String(), "Request a new link") ||
				strings.Contains(expired.Body.String(), f.Sent.To) || f.Sent.Count != 1 {
				t.Fatal("expired link should explain how to request a new one")
			}
		})
	}
}

func TestSupportEmailDownloadRenewal(t *testing.T) {
	f := service.NewSupportEmailDownloadFixture(t, "email_only")
	h := router.Handlers{SupportAttachment: handler.NewSupportAttachmentHandler(f.Files, f.Inbox)}
	api := router.New(h, auth.NewJWTManager("test-secret"), nil, nil, nil)
	f.SetAge(31 * 24 * time.Hour)
	u, err := url.Parse(f.Link)
	if err != nil {
		t.Fatal(err)
	}
	token := u.Query().Get("token")
	endpoint := u.JoinPath("../renew")
	endpoint.RawQuery = ""
	page := httptest.NewRecorder()
	api.ServeHTTP(page, httptest.NewRequest(http.MethodGet, f.Link, nil))
	if page.Code != http.StatusGone || f.Sent.Count != 1 ||
		!strings.Contains(page.Body.String(), `method="post" action="renew"`) ||
		!strings.Contains(page.Body.String(), `name="token" value="`+token+`"`) ||
		!strings.Contains(page.Header().Get("Content-Security-Policy"), "form-action 'self'") {
		t.Fatal("expected a private, read-only renewal form")
	}
	request := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, endpoint.String(), strings.NewReader(u.Query().Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		return w
	}
	sent := request()
	if sent.Code != http.StatusOK || !strings.Contains(sent.Body.String(), "New link sent") ||
		sent.Header().Get("Location") != "" || !strings.Contains(sent.Header().Get("Cache-Control"), "no-store") ||
		sent.Header().Get("Referrer-Policy") != "no-referrer" || f.Sent.Count != 2 {
		t.Fatalf("expected a private confirmation after one email, got status %d and %d emails", sent.Code, f.Sent.Count)
	}
	for _, private := range []string{token, "token=", f.Sent.To, "demo.mp4", "X-Amz-", "<form"} {
		if strings.Contains(sent.Body.String(), private) {
			t.Error("confirmation page exposes attachment or request details")
		}
	}
	duplicate := request()
	if duplicate.Code != http.StatusTooManyRequests || duplicate.Header().Get("Retry-After") != "300" || f.Sent.Count != 2 {
		t.Fatal("duplicate request should not send a second link")
	}
}

func TestSupportEmailDownloadRejectsUntrustedRenewal(t *testing.T) {
	f := service.NewSupportEmailDownloadFixture(t, "email_only")
	h := router.Handlers{SupportAttachment: handler.NewSupportAttachmentHandler(f.Files, f.Inbox)}
	api := router.New(h, auth.NewJWTManager("test-secret"), nil, nil, nil)
	f.SetAge(31 * 24 * time.Hour)
	_, form, _ := strings.Cut(f.Link, "?")
	const endpoint = "/api/support/email-attachments/renew"
	for _, test := range []struct {
		name, path, body, site string
		status                 int
	}{
		{"destination override", endpoint, form + "&to=other@recipient.test", "", 400},
		{"query token", endpoint + "?" + form, "", "", 400},
		{"duplicate token", endpoint, form + "&" + form, "", 400},
		{"cross site", endpoint, form, "cross-site", 400},
		{"oversized", endpoint, form + strings.Repeat("x", 2048), "", 400},
		{"bad token", endpoint, "token=invalid", "", 404},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(test.body))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Sec-Fetch-Site", test.site)
			response := httptest.NewRecorder()
			api.ServeHTTP(response, req)
			if response.Code != test.status || strings.Contains(response.Body.String(), "<form") || f.Sent.Count != 1 {
				t.Fatalf("expected rejection without mail, got %d and %d emails", response.Code, f.Sent.Count)
			}
		})
	}
}
