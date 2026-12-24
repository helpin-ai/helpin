//go:build integration

package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/channels/slack"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func personalSlackFixture(t *testing.T) (*outboxFixture, *SlackService) {
	t.Helper()
	f := newOutboxFixture(t)
	f.account.Provider = "slack"
	mustExec(t, f.db, "UPDATE support_channel_accounts SET provider='slack' WHERE id=?", f.account.ID)
	seedWorkspaceMember(t, f.db, f.userID, f.workspace, f.userID, f.userID+"@example.com", "Sam", model.RoleOwner)
	s := NewSlackService(f.svc, repository.NewSlackRepository(f.db), SlackConfig{ClientID: "client", ClientSecret: "fixture", SigningSecret: "fixture", RedirectURL: "https://helpin.example/oauth/slack/callback"})
	s.comments = NewPMCommentService(repository.NewPMCommentRepository(f.db), repository.NewPMTaskRepository(f.db), nil, nil, nil, nil, repository.NewWorkspaceRepository(f.db), nil)
	s.appURL = "https://helpin.example"
	return f, s
}

func TestSlackPersonalReplyConsentPostgres(t *testing.T) {
	f, s := personalSlackFixture(t)
	ctx := context.Background()
	a := f.account
	mustExec(t, f.db, "INSERT INTO slack_members(account_id,slack_user,user_id) VALUES (?,'U1',?)", a.ID, f.userID)
	var exchanges, revokes int
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth.v2.access":
			exchanges++
			team, id, scope := a.ExternalAccountID, "U1", "chat:write"
			switch r.FormValue("code") {
			case "wrong-team":
				team = "other"
			case "wrong-account":
				id = "U2"
			case "missing":
				scope = "users:read"
			}
			fmt.Fprintf(w, `{"ok":true,"team":{"id":%q},"authed_user":{"id":%q,"scope":%q,"access_token":"personal-fixture","token_type":"user"}}`, team, id, scope)
		case "/auth.revoke":
			if r.Header.Get("Authorization") != "Bearer personal-fixture" {
				t.Error("wrong credential revoked")
			}
			revokes++
			io.WriteString(w, `{"ok":true,"revoked":true}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	defer fake.Close()
	s.api.BaseURL = fake.URL + "/"
	start := func() string {
		t.Helper()
		address, err := s.StartTaskReplyAuthorization(ctx, f.workspace, f.userID)
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(address)
		if err != nil || u.Query().Get("scope") != "" || u.Query().Get("user_scope") != "chat:write" || u.Query().Get("team") != a.ExternalAccountID {
			t.Fatal("incorrect user OAuth request")
		}
		return u.Query().Get("state")
	}
	state := start()
	if err := s.CompleteInstall(ctx, f.workspace, f.userID, state, "other-flow"); !errors.Is(err, ErrChannelInvalid) {
		t.Fatal("consent allowed bot installation")
	}
	if err := s.CompleteTaskReplyAuthorization(ctx, f.workspace, a.ID, state, "wrong-member"); !errors.Is(err, ErrChannelInvalid) || exchanges != 0 {
		t.Fatal("cross-member consent")
	}
	if err := s.CompleteTaskReplyAuthorization(ctx, f.workspace, f.userID, state, "valid"); err != nil {
		t.Fatal(err)
	}
	if err := s.CompleteTaskReplyAuthorization(ctx, f.workspace, f.userID, state, "valid"); !errors.Is(err, ErrChannelInvalid) || exchanges != 1 {
		t.Fatal("replayed consent")
	}
	for _, code := range []string{"wrong-team", "wrong-account", "missing"} {
		if err := s.CompleteTaskReplyAuthorization(ctx, f.workspace, f.userID, start(), code); !errors.Is(err, ErrChannelInvalid) {
			t.Errorf("accepted %s: %v", code, err)
		}
	}
	pref, err := s.NotificationPreferences(ctx, f.workspace, f.userID)
	if err != nil || !pref.TaskRepliesAsUser || !pref.Linked {
		t.Fatalf("missing permission: %v", err)
	}
	var stored string
	if err := f.db.Table("slack_task_reply_grants").Select("token_encrypted").Where("account_id=?", a.ID).Scan(&stored).Error; err != nil || stored == "" || strings.Contains(stored, "personal-fixture") {
		t.Fatal("missing encrypted credential")
	}
	installation, err := s.repo.Installation(ctx, f.workspace)
	if err != nil || installation.TokenEncrypted != a.TokenEncrypted {
		t.Fatal("member flow changed the bot installation")
	}
	pending := start()
	if err := s.DisablePersonalTaskReplies(ctx, f.workspace, f.userID); err != nil {
		t.Fatal(err)
	}
	if err := s.CompleteTaskReplyAuthorization(ctx, f.workspace, f.userID, pending, "valid"); !errors.Is(err, ErrChannelInvalid) {
		t.Fatal("old consent overrode opt-out")
	}
	pref, err = s.NotificationPreferences(ctx, f.workspace, f.userID)
	if err != nil || pref.TaskRepliesAsUser || !pref.Linked || revokes != 1 {
		t.Fatal("revocation changed account link or left personal posting on")
	}
}

func TestSlackPersonalTaskReplyRevocationPostgres(t *testing.T) {
	f, s := personalSlackFixture(t)
	ctx := context.Background()
	grant := slack.UserGrant{ID: "U1", TokenType: "user", Scope: "chat:write", Token: "personal-fixture"}
	authorize := func() {
		t.Helper()
		if err := s.saveReplyGrant(ctx, f.account, f.userID, grant); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want bool) {
		t.Helper()
		var count int64
		if err := f.db.Table("slack_task_reply_grants").Where("account_id=?", f.account.ID).Count(&count).Error; err != nil || (count == 1) != want {
			t.Fatalf("grant present = %v, want %v, err %v", count == 1, want, err)
		}
	}
	revoke := func(eventTime int64) {
		t.Helper()
		body := []byte(fmt.Sprintf(`{"team_id":%q,"event_id":"Erevoke","event_time":%d,"type":"event_callback","event":{"type":"tokens_revoked","tokens":{"oauth":["U1"]}}}`, f.account.ExternalAccountID, eventTime))
		stamp := fmt.Sprint(s.channels.now().Unix())
		mac := hmac.New(sha256.New, []byte(s.cfg.SigningSecret))
		fmt.Fprintf(mac, "v0:%s:%s", stamp, body)
		if _, err := s.AcceptEvent(ctx, stamp, fmt.Sprintf("v0=%x", mac.Sum(nil)), body); err != nil {
			t.Fatal(err)
		}
	}
	authorize()
	revoke(time.Now().Add(-time.Hour).Unix())
	check(true)
	revoke(time.Now().Unix())
	check(false)
	authorize()
	if err := s.channels.accounts.Disconnect(ctx, f.workspace, f.account.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	check(false)
}

func TestSlackPersonalTaskReplyDeliveryPostgres(t *testing.T) {
	f, s := personalSlackFixture(t)
	a := f.account
	ctx := context.Background()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var sent []map[string]any
	var credentials []string
	var rejection string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth.v2.access":
			fmt.Fprintf(w, `{"ok":true,"team":{"id":%q,"name":"Acme"},"access_token":"bot-fixture","bot_user_id":"UBOT","authed_user":{"id":"U1","token_type":"user","scope":"chat:write","access_token":"personal-fixture"}}`, a.ExternalAccountID)
		case "/conversations.info":
			io.WriteString(w, `{"ok":true,"channel":{"id":"C1","is_member":true,"name":"tasks"}}`)
		case "/conversations.replies":
			io.WriteString(w, `{"ok":true,"messages":[{"type":"message","user":"U1","text":"Fixed this","ts":"12.001","thread_ts":"11.001"}]}`)
		case "/users.info":
			fmt.Fprintf(w, `{"ok":true,"user":{"id":"U1","team_id":%q,"name":"Sam"}}`, a.ExternalAccountID)
		case "/chat.postMessage":
			var msg map[string]any
			if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
				t.Error(err)
			}
			credential := r.Header.Get("Authorization")
			credentials = append(credentials, credential)
			if credential == "Bearer personal-fixture" && rejection != "" {
				fmt.Fprintf(w, `{"ok":false,"error":%q}`, rejection)
				return
			}
			sent = append(sent, msg)
			io.WriteString(w, `{"ok":true,"ts":"12.001"}`)
		default:
			t.Errorf("unexpected method %s", r.URL.Path)
		}
	}))
	defer fake.Close()
	s.api.BaseURL = fake.URL + "/"
	workflow := model.PMWorkflow{WorkspaceID: f.workspace, Name: "Workflow"}
	check(f.db.Create(&workflow).Error)
	state := model.PMWorkflowState{WorkflowID: workflow.ID, Name: "Open", StateType: "unstarted"}
	check(f.db.Create(&state).Error)
	task := model.PMTask{WorkspaceID: f.workspace, WorkflowID: workflow.ID, WorkflowStateID: state.ID, DisplayID: 42, Name: "Task"}
	check(f.db.Create(&task).Error)
	thread := model.SlackThread{AccountID: a.ID, Channel: "C1", Root: "11.001"}
	check(s.repo.SaveTaskThread(ctx, thread, task.ID, f.userID, "tasks", model.SlackTwoWay, "", nil))
	d, err := s.repo.Discussion(ctx, a.ID, thread.Channel, thread.Root)
	check(err)
	queue := func(agent string) *model.SupportInboundJob {
		t.Helper()
		comment := model.PMComment{EntityType: "task", EntityID: task.ID, ParentID: &d.CommentID, AuthorID: f.userID, AgentName: agent, Body: "Fixed this"}
		check(f.db.Create(&comment).Error)
		var j model.SupportInboundJob
		check(f.db.Where("channel_account_id=? AND kind='slack_pm_delivery' AND payload::jsonb->>'comment'=?", a.ID, comment.ID).First(&j).Error)
		if strings.Contains(j.Payload, "fixture") || strings.Contains(j.Payload, "Fixed this") {
			t.Fatal("queued secret or body")
		}
		return &j
	}
	before := queue("")
	authorize := func() {
		t.Helper()
		addr, err := s.StartInstall(ctx, f.workspace, f.userID)
		check(err)
		u, err := url.Parse(addr)
		check(err)
		if u.Query().Get("user_scope") != "chat:write" || u.Query().Get("scope") == "" {
			t.Fatal("missing default personal permission")
		}
		check(s.CompleteInstall(ctx, f.workspace, f.userID, u.Query().Get("state"), "install"))
	}
	authorize()
	check(s.deliverDiscussion(ctx, before))
	check(s.deliverDiscussion(ctx, queue("Helpin agent")))
	personal := queue("")
	check(s.deliverDiscussion(ctx, personal))
	check(s.deliverDiscussion(ctx, personal))
	if len(sent) != 3 || credentials[0] != "Bearer bot-fixture" || credentials[1] != "Bearer bot-fixture" || credentials[2] != "Bearer personal-fixture" {
		t.Fatal("incorrect sender for a queued, agent or personal reply")
	}
	m := sent[2]
	if m["thread_ts"] != thread.Root || m["channel"] != thread.Channel || !strings.Contains(fmt.Sprint(m["blocks"]), "via Helpin") || strings.Contains(fmt.Sprint(m["blocks"]), "Sam") {
		t.Fatalf("incorrect personal message %v", m)
	}
	m["type"], m["user"], m["ts"] = "message", "U1", "12.001"
	for _, strip := range []bool{false, true} {
		if strip {
			delete(m, "blocks")
		}
		raw, err := json.Marshal(m)
		check(err)
		var echo slack.Message
		check(json.Unmarshal(raw, &echo))
		if !strip && echo.HumanMessage() {
			t.Error("accepted a Slack echo with the Helpin footer")
		}
		check(s.ingestComment(ctx, a, "test", echo))
	}
	var copied int64
	check(f.db.Table("pm_comments").Where("parent_id=? AND slack_source_key IS NOT NULL", d.CommentID).Count(&copied).Error)
	if copied != 0 {
		t.Fatal("reimported the author's Slack post")
	}
	history, err := s.taskThreadHistory(ctx, a, "test", "C1", &thread, &model.TaskDetail{Task: task})
	check(err)
	if len(history) != 0 {
		t.Fatal("personal reply imported from history")
	}
	stale := queue("")
	authorize()
	check(s.deliverDiscussion(ctx, stale))
	if credentials[3] != "Bearer bot-fixture" {
		t.Fatal("a replacement grant applied retroactively")
	}
	rejection = "ratelimited"
	job := queue("")
	if err := s.deliverDiscussion(ctx, job); err == nil || len(sent) != 4 {
		t.Fatal("temporary error caused a duplicate fallback")
	}
	rejection = "not_in_channel"
	check(s.deliverDiscussion(ctx, job))
	if len(sent) != 5 || !strings.Contains(fmt.Sprint(sent[4]["blocks"]), "Sam") {
		t.Fatal("channel restriction did not use attributed bot fallback")
	}
	pref, err := s.NotificationPreferences(ctx, f.workspace, f.userID)
	check(err)
	if !pref.TaskRepliesAsUser {
		t.Fatal("single channel disabled all personal posting")
	}
	rejection = "token_revoked"
	check(s.deliverDiscussion(ctx, queue("")))
	pref, err = s.NotificationPreferences(ctx, f.workspace, f.userID)
	check(err)
	if len(sent) != 6 || pref.TaskRepliesAsUser || !pref.Linked {
		t.Fatal("revoked credential not removed independently")
	}
}
