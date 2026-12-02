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
