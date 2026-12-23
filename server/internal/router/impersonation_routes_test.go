package router

import (
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/helpin-ai/helpin/server/internal/auth"
	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/middleware"
)

const impersonationGolden = "testdata/impersonation_get_routes.golden"

// impersonationBlockedRoutes is every GET route the read-only "view as user"
// policy must refuse, from the route audit of 2026-12-01.
var impersonationBlockedRoutes = []string{
	"/api/pm/attachments/{id}/content",
	"/api/crm/email/attachments/{attachmentId}/download",
	"/api/crm/meetings/{id}/recording",
	"/api/agent-artifacts/{id}/content-url",
	"/api/ai-connections/{connectionID}/models",
	"/api/crm/email/oauth/callback",
	"/api/crm/email/oauth/initiate",
	"/api/dock/shares/{resourceType}/{resourceID}",
	"/api/docs/import/{jobId}/redirect-map",
	"/api/docs/redirects/imports/{import_id}",
	"/api/git/github/install-url",
	"/api/invitations/",
	"/api/organizations/{id}/git/github/install-url",
	"/api/pm/agents/{id}/support-preview/{runId}",
	"/api/support/email-attachments/download",
	"/api/support/email/image-proxy",
	"/api/support/improvements/replay",
	"/api/support/inbox/conversations/{id}/translation",
	"/api/support/inbox/conversations/{id}/translation/messages",
	"/api/support/reports/conversations.csv",
	"/api/support/webhooks",
	"/api/support/webhooks/event-types",
	"/api/support/webhooks/{webhookId}/deliveries",
	"/api/workspaces/{id}/import/shortcut/api/preview/{scanId}",
	"/api/workspaces/{id}/import/shortcut/status",
	"/api/workspaces/{id}/import/shortcut/status/{importId}",
	"/api/workspaces/{id}/import/shortcut/status/{importId}/detail",
	"/api/workspaces/{id}/setup",
	"/api/workspaces/{id}/support/quickstart",
}

var routeParam = regexp.MustCompile(`\{[^}]+\}`)

// allGETRoutes walks the full router, with every optional handler present so
// conditionally mounted routes are included.
func allGETRoutes(t *testing.T) []string {
	t.Helper()
	var handlers Handlers
	value := reflect.ValueOf(&handlers).Elem()
	for i := 0; i < value.NumField(); i++ {
		if field := value.Field(i); field.Kind() == reflect.Pointer && field.CanSet() {
			field.Set(reflect.New(field.Type().Elem()))
		}
	}
	router := New(handlers, auth.NewJWTManager("test-secret"), authorization.NewAuthzService(nil, roleMemberRepo{}, nil), nil, nil)
	var routes []string
	if err := chi.Walk(router, func(method, path string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if method == http.MethodGet {
			routes = append(routes, strings.ReplaceAll(path, "/*/", "/"))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	sort.Strings(routes)
	return routes
}

func concretePath(route string) string {
	return routeParam.ReplaceAllString(route, "x1")
}

func denial(method, path string) string {
	return middleware.ImpersonationDenial(httptest.NewRequest(method, path, nil))
}

// TestImpersonationGETRoutesAreClassified fails whenever a GET route is added
// or removed, because every GET route is reachable by read-only "view as user"
// sessions and must be checked before it ships.
func TestImpersonationGETRoutesAreClassified(t *testing.T) {
	routes := allGETRoutes(t)
	if os.Getenv("UPDATE_IMPERSONATION_GOLDEN") == "1" {
		if err := os.WriteFile(impersonationGolden, []byte(strings.Join(routes, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	raw, err := os.ReadFile(impersonationGolden)
	if err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		known[line] = true
	}
	current := map[string]bool{}
	var added, removed []string
	for _, route := range routes {
		current[route] = true
		if !known[route] {
			added = append(added, route)
		}
	}
	for route := range known {
		if !current[route] {
			removed = append(removed, route)
		}
	}
	sort.Strings(removed)
	if len(added) > 0 || len(removed) > 0 {
		t.Fatalf("GET routes changed. Read-only \"view as user\" sessions can call every GET route, so check each new one:\n"+
			"does it write, start an OAuth flow, mint a credential or link, reveal a secret, export data, or call an outside service?\n"+
			"If so, block it in internal/middleware/impersonation.go (and list it in impersonationBlockedRoutes here),\n"+
			"or skip the write when middleware.IsImpersonating(ctx). Then run with UPDATE_IMPERSONATION_GOLDEN=1.\n"+
			"added: %v\nremoved: %v", added, removed)
	}
}

// TestImpersonationBlockListMatchesTheAudit checks the block list refuses
// exactly the audited routes: a typo can't silently stop blocking one, and a
// broad pattern can't quietly block safe pages.
func TestImpersonationBlockListMatchesTheAudit(t *testing.T) {
	want := map[string]bool{}
	for _, route := range impersonationBlockedRoutes {
		want[route] = true
	}
	for _, route := range allGETRoutes(t) {
		blocked := denial(http.MethodGet, concretePath(route)) != ""
		if blocked != want[route] {
			t.Errorf("GET %s: blocked=%v, want %v", route, blocked, want[route])
		}
	}
}

func TestImpersonationPolicyRefusesEveryWrite(t *testing.T) {
	tests := []struct {
		method, path string
		want         string
	}{
		{http.MethodGet, "/api/auth/me", ""},
		{http.MethodGet, "/api/support/inbox/conversations/abc", ""},
		{http.MethodGet, "/api/invitations", "impersonation_forbidden"},
		{http.MethodGet, "/api/invitations/", "impersonation_forbidden"},
		{http.MethodGet, "/api/support/webhooks/", "impersonation_forbidden"},
		{http.MethodGet, "/api/crm/email/oauth/%69nitiate", "impersonation_forbidden"},
		{http.MethodGet, "/api/organizations/o1/billing/invoices", "impersonation_forbidden"},
		{http.MethodHead, "/api/auth/me", "impersonation_read_only"},
		{http.MethodOptions, "/api/auth/me", "impersonation_read_only"},
		{http.MethodPost, "/api/pm/tasks", "impersonation_read_only"},
		{http.MethodPut, "/api/settings", "impersonation_read_only"},
		{http.MethodPatch, "/api/auth/me", "impersonation_read_only"},
		{http.MethodDelete, "/api/pm/tasks/x1", "impersonation_read_only"},
		{"PROPFIND", "/api/auth/me", "impersonation_read_only"},
	}
	for _, tt := range tests {
		if got := denial(tt.method, tt.path); got != tt.want {
			t.Errorf("%s %s: denial %q, want %q", tt.method, tt.path, got, tt.want)
		}
	}
}
