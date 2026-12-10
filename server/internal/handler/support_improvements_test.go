package handler

import (
	"context"
	"github.com/helpin-ai/helpin/server/internal/auth"
	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/model"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSupportImprovementsReviewer(t *testing.T) {
	verified := time.Now()
	for _, tc := range []struct {
		name, config, sessionEmail, accountEmail string
		verified, impersonating, allowed         bool
	}{
		{"verified reviewer", "reviewer@example.org", "Reviewer@example.org", "reviewer@example.org", true, false, true},
		{"disabled", "", "reviewer@example.org", "reviewer@example.org", true, false, false},
		{"another user", "reviewer@example.org", "else@example.org", "else@example.org", true, false, false},
		{"changed email", "reviewer@example.org", "reviewer@example.org", "else@example.org", true, false, false},
		{"unverified", "reviewer@example.org", "reviewer@example.org", "reviewer@example.org", false, false, false},
		{"impersonation", "reviewer@example.org", "reviewer@example.org", "reviewer@example.org", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claims := &auth.Claims{}
			if tc.impersonating {
				claims.ImpersonationID = "session"
			}
			ctx := middleware.WithClaims(middleware.WithUserEmail(middleware.WithUserID(context.Background(), "actor"), tc.sessionEmail), claims)
			access := SupportImprovementsAccess{ReviewerEmail: tc.config, LookupUser: func(_ context.Context, id string) (*model.User, error) {
				if id != "actor" {
					t.Fatal("lookup did not use authenticated id")
				}
				user := &model.User{Email: tc.accountEmail}
				if tc.verified {
					user.EmailVerifiedAt = &verified
				}
				return user, nil
			}}
			w := httptest.NewRecorder()
			access.Require(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })).ServeHTTP(w, httptest.NewRequest("GET", "/", nil).WithContext(ctx))
			want := 404
			if tc.allowed {
				want = 204
			}
			if w.Code != want || access.Allows(ctx) != tc.allowed {
				t.Errorf("status %d, want %d", w.Code, want)
			}
		})
	}
}
