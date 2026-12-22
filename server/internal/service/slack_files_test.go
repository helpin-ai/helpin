package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/channels/slack"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestSlackFileRequests(t *testing.T) {
	s := &SlackService{channels: &SupportChannelService{}}
	a := &model.SupportChannelAccount{Handle: "helpin"}
	for _, test := range []struct{ q, want string }{
		{"create a bug from this screenshot", "create"},
		{"summarize this PDF", "ask"},
		{"watch this screen recording and create a task", "create"},
		{"could you please attach these files to ENG-12", "attach"},
		{"what's shown in this image?", "ask"},
		{"why can’t I attach this file to ENG-12?", "ask"},
	} {
		m := slack.Message{Text: "<@helpin> " + test.q, Files: []slack.File{{ID: "F"}}}
		if got := s.slackFileIntent(context.Background(), a, m, true); got != test.want {
			t.Errorf("%q got %s", test.q, got)
		}
	}
	m := slack.Message{ThreadTS: "1", TS: "2", Text: "summarize this PDF", Parent: &slack.Message{Files: []slack.File{{ID: "parent"}}}}
	if err := s.resolveSlackFiles(context.Background(), "", &m); err != nil || len(m.Files) != 1 || m.Files[0].ID != "parent" {
		t.Fatal(err, m.Files)
	}
	m.Files = []slack.File{{ID: "current"}}
	if err := s.resolveSlackFiles(context.Background(), "", &m); err != nil || m.Files[0].ID != "current" {
		t.Fatal("included unrelated parent files")
	}
	m.Files, m.Text = nil, "what’s the latest?"
	if err := s.resolveSlackFiles(context.Background(), "", &m); err != nil || len(m.Files) != 0 {
		t.Fatal("read a file without a reference")
	}
}

type slackFileTransport func(*http.Request) (*http.Response, error)

func (fn slackFileTransport) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

func slackFileResponse(body string) *http.Response {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
}

func TestSlackFileAnalysis(t *testing.T) {
	ctx := context.Background()
	llm := &scriptedAICompletionProvider{}
	s := &SlackService{api: slack.NewClient(), mediaLLM: llm}
	a := &model.SupportChannelAccount{ID: "account", WorkspaceID: "workspace", Handle: "bot"}
	m := slack.Message{Channel: "D1", ChannelType: "im", Type: "message", TS: "1", User: "U", Text: "summarize these files"}
	files := map[string]struct{ mime, body string }{
		"png": {"image/png", "\x89PNG\r\n\x1a\n"},
		"pdf": {"application/pdf", "%PDF-1.7\n..."},
		"mp4": {"video/mp4", "\x00\x00\x00\x18ftypisom"},
		"bad": {"image/png", "not an image"},
	}
	requests := 0
	s.api.HTTP.Transport = slackFileTransport(func(req *http.Request) (*http.Response, error) {
		requests++
		if req.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("missing scoped download token")
		}
		switch req.URL.Host {
		case "slack.com":
			id := req.URL.Query().Get("file")
			return slackFileResponse(fmt.Sprintf(`{"ok":true,"file":{"id":%[1]q,"name":"upload.%[1]s","mimetype":%[2]q,"url_private_download":"https://files.slack.com/%[1]s"}}`, id, files[id].mime)), nil
		case "files.slack.com":
			return slackFileResponse(files[strings.TrimPrefix(req.URL.Path, "/")].body), nil
		}
		return nil, fmt.Errorf("unexpected host")
	})
	m.Files = []slack.File{{ID: "png"}, {ID: "pdf"}, {ID: "mp4"}}
	observation, err := s.analyzeSlackFiles(ctx, a, "test-token", nil, m)
	if err != nil || !strings.Contains(observation, "ok") || len(llm.requests) != 1 {
		t.Fatal(err, observation)
	}
	parts := llm.requests[0].Messages[0].ContentParts
	if len(parts) != 7 || !strings.HasPrefix(parts[2].ImageURL.URL, "data:image/png;") || !strings.HasPrefix(parts[4].File.URL, "data:application/pdf;") || !strings.HasPrefix(parts[6].Text, "data:video/mp4;") {
		t.Fatal("missing media evidence")
	}
	wire, _ := json.Marshal(parts)
	if bytes.Contains(wire, []byte("test-token")) || bytes.Contains(wire, []byte("files.slack.com")) {
		t.Fatal("private Slack credentials reached the provider")
	}
	m.Files = []slack.File{{ID: "bad"}}
	if _, err := s.analyzeSlackFiles(ctx, a, "test-token", nil, m); err == nil || len(llm.requests) != 1 {
		t.Fatal("accepted a fake image")
	}
	before := requests
	m.Files = []slack.File{{ID: "mp4", Size: slackAnalysisBytes + 1}}
	if _, err := s.analyzeSlackFiles(ctx, a, "test-token", nil, m); err == nil {
		t.Fatal("accepted oversized media")
	}
	a.AIRepliesDisabled = true
	m.Files = []slack.File{{ID: "png"}}
	if _, err := s.analyzeSlackFiles(ctx, a, "test-token", nil, m); err == nil || requests != before {
		t.Fatal("read files with AI disabled")
	}
}

func TestSlackAgentFileContext(t *testing.T) {
	ctx := context.Background()
	f := newChannelFixture(t)
	account := f.connect(t, f.workspace)
	account.AIRepliesDisabled = false
	mustExec(t, f.db, slackAgentChatTable)
	s := NewSlackService(f.svc, repository.NewSlackRepository(f.db), SlackConfig{})
	s.authz = authorization.NewAuthzService(f.db, dockChatAdminMemberRepo{}, nil)
	actor, err := s.authz.ResolveActor(ctx, f.workspace, "helpin-member")
	if err != nil {
		t.Fatal(err)
	}
	agent := &slackTestAsk{}
	s.dock = agent
	s.mediaLLM = &scriptedAICompletionProvider{}
	s.api.HTTP.Transport = slackFileTransport(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/api/files.info":
			return slackFileResponse(`{"ok":true,"file":{"id":"FP","mimetype":"application/pdf","name":"spec.pdf","url_private":"https://files.slack.com/doc"}}`), nil
		case "/doc":
			return slackFileResponse("%PDF-1.4"), nil
		case "/api/chat.getPermalink":
			return slackFileResponse(`{"ok":true,"permalink":"https://example.slack.com/archives/D1/p1"}`), nil
		case "/api/agents.sessions.setStatus":
			return slackFileResponse(`{"ok":true}`), nil
		}
		t.Error("unexpected API", req.URL.Path)
		return nil, fmt.Errorf("unexpected request")
	})
	m := slack.Message{Type: "message", Channel: "D1", ChannelType: "im", TS: "1", User: "U", Text: "Which tasks are blocked?", Files: []slack.File{{ID: "FP"}}}
	if err := s.agentQuestion(ctx, account, "test-token", &model.SlackRoute{}, m, actor); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(agent.analysis, "Observations from Slack files") || strings.Contains(agent.analysis, "base64") {
		t.Fatal("missing or raw attachment context")
	}
	var job model.SupportInboundJob
	if err := f.db.Where("kind=?", SlackAgentReplyJob).First(&job).Error; err != nil {
		t.Fatal(err)
	}
	var result slackAgentResult
	if json.Unmarshal([]byte(job.Payload), &result) != nil || !result.Files || len(result.Message.Files) != 0 || strings.Contains(job.Payload, "spec.pdf") {
		t.Fatal("file answer should be private and omit file metadata")
	}
}
