//go:build ee

package service

import (
	"context"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/aipolicy"
	"github.com/helpin-ai/helpin/server/internal/llm"
)

func TestSlackReplyDraftUsesMeteredCompletion(t *testing.T) {
	provider := &scriptedSupportRewriteLLM{response: llm.ChatResponse{Content: `{"content":"Could you share the error message?"}`, FinishReason: "stop"}}
	store := &fakeAIUsageStore{}
	audit := &gatewayFakeAudit{}
	service := &SupportAIService{llmProvider: newTestAICompletionService(t, provider, store).SetGovernance(aipolicy.DefaultRegistry(), audit)}
	if _, err := service.DraftReplyForReview(context.Background(), "workspace", "conversation", "", "draft-click"); err != nil {
		t.Fatal(err)
	}
	if store.reserveCalls != 1 || store.reconcile.Entry.FeatureKey != BillingFeatureSupportAIReply {
		t.Fatalf("draft bypassed AI usage accounting: reserves=%d feature=%s", store.reserveCalls, store.reconcile.Entry.FeatureKey)
	}
	if len(audit.started) != 1 || len(audit.finished) != 1 {
		t.Fatal("draft bypassed AI action auditing")
	}
}
