package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/channels/slack"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestSlackFeedHintMovesAcrossThreadPages(t *testing.T) {
	fix := newChannelFixture(t)
	mustExec(t, fix.db, "CREATE TABLE slack_feed_receipts(thread_id TEXT, part_key TEXT, slack_ts TEXT, PRIMARY KEY(thread_id, part_key))")
	f := &feedContext{channel: "channel", thread: &repository.FeedThread{ID: "thread", RootTS: "1.0"}, account: &model.SupportChannelAccount{Handle: "helpin"}}
	const actions = `{"type":"actions","elements":[{"type":"button","action_id":"feed_reply"}]}`
	msg := func(ts, user string) string {
		return fmt.Sprintf(`{"ts":%q,"user":%q,"text":"original","blocks":[%s,{"type":"context","elements":[{"type":"plain_text","text":%q}]}]}`, ts, user, actions, feedHintText)
	}
	var updates []string
	var temporaryFailure = true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/conversations.replies":
			switch {
			case q.Get("oldest") == "5.0":
				// A teammate's native reply displaces the last bot reminder.
				fmt.Fprintf(w, `{"ok":true,"messages":[%s,%s]}`, msg("5.0", "helpin"), msg("6.0", "teammate"))
			case q.Get("oldest") == "3.0" || q.Get("cursor") == "more":
				fmt.Fprintf(w, `{"ok":true,"messages":[%s,%s,%s]}`, msg("3.0", "helpin"), msg("4.0", "other"), msg("5.0", "helpin"))
			default:
				fmt.Fprintf(w, `{"ok":true,"messages":[%s,%s,%s],"response_metadata":{"next_cursor":"more"}}`, msg("1.0", "helpin"), msg("2.0", "helpin"), msg("3.0", "helpin"))
			}
		case "/chat.update":
			var payload struct {
				TS, Text string
				Blocks   []json.RawMessage
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			if payload.Text != "original" || len(payload.Blocks) != 1 || string(payload.Blocks[0]) != actions {
				t.Errorf("cleanup changed original message: %+v", payload)
			}
			if payload.TS == "3.0" && temporaryFailure {
				temporaryFailure = false
				fmt.Fprint(w, `{"ok":false,"error":"internal_error"}`)
				return
			}
			updates = append(updates, payload.TS)
			fmt.Fprint(w, `{"ok":true}`)
		default:
			t.Errorf("unexpected Slack method %s", r.URL.Path)
		}
	}))
	defer server.Close()
	s := &SlackService{repo: repository.NewSlackRepository(fix.db), api: slack.NewClient()}
	s.api.BaseURL = server.URL + "/"
	ctx := context.Background()
	if err := s.syncFeedHint(ctx, f); err == nil {
		t.Fatal("expected Slack cleanup failure")
	}
	for _, want := range []string{"3.0", "5.0"} {
		var err error
		f.latestReplyTS, err = s.repo.FeedReceipt(ctx, f.thread.ID, feedHintReceipt)
		if err != nil || f.latestReplyTS != want {
			t.Fatalf("resume timestamp %q, want %q: %v", f.latestReplyTS, want, err)
		}
		if err := s.syncFeedHint(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(updates, []string{"2.0", "3.0", "5.0"}) {
		t.Fatalf("updated timestamps %v", updates)
	}
}

func TestSlackFeedReplyHintOnPostAndEdit(t *testing.T) {
	fix := newChannelFixture(t)
	mustExec(t, fix.db, "CREATE TABLE slack_feed_receipts(thread_id TEXT, part_key TEXT, slack_ts TEXT, PRIMARY KEY(thread_id, part_key))")
	f := &feedContext{thread: &repository.FeedThread{ID: "thread"}, latestReplyTS: "2.0"}
	for _, tc := range []struct {
		name, prior        string
		canReply, wantHint bool
	}{
		{"new reply", "", true, true},
		{"latest reply edit", "2.0", true, true},
		{"older delivery retry", "1.0", true, false},
		{"status update", "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var payload struct{ Blocks json.RawMessage }
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Error(err)
				}
				if got := strings.Contains(string(payload.Blocks), feedHintText); got != tc.wantHint {
					t.Errorf("hint present = %v, want %v", got, tc.wantHint)
				}
				fmt.Fprint(w, `{"ok":true,"ts":"3.0"}`)
			}))
			defer server.Close()
			s := &SlackService{repo: repository.NewSlackRepository(fix.db), api: slack.NewClient()}
			s.api.BaseURL = server.URL + "/"
			ctx := context.Background()
			if tc.prior != "" {
				if err := s.repo.SaveFeedReceipt(ctx, f.thread.ID, tc.name, tc.prior); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.writeFeedReply(ctx, f, tc.name, "body", []any{slackMarkdown("body")}, tc.canReply); err != nil {
				t.Fatal(err)
			}
		})
	}
}
