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
		response.Header().Get("Referrer-Policy") != "no-referrer" || strings.Contains(response.Body.String(), "invalid-signature") ||
		strings.Contains(response.Body.String(), "<form") {
		t.Error("unsafe download error response")
	}
	authz.SetDeploymentModules([]model.ModuleID{model.ModuleDocs})
	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
	if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), "module is disabled") {
		t.Fatal("download handler accessible with support disabled")
	}
}

func TestSupportEmailAttachmentRenewalRoute(t *testing.T) {
	h := Handlers{SupportAttachment: handler.NewSupportAttachmentHandler(service.NewSupportAttachmentService(nil, nil), nil)}
	authz := authorization.NewAuthzService(nil, roleMemberRepo{}, nil)
	api := New(h, auth.NewJWTManager("test-secret"), authz, nil, nil)
	const path = "/api/support/email-attachments/renew"
	const body = "token=private-credential"
	hub := sentry.NewHub(nil, sentry.NewScope())
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	hub.Scope().SetRequest(req)
	response := httptest.NewRecorder()
	api.ServeHTTP(response, req.WithContext(sentry.SetHubOnContext(req.Context(), hub)))
	if event := hub.Scope().ApplyToEvent(&sentry.Event{}, nil, nil); event.Request != nil {
		t.Fatal("renewal form retained in Sentry request context")
	}
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), "Reply to the email") ||
		strings.Contains(response.Body.String(), "private-credential") || strings.Contains(response.Body.String(), "<form") {
		t.Fatal("missing mail service should give a safe, temporary failure page")
	}
	authz.SetDeploymentModules([]model.ModuleID{model.ModuleDocs})
	response = httptest.NewRecorder()
	api.ServeHTTP(response, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
	if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), "module is disabled") {
		t.Fatal("renewal handler accessible with support disabled")
	}
}
