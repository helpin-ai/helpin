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
	const root = "1730000000.000001"
	var prompt map[string]any
	var sent []map[string]any
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		ch := r.URL.Query().Get("channel")
		switch r.URL.Path {
		case "/agents.sessions.setStatus":
			io.WriteString(w, `{"ok":true}`)
		case "/files.info":
			fmt.Fprintf(w, `{"ok":true,"file":{"id":%[1]q,"name":"%[1]s.png","mimetype":"image/png","url_private_download":"https://files.slack.com/%[1]s"}}`, r.URL.Query().Get("file"))
		case "/conversations.info":
			fmt.Fprintf(w, `{"ok":true,"channel":{"id":%q,"name":"engineering","is_member":true,"is_private":%t,"is_ext_shared":%t}}`, ch, ch != "CB", ch == "CC")
		case "/conversations.members":
			if ch == "CE" {
				io.WriteString(w, `{"ok":true,"members":["Uunknown"]}`)
				return
			}
			io.WriteString(w, `{"ok":true,"members":["Uunknown","Uagent"]}`)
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
	set := func(id, mode string, history bool) error {
		err := s.SaveTaskThread(ctx, f.workspace, task.ID, id, model.SlackTaskThreadInput{Mode: mode, ImportHistory: history})
		return err
	}
	if !errors.Is(link("CE", model.SlackTwoWay), ErrChannelInvalid) || !errors.Is(link("CC", model.SlackLinked), ErrChannelInvalid) {
		t.Fatal("non-member or Slack Connect link allowed")
	}
	check(set(second.LinkID, model.SlackTwoWay, false))
	var public model.SupportInboundJob
	check(f.db.Where("channel_account_id=? AND kind='slack_pm_delivery' AND payload::jsonb->>'channel'='CB'", a.ID).First(&public).Error)
	check(s.deliverDiscussion(ctx, &public))
	if len(sent) != 2 || sent[1]["channel"] != "CB" || !list()[1].Project {
		t.Fatalf("missing public channel delivery without defaults: %v", sent)
	}
	project("CB")
	if err := repo.SetRoute(ctx, model.SlackRoute{AccountID: a.ID, ChannelID: "CB", ChannelName: "engineering", Purpose: "support", CreateOnly: true}, false); !errors.Is(err, repository.ErrSlackRuleExists) || !list()[1].Project {
		t.Fatalf("new setup overwrote an existing channel rule: %v", err)
	}
	check(repo.RemoveRoute(ctx, a.ID, "CB"))
	if !list()[1].Project || list()[1].SyncMode != model.SlackTwoWay {
		t.Fatal("removing defaults disabled sync")
	}
	// A Support destination must not consume queued PM deliveries or allow a sync upgrade.
	check(repo.SetRoute(ctx, model.SlackRoute{AccountID: a.ID, ChannelID: "CB", ChannelName: "engineering", Purpose: "support"}, false))
	check(s.deliverDiscussion(ctx, &public))
	if list()[1].Project || len(sent) != 2 || !errors.Is(set(second.LinkID, model.SlackTwoWay, false), ErrChannelInvalid) {
		t.Fatal("Support channel accepted task sync")
	}
	check(repo.RemoveRoute(ctx, a.ID, "CB"))
	check(set(second.LinkID, model.SlackImport, true))
	check(set(second.LinkID, model.SlackImport, true))
	rows = list()
	if rows[1].CommentID == "" || rows[1].CommentID == first.CommentID || rows[1].Replies != 1 || rows[0].Replies != 0 {
		t.Fatalf("history not isolated or deduplicated: %+v", rows)
	}
	incoming := slack.Message{Type: "message", Channel: "CB", User: "Uagent", TS: "1730000004.000005", ThreadTS: root, Text: "New reply"}
	acceptReply := func(m slack.Message) {
		t.Helper()
		raw, err := json.Marshal(slack.Envelope{Type: "event_callback", EventID: "Ereply", TeamID: a.ExternalAccountID, Event: m})
		check(err)
		_, err = s.AcceptEvent(ctx, stamp, sign(raw), raw)
		check(err)
	}
	acceptReply(incoming)
	check(s.process(ctx, job("slack:"+a.ID+":CB:"+incoming.TS)))
	unlinked := incoming
	unlinked.User, unlinked.TS = "Unlinked", "1730000016.000003"
	acceptReply(unlinked)
	check(s.process(ctx, job("slack:"+a.ID+":CB:"+unlinked.TS)))
	unrelated := incoming
	unrelated.ThreadTS = "1730000016.000002"
	unrelated.TS = "1730000017.000001"
	acceptReply(unrelated)
	var queued int64
	check(f.db.Table("support_inbound_jobs").Where("id=?", inboundStableID("slack:"+a.ID+":CB:"+unrelated.TS)).Count(&queued).Error)
	if queued != 0 {
		t.Fatal("unrelated reply was queued")
	}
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
	// Links can opt in later from Slack, without a rule.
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
	command("sync")
	before, err := repo.Discussion(ctx, a.ID, "CD", root)
	check(err)
	if before.SyncMode != model.SlackLinked || !strings.Contains(fmt.Sprint(prompt), "even without a Helpin account") {
		t.Fatal("sync command must explain who can read the thread before sharing")
	}
	var syncAction slackThreadAction
	check(json.Unmarshal([]byte(prompt["blocks"].([]any)[1].(map[string]any)["elements"].([]any)[0].(map[string]any)["value"].(string)), &syncAction))
	check(s.applyThreadAction(ctx, a, "test", slack.Message{Channel: "CD", User: "Uagent", TS: root}, syncAction))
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
	t.Run("file drafts and reviewed copies", func(t *testing.T) {
		media := &scriptedAICompletionProvider{}
		store := &slackUploadStore{}
		s.SetFiles(NewPMAttachmentService(repository.NewPMAttachmentRepository(f.db), store, nil), media)
		s.api.HTTP.Transport = slackFileTransport(func(req *http.Request) (*http.Response, error) {
			if req.URL.Host == "files.slack.com" {
				return slackFileResponse("\x89PNG\r\n\x1a\n"), nil
			}
			return http.DefaultTransport.RoundTrip(req)
		})
		route, err := repo.EffectiveRoute(ctx, a.ID, "CF")
		check(err)
		request := slack.Message{Type: "app_mention", Channel: "CF", TS: root, User: "Uagent", Text: "<@" + a.Handle + "> create a bug from this screenshot", Files: []slack.File{{ID: "F1", Name: "F1.png"}}}
		a.AIRepliesDisabled = false
		check(s.processPM(ctx, a, "test", route, request))
		if len(media.requests) != 1 || !strings.Contains(fmt.Sprint(prompt["blocks"]), "draft_task") {
			t.Fatalf("missing file draft: %v", prompt)
		}
		draftID := prompt["blocks"].([]any)[0].(map[string]any)["elements"].([]any)[0].(map[string]any)["value"].(string)
		rawDraft, err := repo.Draft(ctx, draftID, a.ID, f.userID)
		check(err)
		var draft slackDraft
		check(json.Unmarshal(rawDraft, &draft))
		if draft.Thread.ChannelLabel != "engineering" || draft.TaskType != "bug" || !strings.Contains(draft.Description, "Observations from Slack files") || strings.Contains(string(rawDraft), "base64") {
			t.Fatal("missing or raw file evidence", draft.Description)
		}
		a.AIRepliesDisabled = true
		request.Files = append(request.Files, slack.File{ID: "F2", Name: "F2.png"})
		request.Text = "<@" + a.Handle + "> attach these files to ENG-142"
		check(s.processPM(ctx, a, "test", route, request))
		if !strings.Contains(fmt.Sprint(prompt), "attach_task_files") || !strings.Contains(fmt.Sprint(prompt), "ENG-142") || len(store.puts) != 0 || len(media.requests) != 1 {
			t.Fatalf("expected private review first: %v", prompt)
		}
		buttons := prompt["blocks"].([]any)[1].(map[string]any)["elements"]
		payload, err := json.Marshal(map[string]any{"type": "block_actions", "trigger_id": "TRfile", "team": map[string]string{"id": a.ExternalAccountID}, "user": map[string]string{"id": "Uagent"}, "channel": map[string]string{"id": "CF"}, "actions": buttons})
		check(err)
		form := []byte(url.Values{"payload": {string(payload)}}.Encode())
		for range 2 {
			_, err = s.Action(ctx, stamp, sign(form), form)
			check(err)
		}
		fileDraft := buttons.([]any)[0].(map[string]any)["value"].(string)
		upload := job("slack-attach:" + a.ID + ":CF:Uagent:" + fileDraft)
		mustExec(t, f.db, "DELETE FROM slack_members WHERE account_id=?", a.ID)
		check(s.shortcutJob(ctx, upload))
		if len(store.puts) != 0 {
			t.Fatal("file copied after the requester's account was unlinked")
		}
		mustExec(t, f.db, "INSERT INTO slack_members(account_id,slack_user,user_id) VALUES (?,'Uagent',?)", a.ID, f.userID)
		check(s.shortcutJob(ctx, upload))
		check(s.shortcutJob(ctx, upload))
		var copied []model.PMAttachment
		check(f.db.Where("entity_id=? AND is_uploaded", task.ID).Find(&copied).Error)
		if len(copied) != 2 || len(store.puts) != 2 || copied[0].UploadedByID != f.userID || store.public {
			t.Fatalf("expected exactly two private files on this task, got %d", len(copied))
		}
	})
	mustExec(t, f.db, "DELETE FROM slack_members WHERE account_id=?", a.ID)
	check(set(first.LinkID, model.SlackLinked, false))
	if active, err := repo.RecordTaskAudience(ctx, a.ID, first.LinkID, true); err != nil || active {
		t.Fatalf("an in-flight membership check reactivated a stopped link: %v", err)
	}
	incoming.TS = "1730000005.000006"
	check(s.ingestComment(ctx, a, "test", incoming))
	check(s.deliverDiscussion(ctx, &replies[0]))
	if len(sent) != 2 {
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

type slackUploadStore struct {
	fakeAttachmentStore
	puts   []string
	public bool
}

func (s *slackUploadStore) PutObject(_ context.Context, key, _ string, _ int64, _ io.Reader, public bool) error {
	s.puts = append(s.puts, key)
	s.public = s.public || public
	return nil
}
