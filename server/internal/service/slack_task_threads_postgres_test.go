//go:build integration

package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/channels/slack"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestSlackTaskThreadActionsAndModes(t *testing.T) {
	f := newOutboxFixture(t)
	a := f.account
	a.Provider = "slack"
	a.AIRepliesDisabled = true
	mustExec(t, f.db, "UPDATE support_channel_accounts SET provider='slack',ai_replies_disabled=true WHERE id=?", a.ID)
	mustExec(t, f.db, "UPDATE workspaces SET workspace_key='ENG' WHERE id=?", f.workspace)
	mustExec(t, f.db, "INSERT INTO slack_members(account_id,slack_user,user_id) VALUES (?,'Uagent',?)", a.ID, f.userID)
	seedWorkspaceMember(t, f.db, f.userID, f.workspace, f.userID, f.userID+"@example.com", "Agent", model.RoleOwner)
	ws := repository.NewWorkspaceRepository(f.db)
	repo := repository.NewSlackRepository(f.db)
	act := NewPMActivityService(repository.NewPMActivityRepository(f.db))
	tr := repository.NewPMTaskRepository(f.db)
	tasks := NewPMTaskService(tr, ws, repository.NewPMWorkflowRepository(f.db), nil, nil, repository.NewPMLabelRepository(f.db), nil, nil, nil, act, nil, nil, nil, nil)
	comments := NewPMCommentService(repository.NewPMCommentRepository(f.db), tr, nil, act, nil, nil, ws, nil)
	s := NewSlackService(f.svc, repo, SlackConfig{SigningSecret: "fixture"})
	s.SetPM(tasks, comments, authorization.NewAuthzService(f.db, slackFixtureMember{f.userID}, nil), nil, nil, "https://helpin.example")
	ctx := authorization.WithActor(context.Background(), &authorization.Actor{UserID: f.userID, WorkspaceID: f.workspace, Role: "owner"})
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	workspace, err := ws.GetByID(ctx, f.workspace)
	check(err)
	w := model.PMWorkflow{WorkspaceID: f.workspace, Name: "Engineering"}
	check(f.db.Create(&w).Error)
	state := model.PMWorkflowState{WorkflowID: w.ID, StateType: "unstarted", Name: "Open"}
	check(f.db.Create(&state).Error)
	task := model.PMTask{WorkspaceID: f.workspace, DisplayID: 142, Name: "Fix checkout", WorkflowID: w.ID, WorkflowStateID: state.ID}
	check(f.db.Create(&task).Error)
	project := func(channel string) {
		t.Helper()
		check(repo.SetRoute(ctx, model.SlackRoute{AccountID: a.ID, ChannelID: channel, ChannelName: "engineering", Purpose: "pm"}, false))
	}
	project("CA")
	const root = "1730000000.000001"
	var prompt map[string]any
	var sent []map[string]any
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		ch := r.URL.Query().Get("channel")
		switch r.URL.Path {
		case "/conversations.info":
			fmt.Fprintf(w, `{"ok":true,"channel":{"id":%q,"name":"engineering","is_member":true,"is_private":%t,"is_ext_shared":%t}}`, ch, ch != "CB", ch == "CC")
		case "/conversations.members":
			io.WriteString(w, `{"ok":true,"members":["Uagent"]}`)
		case "/chat.getPermalink":
			fmt.Fprintf(w, `{"ok":true,"permalink":"https://example.slack.com/archives/%s/p%s"}`, ch, strings.ReplaceAll(r.URL.Query().Get("message_ts"), ".", ""))
		case "/conversations.history":
			fmt.Fprintf(w, `{"ok":true,"messages":[{"ts":%q}]}`, root)
		case "/conversations.replies":
			fmt.Fprintf(w, `{"ok":true,"messages":[{"type":"message","ts":%[1]q,"user":"Uagent","text":"Parent"},{"type":"message","ts":"1730000001.000002","thread_ts":%[1]q,"user":"Uagent","text":"Earlier"},{"type":"message","ts":"1730000002.000003","thread_ts":%[1]q,"user":"Uunknown","text":"Unlinked"},{"type":"message","ts":"1730000003.000004","thread_ts":%[1]q,"user":"Uagent","bot_id":"Bbot","text":"Bot"}]}`, root)
		case "/chat.postEphemeral", "/chat.postMessage":
			var p map[string]any
			if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
				t.Error(err)
			}
			if r.URL.Path == "/chat.postEphemeral" {
				prompt = p
			} else {
				sent = append(sent, p)
			}
			io.WriteString(w, `{"ok":true,"ts":"1730000020.000001"}`)
		default:
			t.Errorf("unexpected Slack API call %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer fake.Close()
	s.api.BaseURL = fake.URL + "/"
	stamp := strconv.FormatInt(s.channels.now().Unix(), 10)
	sign := func(raw []byte) string {
		mac := hmac.New(sha256.New, []byte(s.cfg.SigningSecret))
		fmt.Fprintf(mac, "v0:%s:", stamp)
		mac.Write(raw)
		return "v0=" + hex.EncodeToString(mac.Sum(nil))
	}
	job := func(key string) *model.SupportInboundJob {
		t.Helper()
		var j model.SupportInboundJob
		check(f.db.Where("id=?", inboundStableID(key)).First(&j).Error)
		return &j
	}
	list := func() []model.SlackTaskThread {
		t.Helper()
		out, err := s.TaskThreads(ctx, f.workspace, task.ID)
		check(err)
		if !out.Connected {
			t.Fatal("missing installation")
		}
		return out.Threads
	}
	taskURL := "https://helpin.example/w/" + workspace.Slug + "/pm/tasks/" + task.ID
	var view SlackAction
	check(json.Unmarshal([]byte(`{"view":{"state":{"values":{"key":{"value":{"value":"checkout"}}}}}}`), &view))
	_, matches, err := s.resolveLinkSelection(ctx, a, view, true)
	check(err)
	if !strings.Contains(fmt.Sprint(matches), task.ID) {
		t.Fatalf("title did not offer the existing task: %v", matches)
	}
	for _, query := range []string{taskURL, "ENG-142"} {
		check(json.Unmarshal([]byte(fmt.Sprintf(`{"view":{"state":{"values":{"key":{"value":{"value":%q}}}}}}`, query)), &view))
		found, _, err := s.resolveLinkSelection(ctx, a, view, true)
		check(err)
		if found == nil || found.Task.ID != task.ID {
			t.Fatalf("did not find task via %s", query)
		}
	}
	event, err := json.Marshal(map[string]any{"type": "event_callback", "event_id": "Eshare", "team_id": a.ExternalAccountID, "event": slack.Message{Type: "message", Channel: "CA", User: "Uagent", TS: root, Text: "See <" + taskURL + "|checkout>"}})
	check(err)
	_, err = s.AcceptEvent(ctx, stamp, sign(event), event)
	check(err)
	check(s.process(ctx, job("slack:"+a.ID+":CA:"+root)))
	if len(sent) != 0 || prompt["user"] != "Uagent" || prompt["thread_ts"] != nil || len(list()) != 0 {
		t.Fatalf("share should only offer private actions: %v", prompt)
	}
	buttons := prompt["blocks"].([]any)[1].(map[string]any)["elements"].([]any)
	if len(buttons) != 4 || buttons[0].(map[string]any)["url"] != taskURL {
		t.Fatalf("bad buttons: %v", buttons)
	}
	action, err := json.Marshal(map[string]any{"type": "block_actions", "trigger_id": "TR", "team": map[string]string{"id": a.ExternalAccountID}, "user": map[string]string{"id": "Uagent"}, "channel": map[string]string{"id": "CA"}, "actions": buttons[1:2]})
	check(err)
	raw := []byte(url.Values{"payload": {string(action)}}.Encode())
	_, err = s.Action(ctx, stamp, sign(raw), raw)
	check(err)
	click := job("slack-task-action:" + a.ID + ":TR")
	check(s.shortcutJob(ctx, click))
	check(s.shortcutJob(ctx, click))
	rows := list()
	if len(rows) != 1 || rows[0].SyncMode != model.SlackTwoWay || rows[0].CommentID == "" {
		t.Fatalf("expected one linked discussion, got %+v (%v)", rows, prompt)
	}
	first := rows[0]
	var delivery model.SupportInboundJob
	check(f.db.Where("channel_account_id=? AND kind='slack_pm_delivery'", a.ID).First(&delivery).Error)
	check(s.deliverDiscussion(ctx, &delivery))
	if len(sent) != 1 || sent[0]["thread_ts"] != root || sent[0]["channel"] != "CA" || list()[0].CanSend == nil || !*list()[0].CanSend {
		t.Fatalf("wrong status destination: %v", sent)
	}
	link := func(channel, mode string) error {
		err := s.SaveTaskThread(ctx, f.workspace, task.ID, "", model.SlackTaskThreadInput{Permalink: "https://example.slack.com/archives/" + channel + "/p1730000000000001", Mode: mode})
		return err
	}
	check(link("CB", model.SlackLinked))
	if len(list()) != 2 || list()[1].CommentID != "" {
		t.Fatal("link only created a discussion")
	}
	second := list()[1]
	project("CB")
	set := func(id, mode string, history bool) error {
		err := s.SaveTaskThread(ctx, f.workspace, task.ID, id, model.SlackTaskThreadInput{Mode: mode, ImportHistory: history})
		return err
	}
	if !errors.Is(set(second.LinkID, model.SlackTwoWay, false), ErrChannelInvalid) || !errors.Is(link("CC", model.SlackLinked), ErrChannelInvalid) {
		t.Fatal("public send or Slack Connect link allowed")
	}
	check(set(second.LinkID, model.SlackImport, true))
	check(set(second.LinkID, model.SlackImport, true))
	rows = list()
	if rows[1].CommentID == "" || rows[1].CommentID == first.CommentID || rows[1].Replies != 1 || rows[0].Replies != 0 {
		t.Fatalf("history not isolated or deduplicated: %+v", rows)
	}
	incoming := slack.Message{Type: "message", Channel: "CB", User: "Uagent", TS: "1730000004.000005", ThreadTS: root, Text: "New reply"}
	check(s.ingestComment(ctx, a, "test", incoming))
	incoming.Channel = "CA"
	check(s.ingestComment(ctx, a, "test", incoming))
	if got := list(); got[0].Replies != 1 || got[1].Replies != 2 {
		t.Fatalf("live replies went to the wrong discussion: %+v", got)
	}
	for _, row := range rows {
		child := model.PMComment{EntityType: "task", EntityID: task.ID, ParentID: &row.CommentID, AuthorID: f.userID, Body: "In Helpin"}
		check(f.db.Create(&child).Error)
	}
	var replies []model.SupportInboundJob
	check(f.db.Where("channel_account_id=? AND kind='slack_pm_delivery' AND payload::jsonb->>'comment' IS NOT NULL", a.ID).Find(&replies).Error)
	if len(replies) != 1 || !strings.Contains(replies[0].Payload, "CA") {
		t.Fatalf("reply crossed channels: %+v", replies)
	}
	// A link made before enabling Project work can opt in later, from Slack.
	command := func(text string) {
		t.Helper()
		route, err := repo.EffectiveRoute(ctx, a.ID, "CD")
		check(err)
		check(s.processPM(ctx, a, "test", route, slack.Message{
			Channel: "CD", Type: "app_mention", User: "Uagent", TS: "1730000015.000001", ThreadTS: root,
			Text: "<@" + a.Handle + "> " + text,
		}))
	}
	command("link ENG-142")
	d, err := repo.Discussion(ctx, a.ID, "CD", root)
	check(err)
	if d.SyncMode != model.SlackLinked || d.CommentID != "" {
		t.Fatalf("unexpected sharing before channel configuration: %+v", d)
	}
	project("CD")
	command("sync")
	d, err = repo.Discussion(ctx, a.ID, "CD", root)
	check(err)
	if d.SyncMode != model.SlackTwoWay || d.CommentID == "" {
		t.Fatalf("explicit upgrade failed: %+v", d)
	}
	command("stop syncing")
	stopped, err := repo.Discussion(ctx, a.ID, "CD", root)
	check(err)
	if stopped.SyncMode != model.SlackLinked || stopped.CommentID != d.CommentID {
		t.Fatalf("stop did not preserve the discussion: %+v", stopped)
	}
	check(s.RemoveTaskThread(ctx, f.workspace, task.ID, d.LinkID))
	mustExec(t, f.db, "DELETE FROM slack_members WHERE account_id=?", a.ID)
	check(set(first.LinkID, model.SlackLinked, false))
	if active, err := repo.RecordTaskAudience(ctx, a.ID, first.LinkID, true); err != nil || active {
		t.Fatalf("an in-flight membership check reactivated a stopped link: %v", err)
	}
	incoming.TS = "1730000005.000006"
	check(s.ingestComment(ctx, a, "test", incoming))
	check(s.deliverDiscussion(ctx, &replies[0]))
	if len(sent) != 1 {
		t.Fatal("sent a queued reply after stopping")
	}
	check(s.RemoveTaskThread(ctx, f.workspace, task.ID, first.LinkID))
	var kept int64
	check(f.db.Table("pm_comments").Where("parent_id=?", first.CommentID).Count(&kept).Error)
	if kept != 2 || len(list()) != 1 || list()[0].LinkID != second.LinkID {
		t.Fatal("disconnect removed history or another link")
	}
	if _, err := s.TaskThreads(context.Background(), f.workspace, task.ID); !errors.Is(err, ErrChannelWebhookUnauthorized) {
		t.Fatal("task exposed without an actor")
	}
}
