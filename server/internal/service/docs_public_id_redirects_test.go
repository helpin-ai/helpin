package service

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/cache"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestPublicIDRedirect(t *testing.T) {
	ctx := context.Background()
	db := seedMirrorWritesHelpCenter(t, model.SpaceTypeExternalCapable)
	svc := newDocsHelpcenterPublicServiceForTest(db)
	svc.SetHelpcenterCache(cache.NewLRU(64))
	const (
		ws     = mirrorWritesWorkspaceID
		source = "/articles/start-here-ab12cd34"
		middle = "/c/previous-abc123ef"
		target = "/articles/replacement-76543210"
	)
	add := func(id, workspace, kind, from, to string) {
		t.Helper()
		if err := db.Create(&model.DocsRedirect{
			ID: id, WorkspaceID: workspace, SourcePath: from, Type: kind,
			TargetCollectionSlug: "guides", TargetPath: &to,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	add("manual", ws, model.RedirectTypeManual, source, middle)
	add("import", ws, model.RedirectTypeImported, middle, target)
	add("localized", ws, model.RedirectTypeManual, "/fr/c/ancien-aaaabbbb", target)
	add("legacy", ws, model.RedirectTypeImported, "/article/1-old", target)
	add("other", "other-workspace", model.RedirectTypeManual, target, source)
	add("auto", ws, model.RedirectTypeAutoArticleMove, "/articles/auto-11223344", target)
	add("self", ws, model.RedirectTypeManual, "/c/self-aaaabbbb", "/c/self-aaaabbbb")
	add("cycle-a", ws, model.RedirectTypeManual, "/articles/a-11111111", "/articles/b-22222222")
	add("cycle-b", ws, model.RedirectTypeManual, "/articles/b-22222222", "/articles/a-11111111")
	add("cycle-mixed", ws, model.RedirectTypeManual, "/c/old-aaaabbbb", "/legacy")
	add("cycle-legacy", ws, model.RedirectTypeImported, "/legacy", "/c/old-aaaabbbb")
	add("unsafe", ws, model.RedirectTypeManual, "/c/invalid-aaaabbbb", "//external.example")
	for _, tt := range []struct{ path, want string }{
		{source, target}, {source + "/", target}, {middle, target}, {"/fr/c/ancien-aaaabbbb", target},
		{target, ""}, {"/fr" + source, ""}, {"/c/ancien-aaaabbbb", ""}, {"/articles/other-ab12cd34", ""},
		{"/articles/auto-11223344", ""}, {"/articles/a-11111111", ""}, {"/c/self-aaaabbbb", ""},
		{"/preview/start-here-ab12cd34", ""}, {"/article/1-old", ""}, {"/c/invalid-aaaabbbb", ""}, {"/c/old-aaaabbbb", ""},
	} {
		got, err := svc.PublicIDRedirect(ctx, ws, tt.path)
		if err != nil || got != tt.want {
			t.Errorf("PublicIDRedirect(%q) = %q, %v, want %q", tt.path, got, err, tt.want)
		}
	}
	if got, err := svc.ResolvePublicPath(ctx, ws, "/article/1-old"); err != nil || got != target {
		t.Errorf("legacy resolution = %q, %v, want %q", got, err, target)
	}
}

func TestPublicIDRedirectInvalidatesOnWrite(t *testing.T) {
	ctx := context.Background()
	db := seedMirrorWritesHelpCenter(t, model.SpaceTypeExternalCapable)
	for slug, id := range map[string]string{"first": "11111111", "second": "22222222", "guide": "33333333", "updated": "44444444"} {
		seedDocsHelpcenterTranslationServiceCollection(t, db, model.DocsCollection{ID: slug, SpaceID: mirrorWritesSpaceID, WorkspaceID: mirrorWritesWorkspaceID, Slug: slug, Name: slug, PublicID: id, CreatedBy: mirrorWritesUserID})
	}
	svc := newDocsHelpcenterPublicServiceForTest(db)
	svc.SetHelpcenterCache(cache.NewLRU(64))
	const ws = mirrorWritesWorkspaceID
	const source = "/articles/old-11223344"
	check := func(want string) {
		t.Helper()
		if got, err := svc.PublicIDRedirect(ctx, ws, source); err != nil || got != want {
			t.Fatalf("PublicIDRedirect = %q, %v, want %q", got, err, want)
		}
	}
	check("")
	rule, err := svc.CreateRedirect(ctx, ws, model.CreateDocsRedirectRequest{
		SourcePath: source, TargetCollectionSlug: "first",
	})
	if err != nil {
		t.Fatal(err)
	}
	check("/c/first-11111111")
	next := "second"
	if _, err := svc.UpdateRedirect(ctx, ws, rule.ID, model.UpdateDocsRedirectRequest{TargetCollectionSlug: &next}); err != nil {
		t.Fatal(err)
	}
	check("/c/second-22222222")
	if err := svc.DeleteRedirect(ctx, ws, rule.ID); err != nil {
		t.Fatal(err)
	}
	check("")
}

func TestRedirectCreationSourceSurvivesEdits(t *testing.T) {
	ctx := context.Background()
	const ws = mirrorWritesWorkspaceID
	db := seedMirrorWritesHelpCenter(t, model.SpaceTypeExternalCapable)
	for slug, id := range map[string]string{"first": "11111111", "second": "22222222", "guide": "33333333", "updated": "44444444"} {
		seedDocsHelpcenterTranslationServiceCollection(t, db, model.DocsCollection{ID: slug, SpaceID: mirrorWritesSpaceID, WorkspaceID: mirrorWritesWorkspaceID, Slug: slug, Name: slug, PublicID: id, CreatedBy: mirrorWritesUserID})
	}
	svc := newDocsHelpcenterPublicServiceForTest(db)
	for _, channel := range []string{"manual", "cli", "mcp", "api"} {
		t.Run(channel, func(t *testing.T) {
			var req model.CreateDocsRedirectRequest
			if err := json.Unmarshal([]byte(`{"source_system":"spoofed","target_collection_slug":"guide"}`), &req); err != nil {
				t.Fatal(err)
			}
			req.SourcePath = "/old-" + channel
			if channel != "manual" {
				req.SourceSystem = channel
			}
			rule, err := svc.CreateRedirect(ctx, ws, req)
			if err != nil {
				t.Fatal(err)
			}
			target := "updated"
			if _, err := svc.UpdateRedirect(ctx, ws, rule.ID, model.UpdateDocsRedirectRequest{
				TargetCollectionSlug: &target,
			}); err != nil {
				t.Fatal(err)
			}
			rows, total, err := svc.ListRedirects(ctx, ws, model.DocsRedirectFilter{Source: channel})
			if err != nil || total != 1 || len(rows) != 1 {
				t.Fatalf("source %s: rows=%v total=%d err=%v", channel, rows, total, err)
			}
			got := rows[0]
			if got.Type != model.RedirectTypeManual || got.SourceSystem == nil ||
				*got.SourceSystem != channel || got.TargetCollectionSlug != target {
				t.Errorf("unexpected redirect after update: %+v", got)
			}
		})
	}
}

func BenchmarkPublicIDRedirectMiss(b *testing.B) {
	ctx := context.Background()
	for _, size := range []int{0, 500, 5000} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			svc := &DocsHelpcenterService{hcCache: cache.NewLRU(8), redirectRepo: &repository.DocsRedirectRepository{}}
			paths := make([]string, size)
			for i := range paths {
				paths[i] = fmt.Sprintf("/articles/a-retired-article-%08x", i)
			}
			data := buildPublicIDRedirectIndex(paths)
			key := hcCacheKey("hc", "public-id-redirect-sources", "ws")
			if err := svc.hcCache.Set(ctx, key, data, hcCacheTTL); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if got, err := svc.PublicIDRedirect(ctx, "ws", "/articles/still-live-12345678"); got != "" || err != nil {
					b.Fatalf("unexpected result: %q, %v", got, err)
				}
			}
		})
	}
}
