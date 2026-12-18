package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/getsentry/sentry-go"

	"github.com/helpin-ai/helpin/server/internal/auth"
	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/handler"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/service"
)

func TestSupportEmailDownloadPublicRoute(t *testing.T) {
	files := service.NewSupportAttachmentService(nil, nil)
	files.ConfigureEmailLinks("test-secret", "https://api.example.test")
	h := Handlers{SupportAttachment: handler.NewSupportAttachmentHandler(files, nil)}
	authz := authorization.NewAuthzService(nil, roleMemberRepo{}, nil)
	router := New(h, auth.NewJWTManager("test-secret"), authz, nil, nil)
	const path = "/api/support/email-attachments/download?token=invalid-signature"
	response := httptest.NewRecorder()
	hub := sentry.NewHub(nil, sentry.NewScope())
	req := httptest.NewRequest(http.MethodGet, path, nil)
	router.ServeHTTP(response, req.WithContext(sentry.SetHubOnContext(req.Context(), hub)))
	if event := hub.Scope().ApplyToEvent(&sentry.Event{}, nil, nil); event.Request != nil {
		t.Fatal("download URL retained in Sentry request context")
	}
	if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), "Reply to the email") {
		t.Fatalf("invalid link should reach public download handler: %d %s", response.Code, response.Body)
	}
	if response.Header().Get("Location") != "" || !strings.Contains(response.Header().Get("Cache-Control"), "no-store") ||
		response.Header().Get("Referrer-Policy") != "no-referrer" || strings.Contains(response.Body.String(), "invalid-signature") {
		t.Error("unsafe download error response")
	}
	authz.SetDeploymentModules([]model.ModuleID{model.ModuleDocs})
	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
	if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), "module is disabled") {
		t.Fatal("download handler accessible with support disabled")
	}
}
