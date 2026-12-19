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
		improvementFlash:    {FinishReason: "length"},
		"openai/gpt-6-luna": {FinishReason: "length"},
	}}
	completion := NewAICompletionService(provider, NewCommunityAIUsage(&recordingCommunityUsage{}), DefaultAICompletionRouteRegistry())
	analyzer := NewSupportCoverageDailyAnalyzer(completion, "", "")
	_, _, err := analyzer.AnalyzeConversation(context.Background(), CoverageConversationAnalysisInput{
		WorkspaceID: "ws-1", ConversationID: "source", TranscriptHash: "hash",
	})
	if !errors.Is(err, errIncompleteAICompletion) || coverageAnalysisFailureClass(err) != model.CoverageFailureLLMContract {
		t.Fatalf("truncated replies should be contract failures: %v", err)
	}
	if len(provider.requests) != 3 || provider.requests[0].Model != improvementFlash ||
		provider.requests[1].Model != improvementFlash || provider.requests[2].Model != "openai/gpt-6-luna" {
		t.Fatal("expected Flash, one Flash repair and a single Luna fallback")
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
	result, _, err := analyzer.analyzeConversation(context.Background(), CoverageConversationAnalysisInput{
		WorkspaceID: "ws-1", ConversationID: "c-1", TranscriptHash: "hash",
		Messages: []CoverageConversationMessage{{ID: "m-1", SenderType: "customer", Content: "How do I update my billing details?"}},
	}, &model.CoverageAnalysisAttempt{})
	if !errors.Is(err, provider.errors[improvementFlash]) || result != nil ||
		coverageAnalysisFailureClass(err) != model.CoverageFailureLLMProvider {
		t.Fatalf("want a retryable provider failure, got result=%+v err=%v", result, err)
	}
	if len(provider.requests) != 1 || provider.requests[0].Model != improvementFlash {
		t.Fatal("a provider failure must not trigger an immediate repeat or a different model")
	}
	assertFlashProviderOptions(t, provider.requests[0].ProviderOptions)
}

func TestCoverageProviderFallbackAfterFlashRetry(t *testing.T) {
	const luna = "openai/gpt-6-luna"
	for _, tt := range []struct {
		name string
		err  *llm.ProviderError
	}{
		{"no compatible endpoint", &llm.ProviderError{Provider: "openrouter", StatusCode: 404, Message: "No endpoints found that support the requested parameters"}},
		{"rate limit", &llm.ProviderError{StatusCode: http.StatusTooManyRequests}},
		{"provider timeout", &llm.ProviderError{Err: context.DeadlineExceeded}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			provider := &scriptedAICompletionProvider{
				errors:    map[string]error{improvementFlash: tt.err},
				responses: map[string]*llm.ChatResponse{luna: {Content: coverageTestGapJSON}},
			}
			analyzer := NewSupportCoverageDailyAnalyzer(provider, "", "")
			got, _, err := analyzer.AnalyzeConversation(context.Background(), CoverageConversationAnalysisInput{
				WorkspaceID: "ws-1", ConversationID: "source", TranscriptHash: "hash",
			})
			if err != nil || got == nil || !got.HasGap {
				t.Fatalf("Luna failed to recover the finding: %+v, %v", got, err)
			}
			if len(provider.requests) != 3 || provider.requests[0].Model != improvementFlash ||
				provider.requests[1].Model != improvementFlash || provider.requests[2].Model != luna {
				t.Fatal("expected exactly two Flash requests followed by Luna")
			}
		})
	}
}

func TestCoverageProviderFailuresThatMustNotSwitchModels(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
	}{
		{"unauthorized", &llm.ProviderError{StatusCode: http.StatusUnauthorized}},
		{"provider credits", &llm.ProviderError{StatusCode: http.StatusPaymentRequired, Err: llm.ErrInsufficientCredits}},
		{"workspace allowance", model.ErrAIAllowanceExhausted},
		{"pricing", model.ErrPricingConfigurationMissing},
		{"missing configuration", &llm.ProviderError{Kind: llm.ProviderErrorUnavailable, Message: "API key not configured"}},
		{"cancelled", context.Canceled},
		{"audit timeout", fmt.Errorf("start AI completion audit: %w", context.DeadlineExceeded)},
		{"unrelated failure", errors.New("usage store unavailable")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			provider := &scriptedAICompletionProvider{errors: map[string]error{improvementFlash: tt.err}}
			analyzer := NewSupportCoverageDailyAnalyzer(provider, "", "")
			_, _, err := analyzer.AnalyzeConversation(context.Background(), CoverageConversationAnalysisInput{
				WorkspaceID: "ws-1", ConversationID: "source", TranscriptHash: "hash",
			})
			if !errors.Is(err, tt.err) || len(provider.requests) != 1 || provider.requests[0].Model != improvementFlash {
				t.Fatalf("expected only the original Flash failure, got %v after %d requests", err, len(provider.requests))
			}
		})
	}
}

func TestCoverageProviderRetryRespectsCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	provider := &scriptedAICompletionProvider{}
	analyzer := NewSupportCoverageDailyAnalyzer(provider, "", "")
	_, _, err := analyzer.AnalyzeConversation(ctx, CoverageConversationAnalysisInput{
		WorkspaceID: "ws-1", ConversationID: "source", TranscriptHash: "hash",
	})
	if !errors.Is(err, context.Canceled) || len(provider.requests) != 0 {
		t.Fatalf("cancelled analysis: %v after %d requests", err, len(provider.requests))
	}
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
