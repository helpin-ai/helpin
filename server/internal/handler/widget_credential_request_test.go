package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWidgetCredentialRotationRejectsAmbiguousRequests(t *testing.T) {
	h := new(SupportInboxHandler)
	// Missing service is intentional. Rejected requests must not reach it.
	for _, body := range []string{"", "{}", `{"kind":"events"}`, `{"kind":"signing","overlap":null}`, `{"kind":"other","overlap":false}`, `{"kind":"signing","overlap":true}{}`, `{"kind":"events","overlap":false,"unknown":true}`} {
		w := httptest.NewRecorder()
		h.RotateWidgetCredential(w, httptest.NewRequest(http.MethodPost, "/?workspace_id=ws", strings.NewReader(body)))
		if w.Code != 400 || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("invalid request reached rotation")
		}
	}
	w := httptest.NewRecorder()
	h.RotateWidgetSecret(w, httptest.NewRequest(http.MethodPost, "/?workspace_id=ws", strings.NewReader(`{"kind":"events","overlap":true}`)))
	if w.Code != 400 {
		t.Fatal("legacy endpoint must not accept typed requests")
	}
}
