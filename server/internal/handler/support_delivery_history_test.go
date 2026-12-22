package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/service"
)

func TestWorkspaceEmailDeliveryFilters(t *testing.T) {
	h := &SupportInboxHandler{supportService: &service.SupportInboxService{}}
	const valid = `{"tab":"blocks","source":"all","period":"week","offset":0,"search":"person@recipient.test"}`
	for _, tc := range []struct {
		name, body string
		want       int
	}{
		{"missing filters", "{}", http.StatusBadRequest},
		{"invalid tab", strings.Replace(valid, "blocks", "open", 1), http.StatusBadRequest},
		{"invalid source", strings.Replace(valid, "all", "other", 1), http.StatusBadRequest},
		{"invalid period", strings.Replace(valid, "week", "year", 1), http.StatusBadRequest},
		{"negative offset", strings.Replace(valid, ":0", ":-1", 1), http.StatusBadRequest},
		{"oversized search", strings.Replace(valid, "person", strings.Repeat("x", 513), 1), http.StatusBadRequest},
		{"missing actor", valid, http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/settings/email-delivery/search?workspace_id=ws", strings.NewReader(tc.body))
			res := httptest.NewRecorder()
			h.WorkspaceEmailDelivery(res, req)
			if res.Code != tc.want || res.Header().Get("Cache-Control") != "private, no-store" || strings.Contains(res.Body.String(), "recipient.test") {
				t.Fatalf("unexpected response: %d %v %s", res.Code, res.Header(), res.Body)
			}
		})
	}
}
