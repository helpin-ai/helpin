package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/helpin-ai/helpin/server/internal/auth"
	"github.com/helpin-ai/helpin/server/internal/authorization"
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
	e.sawEmailOps = shared.EmailOpsRead != nil && shared.RecoverInbound != nil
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
