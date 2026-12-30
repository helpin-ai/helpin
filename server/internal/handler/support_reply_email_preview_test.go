package handler

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/service"
)

func TestWriteReplyEmailError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{name: "not found", err: service.ErrSupportInboxClearNotFound, want: http.StatusNotFound},
		{name: "daily limit", err: fmt.Errorf("wrap: %w", service.ErrReplyTestEmailLimit), want: http.StatusTooManyRequests},
		{name: "unverified", err: service.ErrReplyTestEmailUnverified, want: http.StatusForbidden},
		{name: "empty", err: service.ErrReplyTestEmailEmpty, want: http.StatusBadRequest},
		{name: "too large", err: service.ErrReplyEmailDraftInvalid, want: http.StatusBadRequest},
		{name: "email not set up", err: service.ErrReplyEmailPreviewUnavailable, want: http.StatusConflict},
		{name: "other errors are hidden", err: errors.New("db password=secret"), want: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			writeReplyEmailError(rec, tt.err)
			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d", rec.Code, tt.want)
			}
			if body := rec.Body.String(); tt.want == http.StatusInternalServerError && (len(body) == 0 || strings.Contains(body, "secret")) {
				t.Errorf("body = %q, must be a safe message", body)
			}
		})
	}
}
