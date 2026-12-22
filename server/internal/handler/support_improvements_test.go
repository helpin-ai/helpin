package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/helpin-ai/helpin/server/internal/auth"
	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/service"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newImprovementDecisionHandler(t *testing.T) (*gorm.DB, *SupportCoverageHandler) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TABLE support_coverage_gaps (id TEXT PRIMARY KEY, workspace_id TEXT, status TEXT, metadata TEXT, issue_resolved BOOLEAN, closed_at DATETIME, closed_evidence_count INTEGER, status_changed_by TEXT, status_changed_at DATETIME, updated_at DATETIME, rejection_reason TEXT, result_document_id TEXT, last_seen_at DATETIME);
		CREATE TABLE support_gap_evidence (workspace_id TEXT,gap_id TEXT,conversation_id TEXT,created_at DATETIME);
		CREATE TABLE support_conversations (id TEXT,workspace_id TEXT,status TEXT,merged_into_id TEXT);
		INSERT INTO support_coverage_gaps (id,workspace_id,status,metadata) VALUES ('d12315df-b80d-4847-b34d-14678ef074bf','w','open',CAST('{}' AS BLOB));`).Error; err != nil {
		t.Fatal(err)
	}
	return db, NewSupportCoverageHandler(service.NewSupportCoverageService(repository.NewSupportCoverageRepository(db)), nil, nil, nil)
}

func TestSupportImprovementsIgnoreAndRestore(t *testing.T) {
	const id = "d12315df-b80d-4847-b34d-14678ef074bf"
	db, h := newImprovementDecisionHandler(t)
	router := chi.NewRouter()
	router.With(h.RequireImprovementSource).Put("/{gapId}/ignore", h.IgnoreImprovement)
	router.With(h.RequireImprovementSource).Delete("/{gapId}/ignore", h.RestoreImprovement(model.SupportCoverageGapStatusRejected))
	call := func(workspace, method, body string, want int) {
		t.Helper()
		ctx := middleware.WithWorkspaceID(middleware.WithUserID(context.Background(), "u"), workspace)
		ctx = authorization.WithActor(ctx, &authorization.Actor{WorkspaceID: workspace, WorkspaceMemberID: "member", UserID: "u", Role: model.RoleOwner})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(method, "/"+id+"/ignore", strings.NewReader(body)).WithContext(ctx))
		if w.Code != want {
			t.Fatalf("%s expected %d, got %d: %s", method, want, w.Code, w.Body)
		}
	}
	call("other", "PUT", "{}", 404)
	call("w", "PUT", `{"reason":"`+strings.Repeat("x", 501)+`"}`, 400)
	call("w", "PUT", `{"reason":"  Always transfer to billing  "}`, 204)
	var reason string
	if err := db.Raw("SELECT rejection_reason FROM support_coverage_gaps WHERE status='rejected' AND issue_resolved=false").Scan(&reason).Error; err != nil || reason != "Always transfer to billing" {
		t.Fatalf("reason %q: %v", reason, err)
	}
	call("w", "PUT", "{}", 409)
	call("other", "DELETE", "", 404)
	call("w", "DELETE", "", 204)
	call("w", "DELETE", "", 409)
	call("w", "PUT", "{}", 204)
	if err := db.Exec("INSERT INTO support_gap_evidence (workspace_id,gap_id,conversation_id) VALUES ('w',?,'unavailable')", id).Error; err != nil {
		t.Fatal(err)
	}
	call("w", "DELETE", "", 404)
}

func TestSupportImprovementsLegacyStatusAndEditorHandoff(t *testing.T) {
	const path = "/d12315df-b80d-4847-b34d-14678ef074bf"
	db, h := newImprovementDecisionHandler(t)
	if err := db.Exec(`CREATE TABLE docs_documents (id TEXT PRIMARY KEY, workspace_id TEXT, deleted_at DATETIME);
		CREATE TABLE support_coverage_gap_articles (id TEXT PRIMARY KEY, workspace_id TEXT, gap_id TEXT, document_id TEXT, created_at DATETIME, UNIQUE(gap_id, document_id));
		INSERT INTO docs_documents VALUES ('doc','w',NULL),('foreign','w2',NULL);`).Error; err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	router.Post("/{gapId}/add", h.AddDocumentToGap)
	router.Post("/{gapId}/status", h.UpdateGapStatus)
	ctx := middleware.WithWorkspaceID(middleware.WithUserID(context.Background(), "reviewer"), "w")
	post := func(route, body string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path+route, strings.NewReader(body)).WithContext(ctx))
		if w.Code != want {
			t.Fatalf("%s %s: expected %d, got %d: %s", route, body, want, w.Code, w.Body)
		}
	}
	check := func(status string, reviewed bool) {
		t.Helper()
		var gap model.SupportCoverageGap
		if err := db.Take(&gap).Error; err != nil {
			t.Fatal(err)
		}
		if gap.Status != status || (gap.ClosedAt != nil) != (status != "open") ||
			(gap.IssueResolved != nil) != reviewed || (reviewed && *gap.IssueResolved != (status == "done")) ||
			(gap.RejectionReason != nil) != (status == "rejected") || gap.ResultDocumentID != nil {
			t.Fatalf("unexpected decision: %+v", gap)
		}
	}
	const draft = `{"route":"update_article","target_document_id":"doc"}`
	post("/add", `{"target_document_id":"foreign"}`, 404)
	post("/add", draft, 200)
	post("/add", draft, 200)
	check("open", false)
	var links int64
	if err := db.Table("support_coverage_gap_articles").Count(&links).Error; err != nil || links != 1 {
		t.Fatalf("expected one linked draft, got %d (%v)", links, err)
	}
	post("/status", `{"status":"merged"}`, 400)
	post("/status", `{"status":"done","issue_resolved":false}`, 400)
	post("/status", `{"status":"rejected","issue_resolved":true}`, 400)
	post("/status", `{"status":"rejected","from_status":"done"}`, 409)
	check("open", false)
	post("/status", `{"status":"done","from_status":"open"}`, 200)
	post("/add", draft, 409)
	post("/status", `{"status":"open"}`, 409)
	post("/status", `{"status":"open","from_status":"rejected"}`, 409)
	check("done", true)
	post("/status", `{"status":"open","from_status":"done"}`, 200)
	post("/status", `{"status":"rejected","from_status":"open","rejection_reason":"Billing"}`, 200)
	post("/status", `{"status":"open","from_status":"done"}`, 409)
	post("/status", `{"status":"done","from_status":"open"}`, 409)
	check("rejected", true)
	post("/status", `{"status":"open","from_status":"rejected"}`, 200)
	check("open", true)
}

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

func TestImprovementFilters(t *testing.T) {
	v := url.Values{"view": {"resolved"}, "q": {"  100%_  "}, "work": {"review", "done", "review"}, "category": {"knowledge", "bug"}, "page": {"2"}, "sort": {"newest"}}
	f, ok := parseImprovementFilter(v)
	if !ok || f.Search != "100%_" || f.View != "resolved" || f.Sort != "newest" || f.Page != 2 || !slices.Equal(f.Work, []string{"review", "done"}) || !slices.Equal(f.Categories, []string{"knowledge", "bug"}) {
		t.Fatalf("filter: %+v", f)
	}
	for k, values := range map[string][]string{"q": {strings.Repeat("x", 201), "bad\x00"}, "page": {"0", "-1", "1000001", "2.1"}, "sort": {"desc;"}, "work": {"ignored"}, "category": {"unknown"}} {
		for _, value := range values {
			if _, ok := parseImprovementFilter(url.Values{k: {value}}); ok {
				t.Errorf("accepted invalid %s", k)
			}
		}
	}
}
func TestImprovementRebuildAccess(t *testing.T) {
	db, h := newImprovementDecisionHandler(t)
	if err := db.AutoMigrate(&model.ImprovementRebuild{}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		role, body string
		scoped     bool
		want       int
	}{
		{model.RoleOwner, "", false, 200},
		{model.RoleAdmin, "", false, 200},
		{"member", "", false, 404},
		{"member", `{"action":"start"}`, false, 404},
		{model.RoleOwner, `{"action":"start"}`, true, 404},
		{model.RoleAdmin, `{"action":"apply"}`, false, 400},
		{model.RoleAdmin, `{"action":"start","workspace_id":"another"}`, false, 400},
		{model.RoleOwner, `{"action":"apply","id":"a49c13cb-3a4c-4c17-bc63-0ac9042dbedd","generation":2}{}`, false, 400},
	} {
		ctx := middleware.WithWorkspaceID(middleware.WithUserID(context.Background(), "u"), "w")
		ctx = authorization.WithActor(ctx, &authorization.Actor{WorkspaceID: "w", WorkspaceMemberID: "m", UserID: "u", Role: tc.role})
		if tc.scoped {
			ctx = authorization.WithSupportAgentScope(ctx, authorization.SupportAgentScope{WorkspaceID: "w", AgentID: "scoped-agent"})
		}
		method := "GET"
		if tc.body != "" {
			method = "POST"
		}
		response := httptest.NewRecorder()
		h.RebuildImprovements(response, httptest.NewRequest(method, "/rebuild", strings.NewReader(tc.body)).WithContext(ctx))
		if response.Code != tc.want || response.Header().Get("Cache-Control") != "private, no-store" {
			t.Errorf("case %+v returned %d %s", tc, response.Code, response.Body.String())
		}
	}
}
