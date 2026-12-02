package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestConversationDiagnosticsRejectsNonUUID(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/admin/email-diagnostics/conversations/support", nil)
	routeCtx := chi.NewRouteContext()
	routeCtx.URLParams.Add("conversationID", "support")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, routeCtx))
	rec := httptest.NewRecorder()

	(&AdminEmailQueueHandler{}).ConversationDiagnostics(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body %s", rec.Code, rec.Body.String())
	}
}
