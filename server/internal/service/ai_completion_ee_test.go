//go:build ee

package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/helpin-ai/helpin/server/ee/pricing"
	"github.com/helpin-ai/helpin/server/internal/aipolicy"
	"github.com/helpin-ai/helpin/server/internal/llm"
	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestAICompletionServiceGovernanceRequiresAndAuditsCoverageAction(t *testing.T) {
	provider := &scriptedAICompletionProvider{}
	audit := &gatewayFakeAudit{}
	service := newTestAICompletionService(t, provider, &fakeAIUsageStore{}).
		SetGovernance(aipolicy.DefaultRegistry(), audit)
	request := AICompletionRequest{
		WorkspaceID: "ws-1", FeatureKey: BillingFeatureCoverageGapAnalysis,
		IdempotencyKey: "coverage:1", Chat: llm.ChatRequest{MaxTokens: 100},
	}
	if _, err := service.Complete(context.Background(), request); !errors.Is(err, aipolicy.ErrActionRequired) {
		t.Fatalf("missing action error = %v, want ErrActionRequired", err)
	}
	if len(provider.requests) != 0 {
		t.Fatalf("provider requests = %d, want 0", len(provider.requests))
	}

	request.ActionKey = aipolicy.ActionSupportCoverageAnalyze
	if _, err := service.Complete(context.Background(), request); err != nil {
		t.Fatalf("Complete governed coverage: %v", err)
	}
	if len(audit.started) != 1 || len(audit.finished) != 1 {
		t.Fatalf("audit start/finish = %d/%d, want 1/1", len(audit.started), len(audit.finished))
	}
	if audit.started[0].Category != string(aipolicy.CategorySupportAI) ||
		audit.started[0].Origin != "coverage" {
		t.Fatalf("coverage audit = %+v", audit.started[0])
	}
}

func newTestAICompletionService(t *testing.T, provider llm.Provider, store *fakeAIUsageStore) *AICompletionService {
	t.Helper()
	catalog, err := pricing.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	return NewAICompletionService(provider, NewAIUsageService(catalog, store, nil), DefaultAICompletionRouteRegistry())
}

func TestAICompletionServiceUsesFeatureDefaultAndReconcilesExactRoute(t *testing.T) {
	store := &fakeAIUsageStore{}
	provider := &scriptedAICompletionProvider{}
	service := newTestAICompletionService(t, provider, store)

	response, err := service.Complete(context.Background(), validAICompletionRequest())
	if err != nil {
		t.Fatal(err)
	}
	if response.Content != "ok" || len(provider.requests) != 1 {
		t.Fatalf("response=%#v requests=%d", response, len(provider.requests))
	}
	request := provider.requests[0]
	if request.Provider != "openrouter" || request.Model != "z-ai/glm-5.3-flash:exacto" {
		t.Fatalf("resolved request = %q/%q", request.Provider, request.Model)
	}
	if store.reconcile.Entry.Provider != "openrouter" || store.reconcile.Entry.CanonicalModel != "glm-5.3-flash" {
		t.Fatalf("ledger route = %#v", store.reconcile.Entry)
	}
}

func TestAICompletionServiceRetriesDeclaredFallbackAfterRetryableProviderFailure(t *testing.T) {
	store := &fakeAIUsageStore{}
	provider := &scriptedAICompletionProvider{errors: map[string]error{
		"z-ai/glm-5.3-flash:exacto": &llm.ProviderError{Provider: "openrouter", StatusCode: 429},
	}}
	service := newTestAICompletionService(t, provider, store)

	response, err := service.Complete(context.Background(), validAICompletionRequest())
	if err != nil {
		t.Fatal(err)
	}
	if response.Content != "ok" || len(provider.requests) != 2 {
		t.Fatalf("response=%#v requests=%#v", response, provider.requests)
	}
	if provider.requests[1].Model != "openai/gpt-6-luna" {
		t.Fatalf("fallback model = %q", provider.requests[1].Model)
	}
	if store.releasedID == "" {
		t.Fatal("failed primary reservation was not released")
	}
}

func TestAICompletionServiceDoesNotFallbackAfterNonRetryableProviderFailure(t *testing.T) {
	provider := &scriptedAICompletionProvider{errors: map[string]error{
		"z-ai/glm-5.3-flash:exacto": &llm.ProviderError{Provider: "openrouter", StatusCode: 400},
	}}
	service := newTestAICompletionService(t, provider, &fakeAIUsageStore{})

	_, err := service.Complete(context.Background(), validAICompletionRequest())
	if err == nil {
		t.Fatal("Complete() error = nil")
	}
	if len(provider.requests) != 1 {
		t.Fatalf("provider requests = %d, want 1", len(provider.requests))
	}
}

func TestAICompletionServiceRejectsIncompleteOutputAndUsesFallback(t *testing.T) {
	provider := &scriptedAICompletionProvider{responses: map[string]*llm.ChatResponse{
		"z-ai/glm-5.3-flash:exacto": {
			Content: "partial", FinishReason: "length",
			TokensUsed: llm.TokenUsage{InputTokensTotal: 10, CompletionTokensTotal: 100, OutputTokens: 100},
		},
	}}
	service := newTestAICompletionService(t, provider, &fakeAIUsageStore{})
	request := validAICompletionRequest()
	request.RequireComplete = true

	response, err := service.Complete(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if response.Content != "ok" || len(provider.requests) != 2 {
		t.Fatalf("response=%#v requests=%d", response, len(provider.requests))
	}
}

func TestAICompletionServiceRejectsMissingIdentityAndTechnicalChatOverrides(t *testing.T) {
	service := newTestAICompletionService(t, &scriptedAICompletionProvider{}, &fakeAIUsageStore{})
	for _, request := range []AICompletionRequest{
		{},
		{WorkspaceID: "ws", FeatureKey: BillingFeatureCRMSummary},
		{
			WorkspaceID: "ws", FeatureKey: BillingFeatureCRMSummary, IdempotencyKey: "key",
			Chat: llm.ChatRequest{Provider: "openai", Model: "gpt-5.5"},
		},
	} {
		if _, err := service.Complete(context.Background(), request); err == nil {
			t.Fatalf("Complete(%#v) error = nil", request)
		}
	}
}

func TestAICompletionServiceDoesNotFallbackOnUsagePreflightFailure(t *testing.T) {
	store := &fakeAIUsageStore{reserveErr: model.ErrAIUsageExhausted}
	provider := &scriptedAICompletionProvider{}
	service := newTestAICompletionService(t, provider, store)

	_, err := service.Complete(context.Background(), validAICompletionRequest())
	if !errors.Is(err, model.ErrAIUsageExhausted) {
		t.Fatalf("Complete() error = %v", err)
	}
	if len(provider.requests) != 0 {
		t.Fatalf("provider requests = %d, want 0", len(provider.requests))
	}
}

func TestAICompletionServiceAppliesPerRouteOpenRouterProviderSelection(t *testing.T) {
	catalog, err := pricing.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	provider := &scriptedAICompletionProvider{errors: map[string]error{
		"deepseek/deepseek-v4-flash-0731": &llm.ProviderError{Provider: "openrouter", StatusCode: 429},
	}}
	registry := NewAICompletionRouteRegistry(CRMCompletionRouteConfig{
		Primary: AICompletionRoute{
			Provider: "openrouter", Model: "deepseek/deepseek-v4-flash-0731", OpenRouterProvider: "together",
		},
		Fallback: AICompletionRoute{
			Provider: "openrouter", Model: "openai/gpt-5.6-luna", OpenRouterProvider: "openai",
		},
	})
	service := NewAICompletionService(provider, NewAIUsageService(catalog, &fakeAIUsageStore{}, nil), registry)
	request := validAICompletionRequest()
	request.Chat.ProviderOptions = json.RawMessage(`{"require_parameters":true}`)

	if _, err := service.Complete(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	if len(provider.requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(provider.requests))
	}
	for index, wantProvider := range []string{"together", "openai"} {
		var options struct {
			Order             []string `json:"order"`
			AllowFallbacks    bool     `json:"allow_fallbacks"`
			RequireParameters bool     `json:"require_parameters"`
		}
		if err := json.Unmarshal(provider.requests[index].ProviderOptions, &options); err != nil {
			t.Fatalf("request %d provider options: %v", index, err)
		}
		if len(options.Order) != 1 || options.Order[0] != wantProvider || options.AllowFallbacks || !options.RequireParameters {
			t.Fatalf("request %d provider options = %#v", index, options)
		}
	}
}

func TestAICompletionServiceCleansUpCanceledRewrite(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store := &cancelAwareRewriteStore{}
	audit := &cancelAwareRewriteAudit{}
	catalog, err := pricing.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	provider := &cancelRewriteProvider{cancel: cancel}
	svc := NewAICompletionService(provider, NewAIUsageService(catalog, store, nil), DefaultAICompletionRouteRegistry()).SetGovernance(aipolicy.DefaultRegistry(), audit)
	_, err = svc.Complete(ctx, AICompletionRequest{
		WorkspaceID: "ws-1", FeatureKey: BillingFeatureSupportReplyRewrite,
		IdempotencyKey: "rewrite:cancel", Chat: llm.ChatRequest{MaxTokens: 900},
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want deadline exceeded", err)
	}
	if store.releasedID == "" {
		t.Error("timed-out rewrite reservation was not released")
	}
	if len(audit.finished) != 1 {
		t.Errorf("audit finishes = %d, want 1", len(audit.finished))
	}
}

type cancelAwareRewriteStore struct{ fakeAIUsageStore }

func (s *cancelAwareRewriteStore) Release(ctx context.Context, id, reason string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.fakeAIUsageStore.Release(ctx, id, reason)
}

type improvementRequestBody struct {
	Model          string              `json:"model"`
	Temperature    json.RawMessage     `json:"temperature"`
	MaxTokens      int                 `json:"max_tokens"`
	Provider       json.RawMessage     `json:"provider"`
	Reasoning      llm.ReasoningConfig `json:"reasoning"`
	ResponseFormat struct {
		Type       string `json:"type"`
		JSONSchema struct {
			Strict bool `json:"strict"`
		} `json:"json_schema"`
	} `json:"response_format"`
}

func TestImprovementFlashOpenRouterRequest(t *testing.T) {
	var body improvementRequestBody
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"deepseek/deepseek-v4.1-flash-1214","choices":[{"message":{"content":"{}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":35,"completion_tokens":12}}`))
	}))
	defer server.Close()
	store := &fakeAIUsageStore{}
	audit := &gatewayFakeAudit{}
	provider := llm.NewOpenAIProvider("test", server.URL, "")
	judge := improvementJudge{provider: newTestAICompletionService(t, provider, store).SetGovernance(aipolicy.DefaultRegistry(), audit)}
	usage, failure := judge.complete(context.Background(), "ws-1", improvementMatch, "key", "match", struct{}{}, map[string]any{"type": "object"}, 200, func(*llm.ChatResponse) error { return nil })
	if failure != "" || len(usage) != 1 || usage[0].Input != 35 || usage[0].Output != 12 {
		t.Fatalf("unexpected usage: %+v, %s", usage, failure)
	}
	if body.Model != "deepseek/deepseek-v4.1-flash-1214:nitro" || body.Reasoning.Enabled == nil || *body.Reasoning.Enabled ||
		body.ResponseFormat.Type != "json_schema" || !body.ResponseFormat.JSONSchema.Strict {
		t.Fatalf("unexpected improvement model or schema: %+v", body)
	}
	assertFlashProviderOptions(t, body.Provider)
	if len(audit.started) != 1 || audit.started[0].Model != body.Model || store.reconcile.Entry.CanonicalModel != "deepseek-v4.1-flash-1214" || store.reconcile.Entry.ModelTier != "small" {
		t.Fatalf("unexpected audit or billing: %+v, %+v", audit.started, store.reconcile.Entry)
	}
}

func TestCoverageLiveOpenRouterRequestsAndUsage(t *testing.T) {
	// Use the worker's HTTP adapter and hosted metering with synthetic replies.
	steps := []struct {
		operation, model string
		maxTokens        int
		finish, content  string
	}{
		{improvementAnalyze, improvementFlash, coverageAnalyzeMaxTokens, "length", coverageTestGapJSON},
		{improvementAnalyze, improvementFlash, coverageAnalyzeMaxTokens, "stop", "{}"},
		{improvementAnalyzeFallback, "openai/gpt-6-luna", coverageAnalyzeMaxTokens, "stop", coverageTestGapJSON},
		{improvementRefine, improvementFlash, coverageRefineMaxTokens, "stop", coverageTestGapJSON},
		{improvementMatch, improvementFlash, coverageJudgeMaxTokens, "stop", `{"match_id":"none","confidence":0.4}`},
		{improvementAdjudicate, improvementSol, improvementOutputLimit(improvementAdjudicate, 1), "stop", `{"match_id":"invoice","confidence":0.99}`},
	}
	var mu sync.Mutex
	var requests []improvementRequestBody
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var body improvementRequestBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(requests) >= len(steps) {
			t.Errorf("unexpected request %d: %v", len(requests), err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		step := steps[len(requests)]
		requests = append(requests, body)
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{
			"model":   body.Model,
			"choices": []map[string]any{{"finish_reason": step.finish, "message": map[string]string{"content": step.content}}},
			"usage":   map[string]int{"prompt_tokens": 35, "completion_tokens": 12},
		}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	router, _ := llm.NewSupportRouter("", "", "", "test", server.URL)
	audit, store := &gatewayFakeAudit{}, &fakeAIUsageStore{}
	completion := newTestAICompletionService(t, router, store).SetGovernance(aipolicy.DefaultRegistry(), audit)
	analyzer := NewSupportCoverageDailyAnalyzer(completion, "", "")
	ctx := context.Background()
	input := CoverageConversationAnalysisInput{
		WorkspaceID: "ws", ConversationID: "conversation", TranscriptHash: "one",
		Messages: []CoverageConversationMessage{{ID: "message", SenderType: "customer", Content: "How do I update billing?"}},
	}
	result, _, err := analyzer.AnalyzeConversation(ctx, input)
	if err != nil || result == nil || !result.HasGap {
		t.Fatalf("analysis failed: %v", err)
	}
	refineCtx := WithAIUsageMetering(ctx, AIUsageMeteringContext{WorkspaceID: "ws", IdempotencyKey: "refine"})
	if _, err := analyzer.RefineFixBundleWithKnowledge(refineCtx, *result, []CoverageKnowledgeCandidate{{Title: "Invoices"}}); err != nil {
		t.Fatal(err)
	}
	got, err := analyzer.needJudge().Match(ctx, "ws", "source", result.CustomerNeed,
		[]coverageNeedCandidate{{ID: "invoice", Need: "Change billing details"}})
	if err != nil || !got.Decided || got.MatchID != "invoice" {
		t.Fatalf("ambiguous match: %+v, %v", got, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(requests) != len(steps) || len(audit.started) != len(steps) || len(store.reconciles) != len(steps) {
		t.Fatalf("requests=%d audits=%d settlements=%d", len(requests), len(audit.started), len(store.reconciles))
	}
	seen := map[string]bool{}
	for i, req := range requests {
		step, event, usage := steps[i], audit.started[i], store.reconciles[i].Entry
		if req.Model != step.model || req.MaxTokens != step.maxTokens ||
			req.ResponseFormat.Type != "json_schema" || !req.ResponseFormat.JSONSchema.Strict {
			t.Fatalf("unexpected request %d: %+v", i, req)
		}
		if event.Model != req.Model || event.ActionKey != improvementAction(step.operation) ||
			seen[event.IdempotencyKey] || usage.IdempotencyKey != event.IdempotencyKey+":usage" {
			t.Fatalf("incorrect audit or metering identity at %d", i)
		}
		seen[event.IdempotencyKey] = true
		if req.Model == improvementFlash {
			assertFlashProviderOptions(t, req.Provider)
			if req.Reasoning.Enabled == nil || *req.Reasoning.Enabled || usage.ModelTier != "small" {
				t.Fatalf("incorrect Flash configuration at %d", i)
			}
			continue
		}
		if len(req.Temperature) != 0 || req.Reasoning.Enabled != nil || string(req.Provider) != coverageStrictSchemaProviderOptions {
			t.Fatalf("unexpected OpenAI request settings at %d: %+v", i, req)
		}
		if step.operation == improvementAnalyzeFallback {
			if usage.ModelTier != "small" || usage.CanonicalModel != "gpt-6-luna" || event.ActionKey != aipolicy.ActionSupportCoverageAnalyze {
				t.Fatal("Luna fallback must be metered as small-tier coverage analysis")
			}
		} else if usage.ModelTier != "large" {
			t.Fatal("Sol must retain large-tier usage")
		}
	}
}

func TestImprovementBudgetStopsBeforeProviderAndMetersActualUsage(t *testing.T) {
	for _, op := range []string{improvementAnalyze, improvementAnalyzeFallback, improvementRefine, improvementMatch, improvementAdjudicate, improvementPropose, improvementEnrich} {
		t.Run(op, func(t *testing.T) {
			store := &fakeAIUsageStore{}
			provider := &scriptedAICompletionProvider{}
			completer := newTestAICompletionService(t, provider, store).SetGovernance(aipolicy.DefaultRegistry(), &gatewayFakeAudit{})
			request := AICompletionRequest{WorkspaceID: "ws-1", ActionKey: improvementAction(op), FeatureKey: BillingFeatureCoverageGapAnalysis, OperationKey: op, IdempotencyKey: "preview-test", PrimaryOnly: true, Budget: &CompletionBudget{RemainingMicrousd: 1}, Chat: llm.ChatRequest{MaxTokens: 100, Messages: []llm.Message{{Role: "user", Content: "How can I cancel?"}}}}
			if op == improvementPropose || op == improvementEnrich {
				request.FeatureKey = BillingFeatureDocsArticleGeneration
				request.ActionKey = ""
			}
			ctx := context.Background()
			if _, err := completer.Complete(ctx, request); !errors.Is(err, errCompletionBudget) || len(provider.requests) != 0 || store.releasedID == "" {
				t.Fatalf("over budget request reached provider or did not release: %v calls=%d released=%q", err, len(provider.requests), store.releasedID)
			}
			request.Budget.RemainingMicrousd = 100000
			if _, err := completer.Complete(ctx, request); err != nil {
				t.Fatal(err)
			}
			if len(provider.requests) != 1 || len(store.reconciles) != 1 || request.Budget.Unknown || request.Budget.ChargedMicrousd <= 0 || request.Budget.RemainingMicrousd+request.Budget.ChargedMicrousd != 100000 {
				t.Fatalf("invalid usage: %+v / %d calls", request.Budget, len(provider.requests))
			}
			store.reconcileErr = errors.New("settlement unavailable")
			request.IdempotencyKey = "settlement-test"
			_, _ = completer.Complete(ctx, request)
			if !request.Budget.Unknown {
				t.Fatal("uncertain charge must pause evaluation")
			}
			if _, err := completer.Complete(ctx, request); !errors.Is(err, errCompletionBudget) || len(provider.requests) != 2 {
				t.Fatalf("unsettled budget continued: %v", err)
			}
		})
	}
}
