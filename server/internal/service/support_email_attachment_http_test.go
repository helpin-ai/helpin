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
			files, link, setAge := service.NewSupportEmailDownloadFixture(t, mode)
			h := router.Handlers{SupportAttachment: handler.NewSupportAttachmentHandler(files, nil)}
			api := router.New(h, auth.NewJWTManager("test-secret"), nil, nil, nil)
			setAge(9 * time.Hour)
			redirect := httptest.NewRecorder()
			api.ServeHTTP(redirect, httptest.NewRequest(http.MethodGet, link, nil))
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
			setAge(30 * 24 * time.Hour)
			expired := httptest.NewRecorder()
			api.ServeHTTP(expired, httptest.NewRequest(http.MethodGet, link, nil))
			if expired.Code != http.StatusGone || expired.Header().Get("Location") != "" ||
				!strings.Contains(expired.Body.String(), "Reply to the email") {
				t.Fatal("expired link should explain how to request a new one")
			}
		})
	}
}
