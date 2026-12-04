//go:build ee

package bootstrap

import (
	"testing"

	eehandler "github.com/helpin-ai/helpin/server/ee/handler"
	"github.com/helpin-ai/helpin/server/internal/edition"
)

func TestCheckAdminOrigin(t *testing.T) {
	for _, tc := range []struct {
		admin, app string
		ok         bool
	}{
		{"https://admin.helpin.ai", "https://app.helpin.ai", true},
		{"http://admin.helpin.ai", "https://app.helpin.ai", false}, // plain HTTP
		{"https://helpin.ai:8443", "https://helpin.ai", false},     // same hostname, other port
		{"https://APP.helpin.ai", "https://app.helpin.ai", false},  // same hostname, other case
		{"http://localhost:5179", "http://localhost:5180", true},   // local development
		{"http://127.0.0.1:5179", "http://127.0.0.1:5180", true},   // local development
		{"admin.helpin.ai", "https://app.helpin.ai", false},        // not a URL
	} {
		if err := checkAdminOrigin(tc.admin, tc.app); (err == nil) != tc.ok {
			t.Errorf("checkAdminOrigin(%q, %q) = %v, want ok=%v", tc.admin, tc.app, err, tc.ok)
		}
	}
}

// A configured console that can't start must stop the server, not fall back
// to the legacy /api/admin gate.
func TestAdminConsoleRefusesToStartMisconfigured(t *testing.T) {
	console := &adminConsole{baseURL: "https://admin.helpin.ai", appBaseURL: "https://app.helpin.ai", routes: &eehandler.Routes{}}
	if err := console.extend(edition.Extension{}); err == nil {
		t.Fatal("extend() with missing services = nil, want an error")
	}
	off := &adminConsole{appBaseURL: "https://app.helpin.ai", routes: &eehandler.Routes{}}
	if err := off.extend(edition.Extension{}); err != nil {
		t.Fatalf("extend() without ADMIN_BASE_URL = %v, want nil", err)
	}
}
