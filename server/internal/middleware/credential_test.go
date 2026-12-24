package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/helpin-ai/helpin/server/internal/auth"
)

func TestCredentialRecentAuthentication(t *testing.T) {
	mgr := auth.NewJWTManager("test-only")
	lookup := func(context.Context, string) (AccountStatus, error) {
		return AccountStatus{Exists: true, TOTPVerified: true}, nil
	}
	success := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	handler := RequireAuth(mgr)(RequireActiveAccount(lookup, 0)(RequireRecentAuthentication(success)))
	now := time.Now()
	for _, tc := range []struct {
		name string
		when *jwt.NumericDate
		mfa  bool
		want int
	}{
		{"fresh", jwt.NewNumericDate(now), true, 204},
		{"missing second factor", jwt.NewNumericDate(now), false, 403},
		{"refreshed after deadline", jwt.NewNumericDate(now.Add(-11 * time.Minute)), true, 403},
		{"legacy refresh", nil, true, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			access, _, err := mgr.GenerateTokenPair("user", "owner@example.com", false, auth.WithOriginalAuthTime(tc.when), auth.WithMFASatisfied(tc.mfa))
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "/", nil)
			req.Header.Set("Authorization", "Bearer "+access)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status %d, want %d", w.Code, tc.want)
			}
		})
	}
}

func TestEventServiceCredentialIsolation(t *testing.T) {
	t.Setenv("INTERNAL_API_SECRET", "other-service")
	t.Setenv("EVENTS_INTERNAL_API_SECRET", "capture")
	handler := RequireEventsAPISecret(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	check := func(value string, want int) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer "+value)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("status %d, want %d", w.Code, want)
		}
	}
	check("other-service", 401)
	check("capture", 204)
	t.Setenv("EVENTS_INTERNAL_API_SECRET", "")
	check("other-service", 503)
}
