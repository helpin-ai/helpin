package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/llm"
	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestSupportReplyReviewHumanRequestIsTerminal(t *testing.T) {
	for _, tc := range []struct {
		name, message, quote string
		progress             bool
	}{
		{"email opt out", "I cannot sign in. No automated replies, please.", "No automated replies", false},
		{"chat before progress", "Je préfère parler à une personne.", "parler à une personne", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			commands, db, meta := setupSupportHandoffCheckTest(t)
			if !tc.progress {
				useEmailSupportConversation(t, db)
			}
			mustExec(t, db, `UPDATE support_messages SET content=? WHERE id='source'`, tc.message)
			mustExec(t, db, `UPDATE support_conversations SET customer_name='Sales Department' WHERE id='conv'`)
			verdict := mustJSON(map[string]any{"allowed": false, "reason": "customer_requested_human", "unsupported_claims": []string{tc.quote}})
			provider := &greetingProvider{response: &llm.ChatResponse{Content: string(verdict), FinishReason: "stop"}}
			commands.supportAIService.llmProvider = provider
			input := json.RawMessage(`{"content":"I can check this. Could you try again?","reply_kind":"clarify","confidence":1}`)
			for _, want := range []string{"escalated", "suppressed"} {
				out, err := commands.executeSupportReply(context.Background(), meta, input, tc.progress)
				if err != nil || !strings.Contains(string(out), `"status":"`+want+`"`) {
					t.Fatalf("outcome = %s, %v, want %s", out, err, want)
				}
			}
			conv := readControlConversation(t, db)
			if conv.CustomerRequestedHumanAt == nil || !supportConversationHumanOwned(conv) || conv.AIActiveRunID != nil {
				t.Fatal("explicit customer request did not transfer ownership")
			}
			messages, err := commands.supportAIService.messageRepo.ListByConversation(context.Background(), "ws", "conv", false)
			if err != nil || len(messages) != 2 || messages[1].SenderType != "ai" || strings.Contains(messages[1].Content, "try again") {
				t.Fatalf("expected a single server acknowledgment, got %+v, %v", messages, err)
			}
			if !tc.progress && messages[1].Content != composeHandoffEmail("", model.DefaultEmailHandoffMessage) {
				t.Fatalf("unexpected email %q", messages[1].Content)
			}
		})
	}
}

func TestSupportReplyReviewRequiresEvidenceForDiagnosis(t *testing.T) {
	for _, tc := range []struct {
		kind, question, draft, claim, guide, correction string
	}{
		{"answer", "Ein Kanal fehlt in der Liste.", "Das liegt meistens an Ihrer Rolle.", "meistens an Ihrer Rolle", "Choose a channel from the list to connect it.", "Welche Meldung sehen Sie?"},
		{"clarify", "Je vois une limite en ajoutant ma vidéo.", "Quel est le message exact ? Cela vient presque toujours du réseau social.", "presque toujours du réseau social", "Networks may have posting limits.", ""},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			commands, db, meta := setupSupportHandoffCheckTest(t)
			ctx := context.Background()
			mustExec(t, db, `UPDATE support_messages SET content=? WHERE id='source'`, tc.question)
			evidence := model.SupportRunEvidence{WorkspaceID: "ws", RunID: "run", EvidenceID: "guide", SourceType: "docs", Content: tc.guide, VectorScore: .99}
			if err := commands.supportRunEvidenceRepo.UpsertBatch(ctx, []model.SupportRunEvidence{evidence}); err != nil {
				t.Fatal(err)
			}
			verdict := mustJSON(map[string]any{"allowed": false, "reason": "unsupported_diagnosis", "unsupported_claims": []string{tc.claim}})
			provider := &scriptedSupportRewriteLLM{response: llm.ChatResponse{Content: string(verdict)}}
			commands.supportAIService.llmProvider = provider
			// A real guide and a valid claim map can still leave an unsupported
			// diagnosis outside the mapped claim, even inside a clarification.
			input := mustJSON(map[string]any{"content": tc.draft, "reply_kind": tc.kind, "confidence": .99, "source_doc_ids": []string{"guide"}, "claims": []AIResponseClaim{{Text: tc.guide, EvidenceIDs: []string{"guide"}}}})
			out, err := commands.executeSupportSendReply(ctx, meta, input)
			if err != nil || !strings.Contains(string(out), `"status":"rewrite_required"`) || !strings.Contains(string(out), `"reason":"unsupported_diagnosis"`) || !strings.Contains(string(out), "focused clarification") {
				t.Fatalf("cause was not held for clarification: %s %v", out, err)
			}
			var sent supportReplyReviewInput
			if len(provider.lastReq.Messages) != 1 || json.Unmarshal([]byte(provider.lastReq.Messages[0].Content), &sent) != nil || sent.CustomerMessage != tc.question || sent.Reply != tc.draft || len(sent.CitedKnowledge) != 1 || sent.CitedKnowledge[0] != tc.guide || sent.AccountVerified {
				t.Fatalf("review input = %+v", sent)
			}
			want := "escalated"
			if tc.correction != "" {
				provider.response.Content = `{"allowed":true,"reason":"","unsupported_claims":[]}`
				input = mustJSON(map[string]any{"content": tc.correction, "reply_kind": "clarify", "confidence": 1})
				want = "sent"
			}
			out, err = commands.executeSupportSendReply(ctx, meta, input)
			if err != nil || !strings.Contains(string(out), `"status":"`+want+`"`) {
				t.Fatalf("retry outcome = %s %v, want %s", out, err, want)
			}
			messages, err := commands.supportAIService.messageRepo.ListByConversation(ctx, "ws", "conv", false)
			if err != nil || len(messages) != 2 || strings.Contains(messages[1].Content, tc.claim) || (tc.correction != "" && messages[1].Content != tc.correction) {
				t.Fatalf("public replies = %+v, %v", messages, err)
			}
		})
	}
}

func TestSupportReplyReviewExcludesUnrelatedAndPrivateEvidence(t *testing.T) {
	reply := &AIResponseContract{Content: "Which message do you see?", SourceDocIDs: []string{"private", "account", "oversized"}}
	input := newSupportReplyReview("Upload failed", reply, []KnowledgeSearchResult{
		{ID: "other", Content: "Unrelated"},
		{ID: "private", IsInternal: true, Content: "Private notes"},
		{ID: "account", SourceType: "external_mcp", Content: "Raw account data"},
		{ID: "oversized", Content: strings.Repeat("x", 13000)},
	})
	if len(input.CitedKnowledge) != 0 || input.AccountVerified {
		t.Fatalf("unexpected review context: %+v", input)
	}
}
