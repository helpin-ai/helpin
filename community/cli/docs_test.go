package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDocsCommands(t *testing.T) {
	const edit = `{"expected_version":"v1","operations":[{"type":"insert","position":"start","content":"New text"}]}`
	cases := []struct{ args, method, path, body string }{
		{"read d1", "GET", "/documents/d1/content?mode=full", ""},
		{"read d1 --cursor page2", "GET", "/documents/d1/content?cursor=page2", ""},
		{"edit d1 --file - --idempotency-key edit-1234", "PATCH", "/documents/d1/content", edit},
		{"metadata d1", "GET", "/documents/d1", ""},
		{"metadata d1 --file -", "PATCH", "/documents/d1", `{"title":"Updated","excerpt":null,"tags":[]}`},
		{"social-preview d1", "GET", "/documents/d1/help-center", ""},
		{"social-preview d1 --file -", "PATCH", "/documents/d1/help-center", `{"og_image_url":null}`},
		{"publish d1", "POST", "/documents/d1/publish", ""},
		{"publish d1 --slug returns", "POST", "/documents/d1/publish", `{"slug":"returns"}`},
		{"redirects targets --search intro", "GET", "/help-center/redirects/targets?page=1&per_page=25&search=intro", ""},
		{"redirects list --status missing", "GET", "/help-center/redirects?page=1&per_page=25&status=missing", ""},
		{"redirects update --id id1 --file -", "PATCH", "/help-center/redirects/id1", `{"target_article_public_id":"abcdef01"}`},
		{"redirects history", "GET", "/help-center/redirects/imports", ""},
		{"redirects backup --id a", "GET", "/help-center/redirects/imports/a", ""},
		{"redirects restore --id a", "POST", "/help-center/redirects/imports/a/restore", ""},
		{"redirects list", "GET", "/help-center/redirects?page=1&per_page=25", ""},
		{"redirects list --source helpscout --search /old --page 2 --per-page 10", "GET",
			"/help-center/redirects?page=2&per_page=10&search=%2Fold&source=helpscout", ""},
		{"redirects create --file - --idempotency-key redirect-1234", "POST", "/help-center/redirects",
			`{"source_path":"/old","target_collection_slug":"docs","target_article_slug":"new"}`},
	}
	for _, tc := range cases {
		t.Run(tc.args, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				raw, err := io.ReadAll(r.Body)
				if err != nil || r.Method != tc.method || r.URL.RequestURI() != tc.path || string(raw) != tc.body {
					t.Errorf("got %s %s %s (%v)", r.Method, r.URL, raw, err)
				}
				if r.Header.Get("Authorization") != "Bearer fixture" || (tc.body != "" && r.Header.Get("Content-Type") != "application/json") {
					t.Error("incorrect request headers")
				}
				if strings.HasPrefix(tc.args, "edit ") && r.Header.Get("Idempotency-Key") != "edit-1234" {
					t.Error("missing retry key")
				}
				if strings.HasPrefix(tc.args, "redirects create") {
					if !strings.HasPrefix(r.UserAgent(), "helpin-cli/") || r.Header.Get("Idempotency-Key") != "redirect-1234" {
						t.Error("missing CLI attribution or retry key")
					}
					w.WriteHeader(http.StatusCreated)
				}
				fmt.Fprint(w, `{"data":{"ok":true}}`)
			}))
			defer srv.Close()
			t.Setenv("HELPIN_API_BASE_URL", srv.URL)
			t.Setenv("HELPIN_API_TOKEN", "fixture")
			var out bytes.Buffer
			a := app{in: bufio.NewReader(strings.NewReader(tc.body)), out: &out, client: srv.Client()}
			if err := a.execute(strings.Fields("docs " + tc.args)); err != nil || calls != 1 || out.String() != "{\"data\":{\"ok\":true}}\n" {
				t.Fatalf("calls %d output %q err %v", calls, out.String(), err)
			}
		})
	}
}

func TestDocsRedirectsInvalidArguments(t *testing.T) {
	for _, args := range []string{
		"create", "create --file -", "list --page 0", "list --per-page 101",
		"list --idempotency-key retry-123", "list extra", "remove", "apply --file -", "restore", "update --id ../bad --file -", "backup --id ..",
	} {
		t.Run(args, func(t *testing.T) {
			t.Setenv("HELPIN_API_TOKEN", "")
			a := app{in: bufio.NewReader(strings.NewReader("[]")), out: io.Discard}
			err := a.execute(strings.Fields("docs redirects " + args))
			if err == nil || strings.Contains(err.Error(), "HELPIN_API_TOKEN") {
				t.Fatalf("expected a local argument error, got %v", err)
			}
		})
	}
}

func TestDocsEditConflictReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		fmt.Fprint(w, `{"error":{"code":"version_conflict","message":"Read the document again."}}`)
	}))
	defer srv.Close()
	t.Setenv("HELPIN_API_BASE_URL", srv.URL)
	t.Setenv("HELPIN_API_TOKEN", "fixture")
	a := app{in: bufio.NewReader(strings.NewReader(`{"expected_version":"stale","operations":[{"type":"insert","position":"end","content":"New text"}]}`)), out: io.Discard, client: srv.Client()}
	err := a.execute(strings.Fields("docs edit d1 --file -"))
	if err == nil || !strings.Contains(err.Error(), "version_conflict") {
		t.Fatalf("got %v", err)
	}
}

func TestDocsPatchReadsAFileAndPreservesExplicitClears(t *testing.T) {
	path := filepath.Join(t.TempDir(), "metadata.json")
	const patch = `{"excerpt":null,"tags":[]}`
	if err := os.WriteFile(path, []byte(patch), 0600); err != nil {
		t.Fatal(err)
	}
	a := app{}
	got, err := a.docsPatch(path)
	if err != nil || string(got) != patch {
		t.Fatalf("patch %q error %v", got, err)
	}
	for _, invalid := range []string{"null", "{}", "[]", "invalid", strings.Repeat("x", 1<<20+1)} {
		a.in = bufio.NewReader(strings.NewReader(invalid))
		if _, err := a.docsPatch("-"); err == nil {
			t.Error("accepted invalid patch")
		}
	}
}

func TestDocsRedirectCSVCommands(t *testing.T) {
	for _, tt := range []struct{ args, path, fields string }{
		{"preview --file -", "/preview", ""},
		{"apply --file - --token preview-token --rows 1,3", "/imports", `,"selected_rows":[1,3],"token":"preview-token"`},
	} {
		t.Run(tt.args, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				if r.URL.Path != "/help-center/redirects"+tt.path || r.Method != "POST" || string(raw) != `{"csv":"source_path,target_path\n/a,/c/1234abcd\n"`+tt.fields+"}" {
					t.Errorf("%s %s", r.URL, raw)
				}
				fmt.Fprint(w, `{"data":{}}`)
			}))
			defer srv.Close()
			t.Setenv("HELPIN_API_BASE_URL", srv.URL)
			t.Setenv("HELPIN_API_TOKEN", "fixture")
			a := app{in: bufio.NewReader(strings.NewReader("source_path,target_path\n/a,/c/1234abcd\n")), out: io.Discard, client: srv.Client()}
			if err := a.execute(strings.Fields("docs redirects " + tt.args)); err != nil {
				t.Fatal(err)
			}
		})
	}
}
