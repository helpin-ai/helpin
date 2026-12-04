package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/channels/slack"
	"github.com/helpin-ai/helpin/server/internal/llm"
	"github.com/helpin-ai/helpin/server/internal/model"
)

func replyDraftTestAction(t *testing.T) SlackAction {
	t.Helper()
	thread := uuid.NewString()
	metadata, err := json.Marshal(feedDraft{Thread: thread, Token: "original-send", BodyBlock: "body_previous", Files: []slack.File{{ID: "keep", Name: "keep.pdf"}, {ID: "remove"}}})
	if err != nil {
		t.Fatal(err)
	}
	var action SlackAction
	raw := fmt.Sprintf(`{"user":{"id":"U1"},"trigger_id":"draft-click","actions":[{"action_id":"feed_draft_reply","value":%q}],"view":{"id":"V1","hash":"original-hash","callback_id":"feed_reply","private_metadata":%q,"state":{"values":{"body_previous":{"value":{"value":"My original draft"}},"destination":{"value":{"selected_option":{"value":"email"}}},"to":{"value":{"value":"customer@example.test"}},"cc":{"value":{"value":"other@example.test"}},"retained":{"value":{"selected_options":[{"value":"keep"}]}},"files":{"value":{"files":[{"id":"new-file","name":"new.pdf"}]}}}}}}`, thread, string(metadata))
	if err := json.Unmarshal([]byte(raw), &action); err != nil {
		t.Fatal(err)
	}
	return action
}

func TestSlackAIDraftCapturesComposerWithoutChangingSendIdentity(t *testing.T) {
	action := replyDraftTestAction(t)
	p, err := captureFeedReplyDraft(action)
	if err != nil {
		t.Fatal(err)
	}
	if p.Body != "My original draft" || p.Destination != "email" || p.To != "customer@example.test" || p.CC != "other@example.test" || p.Draft.Token != "original-send" {
		t.Fatalf("composer state changed: %+v", p)
	}
	files := feedFiles(p)
	if len(files) != 2 || files[0].ID != "keep" || files[1].ID != "new-file" {
		t.Fatalf("attachments changed: %+v", files)
	}
	if p.Kind == "feed_reply" || !p.Submit {
		t.Fatal("draft click must retain form values without dispatching a send")
	}
}

func TestSlackAIDraftRejectsWrongFormAndMissingVersion(t *testing.T) {
	for _, change := range []func(*SlackAction){
		func(v *SlackAction) { v.View.Callback = "feed_manage" },
		func(v *SlackAction) { v.View.Hash = "" },
		func(v *SlackAction) { v.Actions[0].Value = uuid.NewString() },
	} {
		action := replyDraftTestAction(t)
		change(&action)
		if _, err := captureFeedReplyDraft(action); err == nil {
			t.Fatal("unbound modal action accepted")
		}
	}
}

func TestSlackReplyFormHasAIButtonAboveReplyOnRight(t *testing.T) {
	s := &SlackService{channels: &SupportChannelService{inbox: &SupportInboxService{supportAIService: &SupportAIService{llmProvider: &scriptedSupportRewriteLLM{}}}}}
	f := &feedContext{account: &model.SupportChannelAccount{}, conv: &model.SupportConversation{Channel: "widget", AnonymousID: stringPointer("visitor")}}
	p := &feedActionJob{Kind: "feed_reply", Submit: true, Body: "Draft for review", Destination: "widget", Draft: feedDraft{Thread: "thread", Token: "send", BodyBlock: "body_generated"}}
	view, err := s.feedForm(context.Background(), f, p, "")
	if err != nil {
		t.Fatal(err)
	}
	blocks := view["blocks"].([]any)
	found := false
	for i, raw := range blocks {
		block := raw.(map[string]any)
		if block["block_id"] != "body_generated" {
			continue
		}
		if i == 0 {
			t.Fatal("AI control missing above reply")
		}
		above := blocks[i-1].(map[string]any)
		button, ok := above["accessory"].(map[string]any)
		if above["type"] != "section" || !ok || button["action_id"] != feedDraftReplyAction {
			t.Fatalf("AI button is not a right-side accessory: %+v", above)
		}
		found = true
	}
	if !found || view["submit"].(map[string]string)["text"] != "Send reply" {
		t.Fatal("reply field or explicit Send reply action missing")
	}
	f.account.AIRepliesDisabled = true
	view, err = s.feedForm(context.Background(), f, p, "")
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(view)
	if strings.Contains(string(encoded), feedDraftReplyAction) {
		t.Fatal("disabled Slack AI still exposes generation")
	}
}

func TestSlackDraftRestoreUpdatesOnlyComposerAndPreservesState(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/views.update" {
			t.Errorf("unexpected send or API call: %s", r.URL.Path)
		}
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload["hash"] != "drafting-hash" || payload["view_id"] != "V1" {
			t.Error("modal update lost its version binding")
		}
		view := payload["view"].(map[string]any)
		encoded, _ := json.Marshal(view)
		for _, want := range []string{"My original draft", "customer@example.test", "other@example.test", "keep.pdf", "new.pdf", "original-send"} {
			if !strings.Contains(string(encoded), want) {
				t.Errorf("lost composer state %q", want)
			}
		}
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer server.Close()
	s := &SlackService{api: slack.NewClient()}
	s.api.BaseURL = server.URL + "/"
	action := replyDraftTestAction(t)
	p, err := captureFeedReplyDraft(action)
	if err != nil {
		t.Fatal(err)
	}
	p.ViewHash = "drafting-hash"
	f := &feedContext{token: "fixture", account: &model.SupportChannelAccount{}, conv: &model.SupportConversation{Channel: "email", CustomerEmail: stringPointer("customer@example.test")}}
	if err := s.restoreFeedReplyDraft(context.Background(), f, &p); err != nil || calls != 1 {
		t.Fatalf("restore: calls=%d err=%v", calls, err)
	}
}

func TestDraftReplyForReviewUsesComposerBoundary(t *testing.T) {
	provider := &scriptedSupportRewriteLLM{response: llm.ChatResponse{Content: `{"content":"Could you share the error message?"}`, FinishReason: "stop"}}
	svc := &SupportAIService{llmProvider: provider}
	content, err := svc.DraftReplyForReview(context.Background(), "workspace", "conversation", "Ask about the error", "click")
	if err != nil || content != "Could you share the error message?" {
		t.Fatalf("draft: %q, %v", content, err)
	}
	if !provider.lastReq.JSONMode || provider.lastReq.MaxTokens != 900 || provider.lastReq.Reasoning.Effort != "low" {
		t.Fatal("unbounded composer model request")
	}
	if !strings.Contains(provider.lastReq.SystemPrompt, "Do not invent") || !strings.Contains(provider.lastReq.Messages[1].Content, "Ask about the error") {
		t.Fatal("draft context or generation constraints missing")
	}
}

func TestDraftReplyForReviewRejectsInvalidOutput(t *testing.T) {
	for _, output := range []string{`{}`, `{"content":""}`, `{"content":"` + strings.Repeat("x", 2901) + `"}`} {
		svc := &SupportAIService{llmProvider: &scriptedSupportRewriteLLM{response: llm.ChatResponse{Content: output, FinishReason: "stop"}}}
		if _, err := svc.DraftReplyForReview(context.Background(), "workspace", "conversation", "original", "click"); err == nil {
			t.Fatal("invalid draft would replace original text")
		}
	}
	if !staleSlackDraftView(&slack.APIError{Code: "hash_conflict"}) || staleSlackDraftView(errors.New("unexpected")) {
		t.Fatal("incorrect modal race handling")
	}
}

func TestSlackDraftCheckpointRequiresCurrentWorkerLease(t *testing.T) {
	f := newChannelFixture(t)
	job := &model.SupportInboundJob{ID: uuid.NewString(), Kind: SlackFeedActionJob, Status: "processing", LeaseToken: "owner", Payload: "original"}
	if err := f.svc.jobs.Create(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	job.Payload = "generated draft"
	job.LeaseToken = "superseded"
	if err := f.svc.jobs.SavePayload(context.Background(), job); err == nil {
		t.Fatal("superseded worker saved customer text")
	}
	job.LeaseToken = "owner"
	if err := f.svc.jobs.SavePayload(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	var saved model.SupportInboundJob
	if err := f.db.First(&saved, "id = ?", job.ID).Error; err != nil || saved.Payload != "generated draft" {
		t.Fatalf("result was not checkpointed: %q, %v", saved.Payload, err)
	}
}
