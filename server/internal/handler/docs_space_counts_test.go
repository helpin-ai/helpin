package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/service"
)

func setupDocsSpaceCounts(t *testing.T) (*DocsHandler, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Error(err)
		}
	})
	for _, stmt := range []string{
		`CREATE TABLE docs_spaces (id TEXT PRIMARY KEY, workspace_id TEXT, visibility TEXT,
			position INTEGER, created_at DATETIME, deleted_at DATETIME)`,
		`CREATE TABLE docs_space_teams (space_id TEXT, team_id TEXT)`,
		`CREATE TABLE docs_documents (id TEXT PRIMARY KEY, workspace_id TEXT, space_id TEXT,
			status TEXT, created_by TEXT, deleted_at DATETIME, collection_id TEXT,
			position INTEGER, created_at DATETIME)`,
		`CREATE TABLE docs_change_proposals (workspace_id TEXT, document_id TEXT, status TEXT)`,
		`INSERT INTO docs_spaces VALUES
			('shared','ws','workspace_wide',0,NULL,NULL), ('empty','ws','workspace_wide',1,NULL,NULL),
			('team','ws','team_only',2,NULL,NULL), ('other','ws2','workspace_wide',3,NULL,NULL),
			('deleted','ws','workspace_wide',4,NULL,CURRENT_TIMESTAMP)`,
		`INSERT INTO docs_space_teams VALUES ('team','red'), ('team','blue')`,
		`INSERT INTO docs_documents (id,workspace_id,space_id,status,created_by,deleted_at) VALUES
			('live','ws','shared','published','bob',NULL), ('own','ws','shared','draft','alice',NULL),
			('private','ws','shared','draft','bob',NULL), ('old','ws','shared','archived','alice',NULL),
			('gone','ws','shared','published','alice',CURRENT_TIMESTAMP),
			('foreign','ws2','shared','published','alice',NULL), ('restricted','ws','team','published','bob',NULL)`,
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	spaces := repository.NewDocsSpaceRepository(db)
	return &DocsHandler{
		spaceSvc:    service.NewDocsSpaceService(spaces, nil),
		documentSvc: service.NewDocsDocumentService(repository.NewDocsDocumentRepository(db), spaces, nil, false),
	}, db
}

func TestDocsSpaceCountsMatchVisibleDocuments(t *testing.T) {
	h, _ := setupDocsSpaceCounts(t)
	for _, tt := range []struct {
		name  string
		role  string
		teams []authorization.TeamRole
		want  map[string]int
	}{
		{name: "member", role: "member", want: map[string]int{"shared": 2, "empty": 0}},
		{name: "team member", role: "member", teams: []authorization.TeamRole{{TeamID: "red"}},
			want: map[string]int{"shared": 2, "empty": 0, "team": 1}},
		{name: "owner", role: "owner", want: map[string]int{"shared": 3, "empty": 0, "team": 1}},
		{name: "admin", role: "admin", want: map[string]int{"shared": 3, "empty": 0, "team": 1}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := middleware.WithUserID(middleware.WithWorkspaceID(t.Context(), "ws"), "alice")
			ctx = authorization.WithActor(ctx, &authorization.Actor{
				UserID: "alice", WorkspaceID: "ws", Role: tt.role, TeamMemberships: tt.teams,
			})
			get := func(handler http.HandlerFunc, path string, out any) {
				t.Helper()
				rec := httptest.NewRecorder()
				handler(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil))
				if rec.Code != http.StatusOK {
					t.Fatalf("%s returned %d: %s", path, rec.Code, rec.Body.String())
				}
				if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
					t.Fatal(err)
				}
			}
			var spaces []struct {
				ID    string `json:"id"`
				Count *int   `json:"document_count"`
			}
			get(h.ListSpaces, "/api/docs/spaces", &spaces)
			if len(spaces) != len(tt.want) {
				t.Fatalf("got %d spaces, want %d", len(spaces), len(tt.want))
			}
			for _, space := range spaces {
				want, ok := tt.want[space.ID]
				if !ok || space.Count == nil {
					t.Fatalf("unexpected space or missing count for %q", space.ID)
				}
				var docs []model.DocsDocument
				get(h.ListDocuments, "/api/docs/documents?space_id="+space.ID, &docs)
				if *space.Count != want || *space.Count != len(docs) {
					t.Errorf("%s count = %d, list = %d, want %d", space.ID, *space.Count, len(docs), want)
				}
			}
		})
	}
}

func TestDocsSpaceCountsOmitted(t *testing.T) {
	for _, tt := range []struct {
		name        string
		workspaceID string
		wantIDs     []string
		failQuery   bool
	}{
		{name: "one visible space", workspaceID: "ws2", wantIDs: []string{"other"}},
		{name: "count unavailable", workspaceID: "ws", wantIDs: []string{"shared", "empty"}, failQuery: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h, db := setupDocsSpaceCounts(t)
			if tt.failQuery {
				if err := db.Exec("ALTER TABLE docs_documents RENAME TO unavailable").Error; err != nil {
					t.Fatal(err)
				}
			}
			ctx := middleware.WithUserID(middleware.WithWorkspaceID(t.Context(), tt.workspaceID), "alice")
			ctx = authorization.WithActor(ctx, &authorization.Actor{
				UserID: "alice", WorkspaceID: tt.workspaceID, Role: "member",
			})
			rec := httptest.NewRecorder()
			h.ListSpaces(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/docs/spaces", nil))
			var spaces []model.DocsSpaceWithTeams
			if err := json.Unmarshal(rec.Body.Bytes(), &spaces); err != nil {
				t.Fatal(err)
			}
			if rec.Code != http.StatusOK || len(spaces) != len(tt.wantIDs) {
				t.Fatalf("unexpected space list %d: %s", rec.Code, rec.Body.String())
			}
			for i, space := range spaces {
				if space.ID != tt.wantIDs[i] || space.DocumentCount != nil {
					t.Errorf("expected %q without a count, got %+v", tt.wantIDs[i], space)
				}
			}
		})
	}
}
