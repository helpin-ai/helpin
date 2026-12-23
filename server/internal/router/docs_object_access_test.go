package router

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/auth"
	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/handler"
	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/service"
	"github.com/helpin-ai/helpin/server/internal/storage"
)

const (
	docsWSA        = "a0000000-0000-0000-0000-000000000001"
	docsWSB        = "b0000000-0000-0000-0000-000000000001"
	docsTeam       = "c0000000-0000-0000-0000-000000000001"
	docsSpaceA     = "a1000000-0000-0000-0000-000000000001"
	docsSpaceTeam  = "a1000000-0000-0000-0000-000000000002"
	docsSpaceB     = "b1000000-0000-0000-0000-000000000001"
	docsDocA       = "a2000000-0000-0000-0000-000000000001"
	docsDocTeam    = "a2000000-0000-0000-0000-000000000002"
	docsDocB       = "b2000000-0000-0000-0000-000000000001"
	docsCollB      = "b3000000-0000-0000-0000-000000000001"
	docsShareA     = "share-token-a"
	docsShareB     = "share-token-b"
	docsTitleB     = "Workspace B secret"
	docsRouteAlice = "alice" // member of A, not on the team
	docsRouteBob   = "bob"   // member of A, on the team that owns the team_only space
)

// docsAccessMemberRepo: alice and bob are members of workspace A only; bob is
// on docsTeam.
type docsAccessMemberRepo struct{}

func (docsAccessMemberRepo) GetMembership(_ context.Context, workspace, user string) (*authorization.MemberInfo, error) {
	if workspace != docsWSA {
		return nil, nil
	}
	return &authorization.MemberInfo{ID: user, Role: "member", Status: "active"}, nil
}

func (docsAccessMemberRepo) GetTeamMemberships(_ context.Context, memberID string) ([]authorization.TeamRole, error) {
	if memberID == docsRouteBob {
		return []authorization.TeamRole{{TeamID: docsTeam, Role: "member"}}, nil
	}
	return nil, nil
}

func setupDocsAccessRouter(t *testing.T) (http.Handler, *auth.JWTManager, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:docs-object-access-%d?mode=memory&cache=shared", time.Now().UnixNano())), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`CREATE TABLE docs_spaces (id TEXT PRIMARY KEY, workspace_id TEXT NOT NULL, team_id TEXT, name TEXT NOT NULL DEFAULT '', slug TEXT NOT NULL DEFAULT '', icon TEXT, visibility TEXT NOT NULL DEFAULT 'workspace_wide', type TEXT NOT NULL DEFAULT 'internal', helpcenter_audience TEXT NOT NULL DEFAULT 'public', default_review_days INTEGER, is_system BOOLEAN NOT NULL DEFAULT 0, position INTEGER NOT NULL DEFAULT 0, created_by TEXT NOT NULL DEFAULT '', created_at DATETIME, updated_at DATETIME, deleted_at DATETIME)`,
		`CREATE TABLE docs_space_teams (space_id TEXT, team_id TEXT, created_at DATETIME)`,
		`CREATE TABLE docs_collections (id TEXT PRIMARY KEY, space_id TEXT NOT NULL, workspace_id TEXT NOT NULL, parent_collection_id TEXT, depth INTEGER NOT NULL DEFAULT 0, name TEXT NOT NULL DEFAULT '', public_id TEXT NOT NULL DEFAULT '', slug TEXT NOT NULL DEFAULT '', description TEXT, icon TEXT, position INTEGER NOT NULL DEFAULT 0, sort_key TEXT NOT NULL DEFAULT '~', created_by TEXT NOT NULL DEFAULT '', created_at DATETIME, updated_at DATETIME, deleted_at DATETIME)`,
		`CREATE TABLE docs_documents (id TEXT PRIMARY KEY, workspace_id TEXT NOT NULL, space_id TEXT NOT NULL DEFAULT '', collection_id TEXT, title TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'draft', visibility TEXT NOT NULL DEFAULT 'workspace_wide', owner_id TEXT, team_id TEXT, template_key TEXT, excerpt TEXT, icon TEXT, tags TEXT, position INTEGER NOT NULL DEFAULT 0, sort_key TEXT NOT NULL DEFAULT '~', is_pinned BOOLEAN NOT NULL DEFAULT 0, is_publicly_shared BOOLEAN NOT NULL DEFAULT 0, share_token TEXT, is_locked BOOLEAN NOT NULL DEFAULT 0, locked_by TEXT, last_reviewed_at DATETIME, next_review_at DATETIME, published_at DATETIME, created_by TEXT NOT NULL DEFAULT '', created_at DATETIME, updated_at DATETIME, deleted_at DATETIME)`,
		`CREATE TABLE docs_change_proposals (workspace_id TEXT, document_id TEXT, status TEXT)`,
		`CREATE TABLE docs_helpcenter_articles (id TEXT PRIMARY KEY, document_id TEXT)`,
		`INSERT INTO docs_spaces (id, workspace_id, visibility) VALUES
			('` + docsSpaceA + `', '` + docsWSA + `', 'workspace_wide'),
			('` + docsSpaceTeam + `', '` + docsWSA + `', 'team_only'),
			('` + docsSpaceB + `', '` + docsWSB + `', 'workspace_wide')`,
		`INSERT INTO docs_space_teams (space_id, team_id) VALUES ('` + docsSpaceTeam + `', '` + docsTeam + `')`,
		`INSERT INTO docs_collections (id, space_id, workspace_id, name) VALUES ('` + docsCollB + `', '` + docsSpaceB + `', '` + docsWSB + `', 'B collection')`,
		`INSERT INTO docs_documents (id, workspace_id, space_id, title, status, is_publicly_shared, share_token) VALUES
			('` + docsDocA + `', '` + docsWSA + `', '` + docsSpaceA + `', 'A doc', 'published', 1, '` + docsShareA + `'),
			('` + docsDocTeam + `', '` + docsWSA + `', '` + docsSpaceTeam + `', 'Team doc', 'published', 0, NULL),
			('` + docsDocB + `', '` + docsWSB + `', '` + docsSpaceB + `', '` + docsTitleB + `', 'published', 1, '` + docsShareB + `')`,
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatalf("schema: %v\n%s", err, stmt)
		}
	}

	spaceRepo := repository.NewDocsSpaceRepository(db)
	collectionRepo := repository.NewDocsCollectionRepository(db)
	docRepo := repository.NewDocsDocumentRepository(db)
	docs := handler.NewDocsHandler(
		service.NewDocsSpaceService(spaceRepo, nil),
		service.NewDocsCollectionService(collectionRepo, spaceRepo, nil, false),
		service.NewDocsDocumentService(docRepo, spaceRepo, nil, false),
		nil, nil, nil, nil, nil, nil, nil,
		service.NewDocsHelpcenterService(repository.NewDocsHelpcenterRepository(db), nil, docRepo, nil, spaceRepo, collectionRepo, nil, nil, nil),
		nil, service.NewDocsSearchService(repository.NewDocsSearchRepository(db)), nil, nil, nil, nil, nil, nil, nil,
	)
	jwt := auth.NewJWTManager("test-secret")
	authz := authorization.NewAuthzService(nil, docsAccessMemberRepo{}, nil)
	files := service.NewPMAttachmentService(repository.NewPMAttachmentRepository(db), &routeAttachmentStore{}, nil)
	return New(Handlers{Docs: docs, PMAttachment: handler.NewPMAttachmentHandler(files, service.NewDocsSpaceService(spaceRepo, nil), authz)}, jwt, authz, nil, nil), jwt, db
}

func docsAccessRequest(t *testing.T, router http.Handler, jwt *auth.JWTManager, user, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return docsAccessServe(t, router, jwt, user, httptest.NewRequest(method, path, strings.NewReader(body)))
}

func docsAccessServe(t *testing.T, router http.Handler, jwt *auth.JWTManager, user string, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	token, _, err := jwt.GenerateTokenPair(user, user+"@example.com", false)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Workspace-ID", docsWSA)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// A member of workspace A selects A but names objects from workspace B.
func TestDocsRoutesHideOtherWorkspaceObjects(t *testing.T) {
	router, jwt, db := setupDocsAccessRouter(t)
	for _, tc := range []struct {
		method, path, body string
		want               int
	}{
		{http.MethodGet, "/api/docs/documents/" + docsDocA, "", http.StatusOK}, // control
		{http.MethodGet, "/api/docs/documents/" + docsDocB, "", http.StatusNotFound},
		{http.MethodPatch, "/api/docs/documents/" + docsDocB, `{"title":"pwned"}`, http.StatusNotFound},
		{http.MethodGet, "/api/docs/documents/" + docsDocB + "/comments", "", http.StatusNotFound},
		{http.MethodPost, "/api/docs/documents/" + docsDocB + "/change-proposals/resolve", `{"action":"accept","proposal_ids":["a","b"]}`, http.StatusNotFound},
		{http.MethodPost, "/api/docs/documents/" + docsDocB + "/toggle-share", `{"is_publicly_shared":false}`, http.StatusNotFound},
		{http.MethodGet, "/api/docs/spaces/" + docsSpaceB, "", http.StatusNotFound},
		{http.MethodPatch, "/api/docs/spaces/" + docsSpaceB, `{"name":"pwned"}`, http.StatusNotFound},
		{http.MethodGet, "/api/docs/spaces/" + docsSpaceB + "/collections", "", http.StatusNotFound},
		{http.MethodGet, "/api/docs/collections/" + docsCollB + "/delete-impact", "", http.StatusNotFound},
		{http.MethodPatch, "/api/docs/collections/" + docsCollB, `{"name":"pwned"}`, http.StatusNotFound},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			rec := docsAccessRequest(t, router, jwt, docsRouteAlice, tc.method, tc.path, tc.body)
			if rec.Code != tc.want {
				t.Fatalf("status %d, want %d: %s", rec.Code, tc.want, rec.Body.String())
			}
			if tc.want == http.StatusNotFound && strings.Contains(rec.Body.String(), docsShareB) {
				t.Fatalf("404 body leaks the share token: %s", rec.Body.String())
			}
		})
	}
	var title string
	if err := db.Raw(`SELECT title FROM docs_documents WHERE id = ?`, docsDocB).Scan(&title).Error; err != nil || title != docsTitleB {
		t.Fatalf("workspace B document changed: title=%q err=%v", title, err)
	}

	// The header picks the workspace the role was checked in; ?workspace_id must not override it.
	rec := docsAccessRequest(t, router, jwt, docsRouteAlice, http.MethodGet, "/api/docs/collections?workspace_id="+docsWSB, "")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), docsCollB) {
		t.Fatalf("collections list = %d %s, want 200 without workspace B's collection", rec.Code, rec.Body.String())
	}
}

func TestDocsTeamOnlySpaceDocumentNeedsTeamMembership(t *testing.T) {
	router, jwt, _ := setupDocsAccessRouter(t)
	path := "/api/docs/documents/" + docsDocTeam
	if rec := docsAccessRequest(t, router, jwt, docsRouteAlice, http.MethodGet, path, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("non-member: status %d, want 404: %s", rec.Code, rec.Body.String())
	}
	if rec := docsAccessRequest(t, router, jwt, docsRouteAlice, http.MethodPatch, path, `{"title":"x"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("non-member write: status %d, want 404: %s", rec.Code, rec.Body.String())
	}
	if rec := docsAccessRequest(t, router, jwt, docsRouteBob, http.MethodGet, path, ""); rec.Code != http.StatusOK {
		t.Fatalf("team member: status %d, want 200: %s", rec.Code, rec.Body.String())
	}

	if rec := docsAccessRequest(t, router, jwt, docsRouteAlice, http.MethodGet, "/api/docs/documents", ""); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), docsDocTeam) || !strings.Contains(rec.Body.String(), docsDocA) {
		t.Fatalf("non-member list = %d %s, want A doc without the team doc", rec.Code, rec.Body.String())
	}
	if rec := docsAccessRequest(t, router, jwt, docsRouteBob, http.MethodGet, "/api/docs/documents", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), docsDocTeam) {
		t.Fatalf("team member list = %d %s, want the team doc", rec.Code, rec.Body.String())
	}
}

func TestDocsShareTokenHiddenFromViewAsSession(t *testing.T) {
	router, jwt, _ := setupDocsAccessRouter(t)
	for _, path := range []string{"/api/docs/documents/" + docsDocA, "/api/docs/documents"} {
		if rec := docsAccessRequest(t, router, jwt, docsRouteAlice, http.MethodGet, path, ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), docsShareA) {
			t.Fatalf("own session %s = %d %s, want the share token", path, rec.Code, rec.Body.String())
		}
		// RequireAuth sets this marker for view-as tokens (its session check is
		// tested in middleware); set it directly to test only the redaction.
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req = req.WithContext(middleware.WithImpersonation(req.Context(), middleware.ImpersonationInfo{SessionID: "session-1", ActorID: "operator-1"}))
		rec := docsAccessServe(t, router, jwt, docsRouteAlice, req)
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), docsShareA) || !strings.Contains(rec.Body.String(), docsDocA) {
			t.Fatalf("view-as %s = %d %s, want the document without its share token", path, rec.Code, rec.Body.String())
		}
	}
}

func TestDocsWritesCheckDestination(t *testing.T) {
	router, jwt, _ := setupDocsAccessRouter(t)
	for _, path := range []string{"/api/docs/documents", "/api/docs/documents/" + docsDocA + "/move"} {
		for _, body := range []string{
			`{"space_id":"` + docsSpaceTeam + `","title":"draft"}`,
			`{"space_id":"` + docsSpaceA + `","collection_id":"` + docsCollB + `","title":"draft"}`,
		} {
			rec := docsAccessRequest(t, router, jwt, docsRouteAlice, http.MethodPost, path, body)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("%s: got %d %s", path, rec.Code, rec.Body)
			}
		}
	}
}

func TestDocsSearchNoAccessibleSpaces(t *testing.T) {
	router, jwt, db := setupDocsAccessRouter(t)
	if err := db.Exec("UPDATE docs_spaces SET deleted_at = CURRENT_TIMESTAMP WHERE id = ?", docsSpaceA).Error; err != nil {
		t.Fatal(err)
	}
	rec := docsAccessRequest(t, router, jwt, docsRouteAlice, http.MethodGet, "/api/docs/search?q=team", "")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("expected empty search results, got %d %s", rec.Code, rec.Body)
	}
}

type routeAttachmentStore struct{ *storage.S3Client }

func (*routeAttachmentStore) HasPublicURL() bool { return false }
func (*routeAttachmentStore) GeneratePresignedGetURL(string, string) (string, error) {
	return "https://storage.example/download", nil
}
func (*routeAttachmentStore) GeneratePresignedInlineGetURL(string) (string, error) {
	return "https://storage.example/inline", nil
}
func (*routeAttachmentStore) GetObject(context.Context, string) ([]byte, error) {
	return []byte("file bytes"), nil
}

func TestPrivateAttachmentReads(t *testing.T) {
	router, jwt, db := setupDocsAccessRouter(t)
	if err := db.Exec("CREATE TABLE pm_attachments (id TEXT PRIMARY KEY, workspace_id TEXT, entity_type TEXT, entity_id TEXT, uploaded_by_id TEXT, content_type TEXT,storage_key TEXT,is_uploaded BOOLEAN,created_at DATETIME)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE pm_tasks (id TEXT PRIMARY KEY, workspace_id TEXT, team_id TEXT)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO pm_tasks VALUES ('task-a',?,?),('task-b',?,?)", docsWSA, docsTeam, docsWSB, docsTeam).Error; err != nil {
		t.Fatal(err)
	}
	for _, a := range []struct{ id, ws, kind, parent string }{
		{"allowed", docsWSA, "editor_upload", docsDocA},
		{"team", docsWSA, "editor_upload", docsDocTeam},
		{"foreign", docsWSB, "editor_upload", docsDocB},
		{"mismatched", docsWSB, "editor_upload", docsDocA},
		{"draft", docsWSA, "editor_upload", docsWSA},
		{"task-file", docsWSA, "task", "task-a"},
		{"wrong-parent", docsWSA, "task", "task-b"},
	} {
		if err := db.Exec("INSERT INTO pm_attachments VALUES (?,?,?,?,?,'image/png','private',true,CURRENT_TIMESTAMP)", a.id, a.ws, a.kind, a.parent, docsRouteBob).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		id, user string
		want     int
	}{
		{"allowed", docsRouteAlice, 200},
		{"team", docsRouteAlice, 404},
		{"team", docsRouteBob, 200},
		{"foreign", docsRouteAlice, 404},
		{"mismatched", docsRouteAlice, 404},
		{"draft", docsRouteAlice, 404},
		{"draft", docsRouteBob, 200},
		{"task-file", docsRouteAlice, 404},
		{"task-file", docsRouteBob, 200},
		{"wrong-parent", docsRouteBob, 404},
	} {
		path := "/api/pm/attachments/" + tc.id + "/content?proxy=1"
		resp := docsAccessRequest(t, router, jwt, tc.user, "GET", path, "")
		if resp.Code != tc.want || (tc.want == 200 && resp.Body.String() != "file bytes") {
			t.Fatalf("%s %s: %d %q", tc.user, path, resp.Code, resp.Body.String())
		}
	}
	list := docsAccessRequest(t, router, jwt, docsRouteAlice, "GET", "/api/pm/attachments?entity_type=editor_upload&entity_id="+docsDocA, "")
	if list.Code != 200 || !strings.Contains(list.Body.String(), "allowed") || strings.Contains(list.Body.String(), "mismatched") {
		t.Fatalf("workspace list: %d %s", list.Code, list.Body.String())
	}
	path := "/api/pm/attachments/allowed/content"
	req := httptest.NewRequest("GET", path, nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatalf("anonymous embedded image: %d", rec.Code)
	}
	token, _, err := jwt.GenerateTokenPair(docsRouteAlice, "alice@example.test", false)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: "helpin_access_token", Value: token})
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != 302 || rec.Header().Get("Location") != "https://storage.example/inline" {
		t.Fatalf("authenticated embedded image: %d %s", rec.Code, rec.Body.String())
	}
	view, _, err := jwt.GenerateImpersonationToken(docsRouteAlice, "alice@example.test", "view", "operator", time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	active := true
	middleware.SetImpersonationSessionCheck(func(context.Context, *auth.Claims) (bool, error) { return active, nil })
	t.Cleanup(func() { middleware.SetImpersonationSessionCheck(nil) })
	for _, active = range []bool{true, false} {
		for _, file := range []string{path, path + "?proxy=1", "/api/crm/email/attachments/file/download", "/api/pm/attachments?entity_type=editor_upload&entity_id=" + docsDocA} {
			req := httptest.NewRequest("GET", file, nil)
			req.Header.Set("Authorization", "Bearer "+view)
			req.Header.Set("X-Workspace-ID", docsWSA)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			want := 403
			if strings.Contains(file, "?entity_type=") {
				want = 401
				if active {
					want = 200
				}
			}
			if rec.Code != want || rec.Header().Get("Location") != "" || strings.Contains(rec.Body.String(), "storage.example") || strings.Contains(rec.Body.String(), `"private"`) {
				t.Fatalf("view-as active=%v %s: %d %s", active, file, rec.Code, rec.Body.String())
			}
		}
	}
}
