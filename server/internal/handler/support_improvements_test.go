package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/auth"
	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestSupportImprovementsReviewer(t *testing.T) {
	const actor = "reviewer-id"
	const email = "reviewer@example.org"
	verified := time.Now()
	for _, tc := range []struct {
		name, sessionID, sessionEmail, accountEmail string
		verified, impersonating, allowed            bool
	}{
		{"verified reviewer", actor, "Reviewer@example.org", email, true, false, true},
		{"different account with same email", "another-id", email, email, true, false, false},
		{"different signed email", actor, "other@example.org", email, true, false, false},
		{"changed account email", actor, email, "other@example.org", true, false, false},
		{"unverified", actor, email, email, false, false, false},
		{"impersonation", actor, email, email, true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claims := &auth.Claims{}
			if tc.impersonating {
				claims.ImpersonationID = "session"
			}
			ctx := middleware.WithClaims(middleware.WithUserEmail(middleware.WithUserID(context.Background(), tc.sessionID), tc.sessionEmail), claims)
			access := NewSupportImprovementsAccess(func(_ context.Context, id string) (*model.User, error) {
				if id != actor {
					t.Fatal("unexpected account lookup")
				}
				user := &model.User{ID: id, Email: tc.accountEmail}
				if tc.verified {
					user.EmailVerifiedAt = &verified
				}
				return user, nil
			})
			if access.Allows(ctx) {
				t.Fatal("production pilot accepted a fixture account")
			}
			access.reviewerFingerprint = reviewerFingerprint(actor, email)
			w := httptest.NewRecorder()
			access.Require(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })).
				ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx))
			want := http.StatusNotFound
			if tc.allowed {
				want = http.StatusNoContent
			}
			if w.Code != want || access.Allows(ctx) != tc.allowed {
				t.Errorf("status %d, want %d", w.Code, want)
			}
		})
	}
}
