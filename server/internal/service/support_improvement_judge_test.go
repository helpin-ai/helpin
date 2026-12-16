package service

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/improvement"
	"github.com/helpin-ai/helpin/server/internal/llm"
)

type scriptedImprovementJudge struct {
	requests   []llm.ChatRequest
	operations []string
	answers    []string
	failure    error
}

func (s *scriptedImprovementJudge) ChatCompletion(ctx context.Context, r llm.ChatRequest) (*llm.ChatResponse, error) {
	metering, _ := AIUsageMeteringFromContext(ctx)
	s.operations = append(s.operations, metering.OperationKey)
	s.requests = append(s.requests, r)
	if s.failure != nil {
		return nil, s.failure
	}
	if len(s.answers) == 0 {
		return nil, errors.New("offline")
	}
	answer := s.answers[0]
	s.answers = s.answers[1:]
	return &llm.ChatResponse{Content: answer, ServedModel: r.Model + "-served", TokensUsed: llm.TokenUsage{InputTokensTotal: 39, CompletionTokensTotal: 21}}, nil
}

func TestImprovementMatchingRoutesOnlyUncertainJudgmentsToSol(t *testing.T) {
	first := improvement.Item{ID: "first-internal-id", Scope: improvement.Scope{Workspace: "workspace"}, Facts: improvement.Facts{
		Request: "Explain password reset steps", Conditions: "Customers in the app", Change: "Add self-service steps", Response: "Internal jane@example.org password=abcd3456", Contrary: []string{"Only direct accounts"}},
		Vector: []float32{1, 0}, VectorSpace: "existing"}
	second := first
	second.ID = "second-internal-id"
	second.Facts.Request = "Reset my password for me"
	second.Facts.Change = "Agent account change with permission"
	index, err := improvement.NewIndex([]improvement.Item{second, first}, nil)
	if err != nil {
		t.Fatal(err)
	}
	q := index.Queries()[0]
	vote := func(v string) string {
		raw, _ := json.Marshal(improvement.Judgment{Decisions: []improvement.Verdict{{ID: "c1", Verdict: v, Confidence: .99, Reason: "One procedure", Change: "Document reset controls", Scope: "Direct accounts"}}})
		return string(raw)
	}
	for _, test := range []struct {
		name    string
		answers []string
		models  []string
		outcome string
		failed  bool
	}{
		{"different fixes despite identical vectors", []string{vote("different")}, []string{improvementFlash}, "unchanged", false},
		{"adjudicated", []string{vote("uncertain"), vote("different")}, []string{improvementFlash, improvementSol}, "unchanged", false},
		{"insufficient", []string{vote("uncertain"), vote("uncertain")}, []string{improvementFlash, improvementSol}, "review", false},
		{"bad alias", []string{strings.Replace(vote("same"), "c1", "another", 1), "{}"}, []string{improvementFlash, improvementFlash}, "review", true},
		{"technical failure", nil, []string{improvementFlash}, "review", true},
		{"malformed escalation", []string{vote("uncertain"), "null"}, []string{improvementFlash, improvementSol}, "review", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			provider := &scriptedImprovementJudge{answers: test.answers}
			result := (improvementJudge{provider: provider}).assess(context.Background(), index, q)
			if (result.Error != "") != test.failed || len(provider.requests) != len(test.models) {
				t.Fatalf("calls=%d result=%+v", len(provider.requests), result)
			}
			for i, r := range provider.requests {
				if r.Model != test.models[i] || r.Provider != "openrouter" || !r.JSONSchemaStrict || !r.JSONMode || len(r.JSONSchema) == 0 || !strings.Contains(string(r.ProviderOptions), "require_parameters") {
					t.Fatalf("wrong model or schema: %s", r.Model)
				}
				if i == 0 && provider.operations[i] != improvementMatch {
					t.Fatal(provider.operations)
				}
				payload := r.Messages[0].Content
				for _, secret := range []string{"-internal-id", "jane@example.org", "abcd3456"} {
					if strings.Contains(payload, secret) {
						t.Errorf("sensitive input: %q", secret)
					}
				}
				if !strings.Contains(payload, "Only direct accounts") || !strings.Contains(payload, "permission") {
					t.Fatal("missing contrasting evidence")
				}
			}
			if !test.failed && (result.Usage[0].Model != improvementFlash+"-served" || result.Usage[0].Input != 39) {
				t.Fatal(result.Usage)
			}
			report := index.Reconcile([]improvement.Query{q}, map[string]improvement.Assessment{q.Fingerprint: result})
			if report.Mapping[1].Outcome != test.outcome {
				t.Fatal(report)
			}
		})
	}
}

func TestImprovementRoutesAreIsolated(t *testing.T) {
	registry := DefaultAICompletionRouteRegistry()
	for _, operation := range []string{improvementAnalyze, improvementRefine, improvementMatch, improvementAdjudicate, improvementPropose, improvementEnrich} {
		feature := BillingFeatureCoverageGapAnalysis
		if slices.Contains([]string{improvementPropose, improvementEnrich}, operation) {
			feature = BillingFeatureDocsArticleGeneration
		}
		policy, ok := registry.Policy(feature, operation)
		expected := improvementFlash
		if operation == improvementAdjudicate {
			expected = improvementSol
		}
		if !ok || policy.Primary.Model != expected || policy.Primary.Provider != "openrouter" || len(policy.Fallbacks) > 0 ||
			policy.OperationKey != operation || policy.Primary.AttemptTimeout != 40*time.Second {
			t.Fatal(operation, policy)
		}
		if operation == improvementAdjudicate {
			if policy.Primary.DisableReasoning || policy.Primary.ProviderOptions != coverageStrictSchemaProviderOptions {
				t.Fatal("adjudication must keep its own schema policy", policy)
			}
			continue
		}
		if !policy.Primary.DisableReasoning || policy.Primary.ProviderOptions != openRouterDeepSeekFlashRoute.ProviderOptions {
			t.Fatal("expected shared Flash provider limits with reasoning disabled", policy)
		}
		assertFlashProviderOptions(t, json.RawMessage(policy.Primary.ProviderOptions))
	}
	for _, feature := range []string{BillingFeatureCoverageGapAnalysis, BillingFeatureDocsArticleGeneration, BillingFeatureSupportAIReply, BillingFeatureSupportTranslation, BillingFeatureCRMSummary, BillingFeatureAskChat} {
		if feature == BillingFeatureAskChat {
			slack, ok := registry.Policy(feature, "slack_question")
			if !ok || slack.Primary.Model != improvementFlash || slack.Primary.DisableReasoning || len(slack.Fallbacks) != 1 {
				t.Fatal("Slack must retain its independent reasoning and fallback policy", slack)
			}
			continue
		}
		policy, ok := registry.Policy(feature, "")
		if !ok || policy.Primary.Model == improvementFlash || policy.Primary.Model == improvementSol {
			t.Fatal(feature, policy)
		}
	}
}

func TestImprovementProviderErrorExposesOnlyStatus(t *testing.T) {
	provider := &scriptedImprovementJudge{failure: &llm.ProviderError{StatusCode: 404, Message: "private text in provider response"}}
	j := improvementJudge{provider: provider}
	usage, failure := j.complete(context.Background(), "workspace", improvementMatch, "key", "prompt", struct{}{}, improvementJudgmentSchema([]improvement.Candidate{{ID: "c1"}}), 200, func(*llm.ChatResponse) error { return nil })
	encoded, _ := json.Marshal(usage)
	if failure != "provider_404" || len(usage) != 1 || strings.Contains(string(encoded), "private text") {
		t.Fatalf("%v %q", usage, failure)
	}
}
