package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestDocsRedirectSource(t *testing.T) {
	db := setupDocsHelpcenterTranslationHandlerTestDB(t)
	h := newDocsHelpcenterPublicHandlerForTest(db)
	const ws = "ws-redirects"
	if err := db.Create(&model.DocsSpace{ID: "test-space", WorkspaceID: ws, Slug: "public", Name: "Public", Type: model.SpaceTypeExternalCapable, HelpcenterAudience: model.HelpcenterAudiencePublic, CreatedBy: "test"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.DocsCollection{ID: "collection", SpaceID: "test-space", WorkspaceID: ws, Slug: "docs", PublicID: "feedbeef", Name: "Docs", CreatedBy: "test"}).Error; err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ agent, source string }{
		{"Mozilla/5.0", "manual"},
		{"Helpin-CLI/1.0", "cli"},
	} {
		body := `{"source_path":"/` + tt.source + `","target_collection_slug":"docs"}`
		req := httptest.NewRequest(http.MethodPost, "/api/docs/redirects", strings.NewReader(body))
		req.Header.Set("User-Agent", tt.agent)
		rec := httptest.NewRecorder()
		h.CreateRedirect(rec, withWorkspaceAndRoute(req, ws, nil))
		if rec.Code != http.StatusCreated {
			t.Fatalf("create %s: %d %s", tt.source, rec.Code, rec.Body.String())
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/api/docs/redirects?source=cli", nil)
	rec := httptest.NewRecorder()
	h.ListRedirects(rec, withWorkspaceAndRoute(req, ws, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	var result model.DocsRedirectListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Total != 1 || len(result.Items) != 1 || result.Items[0].SourcePath != "/cli" ||
		result.Items[0].SourceSystem == nil || *result.Items[0].SourceSystem != "cli" {
		t.Errorf("unexpected filtered redirects: %s", rec.Body.String())
	}
}
