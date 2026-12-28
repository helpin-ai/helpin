package service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/channels/slack"
	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestSlackPastedThreadTitle(t *testing.T) {
	const id = "6ec87beb-8360-4101-a805-19077bbcf142"
	task := model.PMTask{ID: id, Name: "Search & filters", TaskKey: "ENG-42", DisplayID: 42}
	for _, tc := range []struct {
		name, parent, replies string
		wantTitle             bool
	}{
		{name: "title in original", parent: "Review SEARCH &amp;   filters"},
		{name: "task link in original", parent: "See <https://app.example/w/demo/pm/tasks/" + id + "|this task>"},
		{
			name: "title in reply", parent: "Any news?",
			replies: `{"ok":true,"messages":[{"ts":"1"},{"text":"Search & filters"}]}`,
		},
		{
			name: "task link in reply", parent: "Any news?",
			replies: `{"ok":true,"messages":[{"ts":"1"},{"text":"https://app.example/w/demo/pm/board?task=ENG-42"}]}`,
		},
		{
			name: "unrelated task", parent: "Any news?",
			replies:   `{"ok":true,"messages":[{"ts":"1"},{"text":"https://app.example/w/demo/pm/board?task=ENG-24"}]}`,
			wantTitle: true,
		},
		{
			name: "partial history", parent: "Any news?",
			replies: `{"ok":true,"messages":[{"ts":"1"}],"has_more":true}`,
		},
		{name: "missing history scope", parent: "Any news?", replies: `{"ok":false,"error":"missing_scope"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/conversations.history":
					fmt.Fprintf(w, `{"ok":true,"messages":[{"ts":"1","text":%q,"reply_count":1}]}`, tc.parent)
				case "/conversations.replies":
					if tc.replies == "" || r.URL.Query().Get("ts") != "1" {
						t.Errorf("unexpected history request: %s", r.URL)
					}
					fmt.Fprint(w, tc.replies)
				default:
					t.Errorf("unexpected request: %s", r.URL)
				}
			}))
			defer fake.Close()
			s := SlackService{appURL: "https://app.example", api: slack.NewClient()}
			s.api.BaseURL = fake.URL + "/"
			got, err := s.checkPastedThread(context.Background(), "token", "C1", "1", &task, threadSettings{mode: model.SlackTwoWay})
			if err != nil || got != tc.wantTitle {
				t.Fatalf("show title = %t, want %t, error %v", got, tc.wantTitle, err)
			}
		})
	}
}

func TestSlackTaskShareRecognizesOnlySingleHelpinTask(t *testing.T) {
	s := &SlackService{appURL: "https://app.example/helpin"}
	base := s.appURL + "/w/team/pm/"
	const id = "6ec87beb-8360-4101-a805-19077bbcf142"
	direct := base + "tasks/" + id
	if target := s.sharedTask("See <" + direct + "|checkout>"); target.ID != id || target.Slug != "team" {
		t.Fatalf("direct link lost its task: %+v", target)
	}
	if target := s.sharedTask("<" + base + "board?view=all&amp;task=TEAM-3>"); target.Task != "TEAM-3" {
		t.Fatalf("overlay lost its task: %+v", target)
	}
	for _, input := range []string{
		"https://app.example.attacker.invalid/helpin/w/team/pm/tasks/" + id,
		"https://app.example@another.example/helpin/w/team/pm/tasks/" + id,
		direct + " " + base + "board?task=TEAM-7",
		base + "board",
		"TEAM-3",
	} {
		if s.sharedTask(input).Kind != "" {
			t.Errorf("unexpected prompt for %q", input)
		}
	}
}

func TestSlackTaskThreadPermalink(t *testing.T) {
	const domain = "https://sample.slack.com"
	const path = "/archives/C123/p1730000001000002"
	ch, ts, host, err := parseSlackThread(domain + path + "?thread_ts=1730000000.000001&cid=C123")
	if err != nil || ch != "C123" || ts != "1730000000.000001" || host != "sample.slack.com" {
		t.Fatalf("wrong thread root: %s %s %s %v", ch, ts, host, err)
	}
	for _, input := range []string{"http://sample.slack.com" + path, domain + ".invalid" + path, domain + "/archives/D123/p1730000001000002", domain + path + "?thread_ts=no", domain + "/archives/C123/p10"} {
		if _, _, _, err := parseSlackThread(input); err == nil {
			t.Errorf("accepted %q", input)
		}
	}
}
