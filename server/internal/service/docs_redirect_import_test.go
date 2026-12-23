package service

import (
	"context"
	"strings"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/cache"
	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm"
)

const redirectWS = mirrorWritesWorkspaceID

func redirectFixture(t *testing.T) (*DocsHelpcenterService, *gorm.DB) {
	t.Helper()
	db := seedMirrorWritesHelpCenter(t, model.SpaceTypeExternalCapable)
	// SQLite uses CURRENT_TIMESTAMP for the PostgreSQL ledger's now() default.
	if err := db.Exec(`CREATE TABLE docs_redirect_imports (
		id TEXT PRIMARY KEY,
		workspace_id TEXT NOT NULL,
		filename TEXT NOT NULL,
		created INTEGER NOT NULL,
		updated INTEGER NOT NULL,
		snapshot TEXT NOT NULL,
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		restored_at DATETIME
	)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("UPDATE docs_collections SET public_id = '1234abcd'").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO docs_helpcenter_article_publications(id,document_id,workspace_id,space_id,collection_id,locale,title,slug,published_at)
 VALUES ('published',?,?,?,?,'en','Start here','start-here',CURRENT_TIMESTAMP)`, mirrorWritesDocumentID, redirectWS, mirrorWritesSpaceID, mirrorWritesCollectionID).Error; err != nil {
		t.Fatal(err)
	}
	svc := newDocsHelpcenterPublicServiceForTest(db)
	svc.SetHelpcenterCache(cache.NewLRU(64))
	return svc, db
}

func TestDocsRedirectExactDestinations(t *testing.T) {
	s, db := redirectFixture(t)
	ctx := context.Background()
	seedDocsHelpcenterTranslationServiceSpace(t, db, model.DocsSpace{ID: "second", WorkspaceID: redirectWS, Name: "Second", Slug: "second", Type: model.SpaceTypeExternalCapable, CreatedBy: mirrorWritesUserID})
	seedDocsHelpcenterTranslationServiceCollection(t, db, model.DocsCollection{ID: "other", SpaceID: "second", WorkspaceID: redirectWS, PublicID: "2222ffff", Name: "Basics", Slug: "basics", CreatedBy: mirrorWritesUserID})
	for _, tt := range []struct {
		name string
		req  model.CreateDocsRedirectRequest
	}{
		{"ambiguous", model.CreateDocsRedirectRequest{SourcePath: "/old", TargetCollectionSlug: "basics"}},
		{"foreign", model.CreateDocsRedirectRequest{SourcePath: "/old", TargetPath: "https://other.invalid/c/basics-1234abcd"}},
		{"unsafe source", model.CreateDocsRedirectRequest{SourcePath: "//other.invalid", TargetCollectionPublicID: "1234abcd"}},
		{"self", model.CreateDocsRedirectRequest{SourcePath: "/c/basics-2222ffff/", TargetCollectionPublicID: "2222ffff"}},
		{"wrong kind", model.CreateDocsRedirectRequest{SourcePath: "/old", TargetArticlePublicID: "2222ffff"}},
		{"mixed selectors", model.CreateDocsRedirectRequest{SourcePath: "/old", TargetArticlePublicID: "ab12cd34", TargetCollectionPublicID: "2222ffff"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := s.CreateRedirect(ctx, redirectWS, tt.req); err == nil {
				t.Fatal("accepted invalid redirect")
			}
		})
	}
	r, err := s.CreateRedirect(ctx, redirectWS, model.CreateDocsRedirectRequest{SourcePath: "/articles/start-here-ab12cd34", TargetCollectionPublicID: "2222ffff"})
	if err != nil || r.Destination.SpaceName != "Second" || *r.TargetPath != "/c/basics-2222ffff" {
		t.Fatalf("destination %v %v", r, err)
	}
	if _, err := s.CreateRedirect(ctx, redirectWS, model.CreateDocsRedirectRequest{SourcePath: *r.TargetPath, TargetArticlePublicID: "ab12cd34"}); err == nil {
		t.Fatal("allowed loop")
	}
	if err := db.Exec("UPDATE docs_spaces SET helpcenter_audience='customer' WHERE id='second'").Error; err != nil {
		t.Fatal(err)
	}
	missing, err := s.RedirectList(ctx, redirectWS, model.DocsRedirectFilter{Status: "missing"})
	if err != nil || missing.Missing != 1 || missing.Total != 1 || missing.Items[0].Destination != nil {
		t.Fatalf("private page remapped: %+v %v", missing, err)
	}
}

func TestDocsRedirectCSVReview(t *testing.T) {
	s, _ := redirectFixture(t)
	ctx := context.Background()
	for _, input := range []string{"", "source,destination\n/old,/new", "source_path,target_path\n", "source_path,target_path\n/old,/new,extra"} {
		if _, err := s.PreviewRedirects(ctx, redirectWS, model.DocsRedirectImportRequest{CSV: input}); err == nil {
			t.Fatalf("accepted %q", input)
		}
	}
	plan, err := s.PreviewRedirects(ctx, redirectWS, model.DocsRedirectImportRequest{CSV: "\ufeffsource_path,target_path\r\n/a,/basics\r\n/a/,/basics\r\n/c/basics-1234abcd,/articles/ab12cd34\r\n/articles/start-here-ab12cd34,/c/1234abcd\r\n"})
	if err != nil {
		t.Fatal(err)
	}
	for i, row := range plan.Rows {
		want := "Duplicate"
		if i > 1 {
			want = "loop"
		}
		if row.Action != "blocked" || !strings.Contains(row.Problem, want) {
			t.Errorf("unexpected review row %+v", row)
		}
	}
}

func TestDocsRedirectImportRestore(t *testing.T) {
	ctx := context.Background()
	s, _ := redirectFixture(t)
	old, err := s.CreateRedirect(ctx, redirectWS, model.CreateDocsRedirectRequest{SourcePath: "/old", TargetCollectionPublicID: "1234abcd", SourceSystem: "cli"})
	if err != nil {
		t.Fatal(err)
	}
	const source = "/articles/old-deadbeef"
	if dest, err := s.PublicIDRedirect(ctx, redirectWS, source); err != nil || dest != "" {
		t.Fatalf("initial %q %v", dest, err)
	}
	req := model.DocsRedirectImportRequest{CSV: "source_path,target_path\n/old,/articles/previous-ab12cd34\n" + source + ",https://mirror-writes.helpin.center/c/1234abcd\n/blocked,/c/aaaaaaaa\n"}
	preview, err := s.PreviewRedirects(ctx, redirectWS, req)
	if err != nil || len(preview.Rows) != 3 || preview.Rows[0].Action != "update" || preview.Rows[1].Action != "create" || preview.Rows[2].Action != "blocked" {
		t.Fatalf("review %+v err %v", preview, err)
	}
	if _, err := s.ApplyRedirects(ctx, redirectWS, req); err == nil {
		t.Fatal("no token accepted")
	}
	req.Token = preview.Token
	if _, err := s.ApplyRedirects(ctx, redirectWS, req); err == nil {
		t.Fatal("blocked row accepted")
	}
	items, total, err := s.ListRedirects(ctx, redirectWS, model.DocsRedirectFilter{})
	if err != nil || total != 1 || *items[0].TargetPath != *old.TargetPath {
		t.Fatalf("dry run wrote %v", err)
	}
	req.SelectedRows = []int{1, 2}
	batch, err := s.ApplyRedirects(ctx, redirectWS, req)
	if err != nil || batch.Created != 1 || batch.Updated != 1 || batch.CreatedAt.IsZero() {
		t.Fatalf("apply %+v %v", batch, err)
	}
	if _, err := s.ApplyRedirects(ctx, redirectWS, req); err == nil {
		t.Fatal("stale preview accepted")
	}
	if path, err := s.PublicIDRedirect(ctx, redirectWS, source); err != nil || path != "/c/basics-1234abcd" {
		t.Fatalf("override %q %v", path, err)
	}
	if _, err := s.RedirectBackup(ctx, "foreign", batch.ID); err == nil {
		t.Fatal("cross-workspace backup access")
	}
	detail, err := s.RedirectBackup(ctx, redirectWS, batch.ID)
	if err != nil || len(detail.Changes) != 2 || detail.Changes[0].Conflict || detail.Changes[1].Conflict || *detail.Changes[1].After.SourceSystem != "csv" || *detail.Changes[0].After.SourceSystem != "cli" {
		t.Fatalf("backup: %+v %v", detail, err)
	}
	if err := s.RestoreRedirects(ctx, redirectWS, batch.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.RestoreRedirects(ctx, redirectWS, batch.ID); err == nil {
		t.Fatal("restored twice")
	}
	history, err := s.RedirectImports(ctx, redirectWS)
	if err != nil || len(history) != 1 || history[0].RestoredAt == nil || history[0].Snapshot != "" {
		t.Fatalf("history %+v %v", history, err)
	}
	if path, err := s.PublicIDRedirect(ctx, redirectWS, source); err != nil || path != "" {
		t.Fatalf("stale cache %q %v", path, err)
	}
	items, total, err = s.ListRedirects(ctx, redirectWS, model.DocsRedirectFilter{})
	if err != nil || total != 1 || items[0].ID != old.ID || *items[0].TargetPath != *old.TargetPath {
		t.Fatalf("restore %+v %v", items, err)
	}
}

func TestDocsRedirectImportAtomicity(t *testing.T) {
	s, db := redirectFixture(t)
	ctx := context.Background()
	req := model.DocsRedirectImportRequest{CSV: "source_path,target_path\n/a,/basics\n/b,/basics\n"}
	preview, err := s.PreviewRedirects(ctx, redirectWS, req)
	if err != nil {
		t.Fatal(err)
	}
	req.Token = preview.Token
	if err := db.Exec("CREATE TRIGGER reject_b BEFORE INSERT ON docs_redirects WHEN NEW.source_path='/b' BEGIN SELECT RAISE(FAIL,'blocked'); END").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyRedirects(ctx, redirectWS, req); err == nil {
		t.Fatal("expected write error")
	}
	if _, total, err := s.ListRedirects(ctx, redirectWS, model.DocsRedirectFilter{}); err != nil || total != 0 {
		t.Fatal("partial import")
	}
	if imports, err := s.RedirectImports(ctx, redirectWS); err != nil || len(imports) > 0 {
		t.Fatal("orphaned backup")
	}
	if err := db.Exec("DROP TRIGGER reject_b").Error; err != nil {
		t.Fatal(err)
	}
	batch, err := s.ApplyRedirects(ctx, redirectWS, req)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("UPDATE docs_redirects SET target_path='/changed' WHERE source_path='/b'").Error; err != nil {
		t.Fatal(err)
	}
	if err := s.RestoreRedirects(ctx, redirectWS, batch.ID); err == nil {
		t.Fatal("restored over later edits")
	}
	if _, total, err := s.ListRedirects(ctx, redirectWS, model.DocsRedirectFilter{}); err != nil || total != 2 {
		t.Fatal("partial restore")
	}
}

func TestDocsRedirectPinnedAfterRename(t *testing.T) {
	svc, db := redirectFixture(t)
	ctx := context.Background()
	if _, err := svc.CreateRedirect(ctx, redirectWS, model.CreateDocsRedirectRequest{SourcePath: "/old", TargetArticlePublicID: "ab12cd34"}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("UPDATE docs_helpcenter_article_publications SET slug='renamed'").Error; err != nil {
		t.Fatal(err)
	}
	rules, _, err := svc.ListRedirects(ctx, redirectWS, model.DocsRedirectFilter{})
	if err != nil || len(rules) != 1 || *rules[0].TargetPath != "/articles/renamed-ab12cd34" {
		t.Fatalf("renamed destination: %+v %v", rules, err)
	}
	if path, err := svc.ResolvePublicPath(ctx, redirectWS, "/old"); err != nil || path != "/articles/renamed-ab12cd34" {
		t.Fatalf("public resolution: %s %v", path, err)
	}
	if err := db.Exec("UPDATE docs_documents SET status='draft'").Error; err != nil {
		t.Fatal(err)
	}
	review, err := svc.PreviewRedirects(ctx, redirectWS, model.DocsRedirectImportRequest{CSV: "source_path,target_path\n/a,/articles/ab12cd34\n"})
	if err != nil || review.Rows[0].Action != "blocked" {
		t.Fatalf("draft destination: %+v %v", review, err)
	}
}

func TestDocsRedirectLocalizedCollection(t *testing.T) {
	svc, db := redirectFixture(t)
	if err := db.Exec("UPDATE docs_helpcenter_configs SET enabled_locales = ?", model.DocsStringArray{"en", "fr"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO docs_helpcenter_collection_translations(id,collection_id,workspace_id,space_id,locale,name,slug,status,published_at)
 VALUES ('translated',?,?,?,'fr','Introduction','introduction','published',CURRENT_TIMESTAMP)`, mirrorWritesCollectionID, redirectWS, mirrorWritesSpaceID).Error; err != nil {
		t.Fatal(err)
	}
	rule, err := svc.CreateRedirect(context.Background(), redirectWS, model.CreateDocsRedirectRequest{SourcePath: "/fr/old", TargetPath: "/fr/c/1234abcd"})
	if err != nil || *rule.TargetPath != "/fr/c/introduction-1234abcd" {
		t.Fatalf("localized destination: %+v %v", rule, err)
	}
}

func TestDocsRedirectImportSelectionCannotReintroduceLoop(t *testing.T) {
	svc, _ := redirectFixture(t)
	ctx := context.Background()
	const a = "/articles/start-here-ab12cd34"
	const b = "/c/basics-1234abcd"
	if _, err := svc.CreateRedirect(ctx, redirectWS, model.CreateDocsRedirectRequest{SourcePath: b, TargetPath: a}); err != nil {
		t.Fatal(err)
	}
	review, err := svc.PreviewRedirects(ctx, redirectWS, model.DocsRedirectImportRequest{CSV: "source_path,target_path\n/start," + b + "\n"})
	if err != nil || review.Rows[0].RedirectsTo != a {
		t.Fatalf("missing chain warning: %+v %v", review, err)
	}
	edges := map[string]string{b: a}
	preview := &model.DocsRedirectPreview{Token: "checked", Rows: []model.DocsRedirectReviewRow{
		{Row: 1, SourcePath: a, Action: "create", Destination: &model.DocsRedirectTarget{Path: b}},
		{Row: 2, SourcePath: b, Action: "update", Destination: &model.DocsRedirectTarget{Path: "/c/new-99999999"}},
	}}
	_, err = selectedRedirectRows(model.DocsRedirectImportRequest{Token: "checked", SelectedRows: []int{1}}, preview, edges)
	if err == nil || !strings.Contains(err.Error(), "loop") {
		t.Fatalf("expected a loop, got %v", err)
	}
}
