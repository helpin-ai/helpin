package config

import (
	"strings"
	"testing"
)

func TestJevContextBudgetOverrides(t *testing.T) {
	t.Setenv("JEV_TAGS_CONTEXT_TOKENS", "6000")
	t.Setenv("JEV_ROUTING_CONTEXT_TOKENS", "")
	t.Setenv("JEV_PM_CONTEXT_TOKENS", " 12000 ")
	t.Setenv("JEV_MEETING_ROUTING_CONTEXT_TOKENS", "32000")
	budgets, err := jevContextBudgets()
	if err != nil {
		t.Fatal(err)
	}
	if budgets.Tokens("tagging") != 6000 || budgets.Tokens("routing") != 8000 || budgets.Tokens("pm") != 12000 || budgets.Tokens("meeting_routing") != 32000 {
		t.Fatalf("unexpected Jev budgets: %v", budgets)
	}
	const key = "JEV_FOLLOW_UP_CONTEXT_TOKENS"
	for _, invalid := range []string{"-1", "0", "32001", "8k"} {
		t.Setenv(key, invalid)
		if _, err := jevContextBudgets(); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("expected %s=%q to fail with the setting name, got %v", key, invalid, err)
		}
	}
}

func TestJevProductPoliciesDefaultToPrimaryWithIndependentOverrides(t *testing.T) {
	for _, prefix := range []string{"JEV_ICON_SELECTION", "JEV_MEETING_ROUTING", "JEV_COVERAGE_CLASSIFICATION", "JEV_COVERAGE_TOPIC_MATCHING", "JEV_AUTOMATION_CONDITION", "JEV_ANSWER_EVIDENCE", "JEV_SUPPORT_SCREENING"} {
		t.Setenv(prefix+"_MODE", "")
		t.Setenv(prefix+"_THRESHOLD", "")
		t.Setenv(prefix+"_DAILY_LIMIT", "")
	}
	t.Setenv("JEV_MEETING_ROUTING_MODE", "shadow")
	t.Setenv("JEV_ANSWER_EVIDENCE_MODE", "off")
	t.Setenv("JEV_MEETING_ROUTING_THRESHOLD", "0.98")
	t.Setenv("JEV_MEETING_ROUTING_DAILY_LIMIT", "75")
	policies := jevProductPolicies()
	if len(policies) != 7 {
		t.Fatal("missing feature policy")
	}
	for name, policy := range policies {
		if err := policy.Validate(); err != nil {
			t.Fatal(err)
		}
		if name == "meeting_routing" {
			if policy.Mode != "shadow" || policy.Threshold != .98 || policy.DailyLimit != 75 {
				t.Fatalf("meeting override lost: %+v", policy)
			}
		} else if name == "answer_evidence" {
			if policy.Mode != "off" {
				t.Fatalf("off override lost: %+v", policy)
			}
		} else if policy.Mode != "primary" || policy.Threshold != .95 || policy.DailyLimit != 1000 {
			t.Fatalf("independent default changed: %+v", policy)
		}
	}
}

func TestJevProductPoliciesIgnoreRetiredTranslationSettings(t *testing.T) {
	t.Setenv("JEV_TRANSLATION_REVIEW_MODE", "legacy")
	t.Setenv("JEV_LANGUAGE_DETECTION_MODE", "legacy")
	policies := jevProductPolicies()
	for _, retired := range []string{"translation_review", "language_detection"} {
		if _, exists := policies[retired]; exists {
			t.Fatalf("retired feature %s still configured", retired)
		}
	}
}
