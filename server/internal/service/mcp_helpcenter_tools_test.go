package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestGetHelpCenterArticle(t *testing.T) {
	env, admin := setupMCPHelpcenterTest(t)
	admin.markLive()
	admin.article.HelpfulCount, admin.article.NotHelpfulCount, admin.article.ViewCount = 4, 1, 90
	result, err := env.run("get_help_center_article", `{"document_id":"document-1"}`)
	if err != nil {
		t.Fatalf("get_help_center_article error = %v", err)
	}
	data := result.Data.(map[string]any)
	feedback := data["feedback"].(map[string]int)
	if data["help_center_live"] != true || data["live_slug"] != "guide" || feedback["helpful"] != 4 || feedback["views"] != 90 {
		t.Fatalf("article data = %#v", data)
	}
}

func TestUpdateHelpCenterArticleMetadata(t *testing.T) {
	t.Run("keeps omitted fields and clears nulls", func(t *testing.T) {
		env, admin := setupMCPHelpcenterTest(t)
		_, err := env.run("update_help_center_article_metadata",
			`{"document_id":"document-1","og_title":"  Getting started  ","og_image_alt":null}`)
		if err != nil {
			t.Fatalf("update error = %v", err)
		}
		request := admin.metadataRequest
		if request.OGTitle == nil || *request.OGTitle != "Getting started" || request.OGDescription != nil ||
			request.OGImageAlt == nil || *request.OGImageAlt != "" {
			t.Fatalf("metadata request = %#v", request)
		}
	})
	t.Run("refuses a non-HTTPS image", func(t *testing.T) {
		env, _ := setupMCPHelpcenterTest(t)
		_, err := env.run("update_help_center_article_metadata",
			`{"document_id":"document-1","og_image_url":"http://example.com/a.png"}`)
		assertMCPToolErrorCode(t, err, MCPErrorCodeURLNotPublic)
	})
	t.Run("hides another workspace's document", func(t *testing.T) {
		env, admin := setupMCPHelpcenterTest(t)
		env.documents.documents["document-1"].WorkspaceID = "workspace-other"
		_, err := env.run("update_help_center_article_metadata", `{"document_id":"document-1","og_title":"x"}`)
		if !errors.Is(err, ErrMCPNotFound) || admin.metadataCalls != 0 {
			t.Fatalf("error = %v, metadata calls = %d", err, admin.metadataCalls)
		}
	})
}

func TestHelpCenterRedirectTools(t *testing.T) {
	env, admin := setupMCPHelpcenterTest(t)
	if _, err := env.run("create_help_center_redirect",
		`{"source_path":"/articles/old-roadmap","target_collection_slug":"views","target_article_slug":""}`); err != nil {
		t.Fatalf("create redirect error = %v", err)
	}
	if admin.redirectRequest.SourcePath != "/articles/old-roadmap" || admin.redirectRequest.TargetArticleSlug != nil {
		t.Fatalf("redirect request = %#v", admin.redirectRequest)
	}
	if admin.redirectRequest.SourceSystem != model.RedirectSourceMCP {
		t.Fatalf("source = %q, want mcp", admin.redirectRequest.SourceSystem)
	}
	result, err := env.run("list_help_center_redirects", `{"per_page":500,"source":"mcp"}`)
	if err != nil {
		t.Fatalf("list redirects error = %v", err)
	}
	if admin.listFilter.Source != "mcp" || admin.listFilter.PerPage != 100 ||
		admin.listFilter.Page != 1 || result.Data.(map[string]any)["total"] != int64(1) {
		t.Fatalf("filter = %#v, result = %#v", admin.listFilter, result.Data)
	}
}

func TestHelpCenterRedirectCreationChannel(t *testing.T) {
	for _, tt := range []struct{ route, agent, want string }{
		{model.MCPRouteProtocol, "editor/1", "mcp"},
		{model.MCPRouteProtocol, "helpin-cli/1", "cli"},
		{model.MCPRouteREST, "helpin-cli/1", "cli"},
		{model.MCPRouteREST, "integration/1", "api"},
	} {
		t.Run(tt.route+"/"+tt.agent, func(t *testing.T) {
			env, admin := setupMCPHelpcenterTest(t)
			env.principal = env.principal.WithRequestSource(tt.route, tt.agent)
			_, err := env.run("create_help_center_redirect",
				`{"source_path":"/old","target_collection_slug":"docs"}`)
			if err != nil {
				t.Fatal(err)
			}
			if got := admin.redirectRequest.SourceSystem; got != tt.want {
				t.Fatalf("source = %q, want %q", got, tt.want)
			}
		})
	}
}

func setupMCPHelpcenterTest(t *testing.T) (*mcpDocsLifecycleTestEnv, *fakeMCPHelpcenterAdmin) {
	t.Helper()
	env := setupMCPDocsLifecycleTest(t, model.DocStatusPublished, model.SpaceTypeExternalCapable)
	admin := &fakeMCPHelpcenterAdmin{fakeMCPHelpcenterPublisher: env.helpcenter}
	env.service.helpcenter = admin
	return env, admin
}

type fakeMCPHelpcenterAdmin struct {
	*fakeMCPHelpcenterPublisher
	metadataCalls   int
	metadataRequest model.UpdateDocsHelpcenterArticleMetadataRequest
	redirectRequest model.CreateDocsRedirectRequest
	listFilter      model.DocsRedirectFilter
	// unpublishedChanges marks a live article as having unpublished edits.
	unpublishedChanges bool
}

func (f *fakeMCPHelpcenterAdmin) EnrichDocumentPublishState(_ context.Context, document *model.DocsDocument) error {
	if f.article != nil && f.article.PublicPublishedAt != nil {
		live := *f.article.PublicPublishedAt
		slug := f.article.Slug
		document.LivePublishedAt, document.LiveSlug = &live, &slug
		document.HasUnpublishedChanges = f.unpublishedChanges
	}
	return nil
}

func (f *fakeMCPHelpcenterAdmin) UpdateArticleMetadata(_ context.Context, _, documentID string, request model.UpdateDocsHelpcenterArticleMetadataRequest) (*model.DocsHelpcenterArticle, error) {
	f.metadataCalls++
	f.metadataRequest = request
	return &model.DocsHelpcenterArticle{DocumentID: documentID, OGTitle: request.OGTitle}, nil
}

func (f *fakeMCPHelpcenterAdmin) ListRedirects(_ context.Context, _ string, filter model.DocsRedirectFilter) ([]model.DocsRedirect, int64, error) {
	f.listFilter = filter
	return []model.DocsRedirect{{ID: "redirect-1", CreatedAt: time.Now()}}, 1, nil
}

func (f *fakeMCPHelpcenterAdmin) CreateRedirect(_ context.Context, _ string, request model.CreateDocsRedirectRequest) (*model.DocsRedirect, error) {
	f.redirectRequest = request
	return &model.DocsRedirect{ID: "redirect-1"}, nil
}

func TestHelpCenterRedirectMigrationTools(t *testing.T) {
	env, _ := setupMCPHelpcenterTest(t)
	svc, _ := redirectFixture(t)
	env.service.helpcenter = svc
	env.principal.WorkspaceID = redirectWS
	call := func(name string, args map[string]any) *MCPToolResult {
		t.Helper()
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		result, err := env.run(name, string(raw))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return result
	}
	found := call("list_help_center_redirect_targets", map[string]any{"search": "Start here"})
	if found.Data.(map[string]any)["total"] != 1 {
		t.Fatalf("targets: %+v", found)
	}
	created := call("create_help_center_redirect", map[string]any{"source_path": "/a", "target_article_public_id": "ab12cd34"})
	id := created.Data.(*model.DocsRedirect).ID
	edited := call("update_help_center_redirect", map[string]any{"redirect_id": id, "target_collection_public_id": "1234abcd"})
	if *edited.Data.(*model.DocsRedirect).TargetPath != "/c/basics-1234abcd" {
		t.Fatalf("edited: %+v", edited)
	}
	const csv = "source_path,target_path\n/a,/articles/ab12cd34\n/b,/c/1234abcd\n"
	preview := call("preview_help_center_redirect_import", map[string]any{"csv": csv, "page": 2, "per_page": 1}).Data.(map[string]any)
	if preview["total"] != 2 || preview["rows"].([]model.DocsRedirectReviewRow)[0].Row != 2 {
		t.Fatalf("preview: %+v", preview)
	}
	batch := call("apply_help_center_redirect_import", map[string]any{"csv": csv, "token": preview["token"], "selected_rows": []int{1, 2}}).Data.(*model.DocsRedirectImport)
	backup := call("get_help_center_redirect_backup", map[string]any{"import_id": batch.ID, "per_page": 1}).Data.(map[string]any)
	if len(backup["changes"].([]model.DocsRedirectChange)) != 1 || backup["total"] != 2 {
		t.Fatalf("backup: %+v", backup)
	}
	call("restore_help_center_redirect_import", map[string]any{"import_id": batch.ID})
	history := call("list_help_center_redirect_imports", map[string]any{}).Data.(map[string]any)
	if history["items"].([]model.DocsRedirectImport)[0].RestoredAt == nil {
		t.Fatal("restore missing")
	}
	_, err := env.run("create_help_center_redirect", `{"source_path":"/x","target_article_public_id":"aaaaffff"}`)
	assertMCPToolErrorCode(t, err, MCPErrorCodeInvalidInput)
}
