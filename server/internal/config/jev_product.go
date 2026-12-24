package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/decision"
)

func jevProductFeatures() []string {
	return []string{"icon_selection", "meeting_routing", "coverage_classification", "coverage_topic_matching", "automation_condition", "answer_evidence", "support_screening"}
}

func jevContextBudgets() (decision.ContextBudgets, error) {
	budgets := decision.ContextBudgets{}
	for _, feature := range append(jevProductFeatures(), "routing", "tagging", "handoff", "follow_up", "pm") {
		key := "JEV_" + strings.ToUpper(feature) + "_CONTEXT_TOKENS"
		if feature == "tagging" {
			key = "JEV_TAGS_CONTEXT_TOKENS"
		}
		value := strings.TrimSpace(os.Getenv(key))
		if value == "" {
			continue
		}
		tokens, err := strconv.Atoi(value)
		if err != nil || tokens < 1 || tokens > decision.MaxQuestionTokens {
			return nil, fmt.Errorf("%s must be an integer between 1 and %d", key, decision.MaxQuestionTokens)
		}
		budgets[feature] = tokens
	}
	return budgets, nil
}

func jevProductPolicies() map[string]decision.Policy {
	policies := map[string]decision.Policy{}
	for _, feature := range jevProductFeatures() {
		prefix := "JEV_" + strings.ToUpper(feature)
		mode := strings.TrimSpace(os.Getenv(prefix + "_MODE"))
		if mode == "" {
			mode = "primary"
		}
		policies[feature] = decision.Policy{Mode: mode, Threshold: parseJevProbability(os.Getenv(prefix+"_THRESHOLD"), .95), DailyLimit: parsePositiveIntEnv(os.Getenv(prefix+"_DAILY_LIMIT"), 1000)}
	}
	return policies
}
