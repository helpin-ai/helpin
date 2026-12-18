package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/aipolicy"
	"github.com/helpin-ai/helpin/server/internal/llm"
	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestCoverageAnalysisFailureClassRetainsCompletionCause(t *testing.T) {
	provider := &scriptedAICompletionProvider{responses: map[string]*llm.ChatResponse{
		"z-ai/glm-5.3-flash:exacto": {FinishReason: "length"},
		"openai/gpt-6-luna":         {FinishReason: "length"},
	}}
	completion := NewAICompletionService(provider, NewCommunityAIUsage(&recordingCommunityUsage{}), DefaultAICompletionRouteRegistry())
	analyzer := NewSupportCoverageDailyAnalyzer(completion, "", "")
	_, _, err := analyzer.AnalyzeConversation(context.Background(), CoverageConversationAnalysisInput{
		WorkspaceID: "ws-1", ConversationID: "source", TranscriptHash: "hash",
	})
	if !errors.Is(err, errIncompleteAICompletion) || coverageAnalysisFailureClass(err) != model.CoverageFailureLLMContract {
		t.Fatalf("truncated replies should be contract failures: %v", err)
	}
	for cause, want := range map[error]string{
		model.ErrPricingConfigurationMissing:  model.CoverageFailureConfiguration,
		model.ErrModelUnavailableUnderPricing: model.CoverageFailureConfiguration,
		model.ErrAIAllowanceExhausted:         model.CoverageFailureLLMPreflight,
		context.DeadlineExceeded:              model.CoverageFailureLLMProvider,
	} {
		if got := coverageAnalysisFailureClass(fmt.Errorf("completion: %w", cause)); got != want {
			t.Errorf("%v classified as %s, want %s", cause, got, want)
		}
	}
}

func TestCoverageAnalysisUsesFallbackWhenStrictSchemaHasNoCompatibleEndpoint(t *testing.T) {
	provider := &scriptedAICompletionProvider{
		errors: map[string]error{
			"z-ai/glm-5.3-flash:exacto": &llm.ProviderError{Provider: "openrouter", StatusCode: http.StatusNotFound,
				Message: `{"error":{"message":"No endpoints found that support the requested parameters"}}`},
		},
		responses: map[string]*llm.ChatResponse{"openai/gpt-6-luna": {Content: coverageTestGapJSON}},
	}
	completion := NewAICompletionService(provider, NewCommunityAIUsage(&recordingCommunityUsage{}), DefaultAICompletionRouteRegistry()).
		SetGovernance(aipolicy.DefaultRegistry(), nil)
	analyzer := NewSupportCoverageDailyAnalyzer(completion, "", "")
	result, _, err := analyzer.AnalyzeConversation(context.Background(), CoverageConversationAnalysisInput{
		WorkspaceID: "ws-1", ConversationID: "c-1", TranscriptHash: "hash",
		Messages: []CoverageConversationMessage{{ID: "m-1", SenderType: "customer", Content: "How do I update my billing details?"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || !result.HasGap || len(provider.requests) != 2 {
		t.Fatalf("result = %+v, model calls = %d; want fallback analysis", result, len(provider.requests))
	}
	for _, request := range provider.requests {
		if !request.JSONSchemaStrict || len(request.JSONSchema) == 0 {
			t.Fatal("fallback must retain the strict analysis contract")
		}
	}
}
