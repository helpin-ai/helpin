package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/aipolicy"
	"github.com/helpin-ai/helpin/server/internal/llm"
	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestCoverageAnalysisFailureClassRetainsCompletionCause(t *testing.T) {
	provider := &scriptedAICompletionProvider{responses: map[string]*llm.ChatResponse{
		improvementFlash: {FinishReason: "length"},
	}}
	completion := NewAICompletionService(provider, NewCommunityAIUsage(&recordingCommunityUsage{}), DefaultAICompletionRouteRegistry())
	analyzer := NewSupportCoverageDailyAnalyzer(completion, "", "")
	_, _, err := analyzer.AnalyzeConversation(context.Background(), CoverageConversationAnalysisInput{
		WorkspaceID: "ws-1", ConversationID: "source", TranscriptHash: "hash",
	})
	if !errors.Is(err, errIncompleteAICompletion) || coverageAnalysisFailureClass(err) != model.CoverageFailureLLMContract {
		t.Fatalf("truncated replies should be contract failures: %v", err)
	}
	if len(provider.requests) != 2 || provider.requests[0].Model != improvementFlash ||
		provider.requests[1].Model != improvementFlash {
		t.Fatal("expected only one repair on Flash")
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

func TestCoverageProviderFailureStaysOnTheScheduledRetryPath(t *testing.T) {
	provider := &scriptedAICompletionProvider{
		errors: map[string]error{
			improvementFlash: &llm.ProviderError{Provider: "openrouter", StatusCode: http.StatusNotFound,
				Message: `{"error":{"message":"No endpoints found that support the requested parameters"}}`},
		},
	}
	completion := NewAICompletionService(provider, NewCommunityAIUsage(&recordingCommunityUsage{}), DefaultAICompletionRouteRegistry()).
		SetGovernance(aipolicy.DefaultRegistry(), nil)
	analyzer := NewSupportCoverageDailyAnalyzer(completion, "", "")
	result, _, err := analyzer.AnalyzeConversation(context.Background(), CoverageConversationAnalysisInput{
		WorkspaceID: "ws-1", ConversationID: "c-1", TranscriptHash: "hash",
		Messages: []CoverageConversationMessage{{ID: "m-1", SenderType: "customer", Content: "How do I update my billing details?"}},
	})
	if !errors.Is(err, provider.errors[improvementFlash]) || result != nil ||
		coverageAnalysisFailureClass(err) != model.CoverageFailureLLMProvider {
		t.Fatalf("want a retryable provider failure, got result=%+v err=%v", result, err)
	}
	if len(provider.requests) != 1 || provider.requests[0].Model != improvementFlash {
		t.Fatal("a provider failure must not trigger an immediate repeat or a different model")
	}
	assertFlashProviderOptions(t, provider.requests[0].ProviderOptions)
}

func TestCoverageLiveMatchingReservesSolForValidUncertainty(t *testing.T) {
	const (
		match = `{"match_id":"billing","confidence":0.95}`
		none  = `{"match_id":"none","confidence":0.7}`
		weak  = `{"match_id":"billing","confidence":0.69}`
	)
	for _, tt := range []struct {
		name    string
		answers []string
		finish  string
		want    coverageNeedVerdict
		review  bool
		failed  bool
	}{
		{name: "clear match", answers: []string{match}, want: coverageNeedVerdict{Decided: true, MatchID: "billing"}},
		{name: "clear nonmatch", answers: []string{none}, want: coverageNeedVerdict{Decided: true}},
		{name: "resolved match", answers: []string{weak, match}, review: true, want: coverageNeedVerdict{Decided: true, MatchID: "billing"}},
		{name: "resolved nonmatch", answers: []string{weak, none}, review: true, want: coverageNeedVerdict{Decided: true}},
		{name: "still unclear", answers: []string{weak, weak}, review: true},
		{name: "invalid review", answers: []string{weak, "{}"}, review: true, failed: true},
		{name: "provider unavailable", failed: true},
		{name: "truncated", answers: []string{weak}, finish: "length", failed: true},
		{name: "missing confidence", answers: []string{`{"match_id":"billing"}`}, failed: true},
		{name: "null confidence", answers: []string{`{"match_id":"billing","confidence":null}`}, failed: true},
		{name: "unknown candidate", answers: []string{`{"match_id":"other","confidence":0.3}`}, failed: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			provider := &scriptedImprovementJudge{answers: tt.answers}
			if tt.finish != "" {
				provider.finishes = []string{tt.finish}
			}
			judge := coverageNeedJudge{llmProvider: provider}
			got, err := judge.Match(context.Background(), "ws", "source", "Change the billing address",
				[]coverageNeedCandidate{{ID: "billing", Need: "Update invoice address"}})
			if got != tt.want || (err != nil) != tt.failed {
				t.Fatalf("got %+v, %v, want %+v, failed=%v", got, err, tt.want, tt.failed)
			}
			want := []string{improvementMatch}
			if tt.review {
				want = append(want, improvementAdjudicate)
			}
			if !slices.Equal(provider.operations, want) {
				t.Fatalf("operations %v, want %v", provider.operations, want)
			}
		})
	}
}
