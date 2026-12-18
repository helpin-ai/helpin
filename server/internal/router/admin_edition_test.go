package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/helpin-ai/helpin/server/internal/auth"
	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/handler"
	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/model"
)

// adminEdition is an EditionRoutes double that may take over /api/admin.
type adminEdition struct {
	takeOver    bool
	sawEmailOps bool
}

func (e *adminEdition) RegisterPublic(chi.Router)                             {}
func (e *adminEdition) RegisterAuthenticated(chi.Router)                      {}
func (e *adminEdition) RegisterWorkspace(chi.Router)                          {}
func (e *adminEdition) RequireActiveWorkspace(next http.Handler) http.Handler { return next }
func (e *adminEdition) RegisterAdmin(r chi.Router, shared AdminSharedRoutes) bool {
	if !e.takeOver {
		return false
	}
	r.Route("/playground", shared.Playground)
	e.sawEmailOps = shared.EmailOpsRead != nil && shared.RecoverInbound != nil && shared.ReactivateBounce != nil && shared.RestoreEmailSending != nil
	r.Get("/probe", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	return true
}

func TestAdminRoutesUseEditionGateWhenItTakesOver(t *testing.T) {
	jwt := auth.NewJWTManager("test-secret")
	edition := &adminEdition{takeOver: true}
	router := New(Handlers{Edition: edition}, jwt, authorization.NewAuthzService(nil, roleMemberRepo{}, nil), nil, nil)
	if !edition.sawEmailOps {
		t.Fatal("edition did not receive the email-ops routes")
	}

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/admin/probe", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("edition admin route status %d, want 204", rec.Code)
	}
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/admin/email-queue", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("legacy email-ops route still mounted: status %d", rec.Code)
	}
}

func TestAdminRoutesKeepLegacyGateWhenEditionDeclines(t *testing.T) {
	jwt := auth.NewJWTManager("test-secret")
	router := New(Handlers{Edition: &adminEdition{}}, jwt, authorization.NewAuthzService(nil, roleMemberRepo{}, nil), nil, nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/admin/email-queue", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("legacy gate status %d, want 401", rec.Code)
	}
}

func TestPlaygroundPreservesProductAuthorization(t *testing.T) {
	authz := authorization.NewAuthzService(nil, roleMemberRepo{}, nil)
	router := New(Handlers{Edition: &adminEdition{takeOver: true}, SupportAI: &handler.SupportAIHandler{}}, auth.NewJWTManager("test-secret"), authz, nil, nil)
	const preview = "/api/admin/playground/pm/agents/agent/support-preview"
	for _, tc := range []struct {
		user, workspace string
		want            int
	}{
		{"owner", "another-workspace", http.StatusForbidden},
		{"viewer", "workspace", http.StatusForbidden},
		{"owner", "", http.StatusBadRequest},
	} {
		req := httptest.NewRequest(http.MethodPost, preview+"?workspace_id="+tc.workspace, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req.WithContext(middleware.WithUserID(req.Context(), tc.user)))
		if rec.Code != tc.want {
			t.Errorf("%s/%s: got %d, want %d", tc.user, tc.workspace, rec.Code, tc.want)
		}
	}
	authz.SetDeploymentModules([]model.ModuleID{model.ModuleSupport})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, preview+"?workspace_id=workspace", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("preview available with agents disabled: %d", rec.Code)
	}
}
