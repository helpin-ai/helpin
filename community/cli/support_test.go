package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSupportTriageByName(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer fixture" {
			t.Errorf("unexpected request authentication or method")
		}
		q := r.URL.Query()
		switch r.URL.Path {
		case "/members":
			if q.Get("search") != "Sam" {
				t.Error("missing member search")
			}
			fmt.Fprint(w, `{"data":{"members":[{"display_name":"Sam Smith","user_id":"user-a"}],"next_offset":null}}`)
		case "/support/inboxes":
			fmt.Fprint(w, `{"data":{"inboxes":[{"id":"inbox-a","name":"Billing"}]}}`)
		case "/support/tags":
			fmt.Fprint(w, `{"data":{"tags":[{"id":"tag-a","name":"Refund"}]}}`)
		case "/support/conversations":
			calls++
			if q.Get("assigned_to") != "user-a" || q.Get("inbox_id") != "inbox-a" || q.Get("tag_ids") != "tag-a" || q.Get("needs_human_reply") != "false" || q.Get("offset") != "2" || q.Get("view") != "summary" {
				t.Errorf("unexpected filters %v", q)
			}
			fmt.Fprint(w, `{"data":{"items":[{"id":"c1","subject":"Refund","priority":"high","status":"open"}],"total":3,"next_offset":null}}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	t.Setenv("HELPIN_API_BASE_URL", srv.URL)
	t.Setenv("HELPIN_API_TOKEN", "fixture")
	var out bytes.Buffer
	a := app{out: &out, client: srv.Client()}
	if err := a.execute(strings.Fields("support conversations list --inbox Billing --tag Refund --assignee Sam --needs-human-reply=false --offset 2")); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || !strings.Contains(out.String(), "Refund") || !strings.Contains(out.String(), "1 of 3") {
		t.Fatalf("output %s", out.String())
	}
}

func TestSupportAmbiguityAcrossMemberPages(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("offset") == "" {
			fmt.Fprint(w, `{"data":{"members":[{"display_name":"Sam","user_id":"a"}],"next_offset":1}}`)
			return
		}
		fmt.Fprint(w, `{"data":{"members":[{"display_name":"Sam","user_id":"b"}],"next_offset":null}}`)
	}))
	defer srv.Close()
	_, err := (supportAPI{srv.URL, "fixture", srv.Client()}).resolve("/members", "members", "sam")
	if err == nil || !strings.Contains(err.Error(), "(a)") || !strings.Contains(err.Error(), "(b)") {
		t.Fatalf("unexpected error %v", err)
	}
}

func TestSupportConversationTasks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/support/conversations/c1/tasks" || r.URL.Query().Get("limit") != "2" || r.Header.Get("Authorization") != "Bearer fixture" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		fmt.Fprint(w, `{"data":{"subject":"Billing","items":[{"task_key":"ENG-9","name":"Export","is_primary":true},{"task_key":"ENG-4","name":"Import","is_primary":false}],"next_offset":2}}`)
	}))
	defer srv.Close()
	t.Setenv("HELPIN_API_BASE_URL", srv.URL)
	t.Setenv("HELPIN_API_TOKEN", "fixture")
	for _, jsonOutput := range []bool{false, true} {
		var out bytes.Buffer
		a := app{out: &out, client: srv.Client()}
		args := strings.Fields("support conversations tasks c1 --limit 2")
		if jsonOutput {
			args = append(args, "--json")
		}
		if err := a.execute(args); err != nil {
			t.Fatal(err)
		}
		want := []string{"ENG-9", "ENG-4", "related", "primary", "--offset 2"}
		if jsonOutput {
			want = []string{`"is_primary":false`, `"subject":"Billing"`, `"next_offset":2`}
		}
		for _, part := range want {
			if !strings.Contains(out.String(), part) {
				t.Errorf("missing %q in %s", part, out.String())
			}
		}
	}
}

func TestSupportConversationTaskReply(t *testing.T) {
	for _, tc := range []struct{ data, want string }{
		{`{"title_match":"multiple","suggested_reply":"Which task, ENG-2 or ENG-4?"}`, "Which task, ENG-2 or ENG-4?"},
		{`{"title_match":"single","suggested_reply":"ENG-9 (Export) is already linked to this conversation."}`, "ENG-9 (Export) is already linked to this conversation."},
		{`{"title_match":"multiple","next_offset":1}`, "list the next page with --offset 1"},
		{`{"title_match":"none"}`, "Review the links without --query"},
	} {
		calls := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			if r.Method != http.MethodGet || r.URL.Query().Get("query") != "export" {
				t.Errorf("unexpected request %s %s", r.Method, r.URL)
			}
			fmt.Fprintf(w, `{"data":%s}`, tc.data)
		}))
		t.Setenv("HELPIN_API_BASE_URL", srv.URL)
		t.Setenv("HELPIN_API_TOKEN", "fixture")
		var out bytes.Buffer
		a := app{out: &out, client: srv.Client()}
		err := a.execute(strings.Fields("support conversations tasks c1 --query export --reply"))
		srv.Close()
		if err != nil || calls != 1 || !strings.Contains(out.String(), tc.want) {
			t.Fatalf("calls=%d, output=%q, err=%v", calls, out.String(), err)
		}
	}
}

func TestSupportConversationTaskReplyRequiresFirstPageQuery(t *testing.T) {
	for _, flags := range []string{"--reply", "--query export --reply --offset 1", "--query export --reply --json"} {
		var out bytes.Buffer
		a := app{out: &out}
		err := a.execute(strings.Fields("support conversations tasks c1 " + flags))
		if err == nil || !strings.Contains(err.Error(), "--reply requires --query") {
			t.Errorf("%s returned %v", flags, err)
		}
	}
}
