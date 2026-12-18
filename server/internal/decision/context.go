package decision

import (
	"errors"
	"strings"
	"unicode/utf8"
)

const (
	// MaxQuestionTokens includes the shared state and one complete question.
	MaxQuestionTokens = 32_000
	maxRequestTokens  = 64_000

	// Leave room for the provider's framing and opaque option_NNN keys.
	stateOverhead    = 32
	questionOverhead = 24
	choiceOverhead   = 10
)

// ContextBudgets holds optional per-feature limits for shared Jev input.
type ContextBudgets map[string]int

// Tokens returns the configured state budget or the feature default.
func (b ContextBudgets) Tokens(feature string) int {
	if tokens, ok := b[feature]; ok {
		return tokens
	}
	switch feature {
	case "handoff", "follow_up", "pm":
		return 16_000
	case "coverage_classification", "coverage_topic_matching", "meeting_routing":
		return 24_000
	default:
		return 8_000
	}
}

// EstimateTokens is a local sizing estimate. TypeSafe reports actual usage
// after inference. Allow three ASCII letters/spaces per token, one token per
// digit or punctuation mark, and extra room for multilingual text and emoji.
func EstimateTokens(text string) int {
	letters, tokens := 0, 0
	for _, r := range text {
		switch {
		case r == ' ' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
			letters++
		case r < utf8.RuneSelf:
			tokens++
		default:
			tokens += utf8.RuneLen(r) - 1
		}
	}
	return tokens + (letters+2)/3
}

// FitsState checks a complete shared state before preparing questions.
func FitsState(state string, budget int) bool {
	_, ok := stateTokens(state, budget)
	return ok
}

func stateTokens(state string, budget int) (int, bool) {
	if budget <= 0 || budget > MaxQuestionTokens || len(state) > 3*budget ||
		strings.TrimSpace(state) == "" || !utf8.ValidString(state) {
		return 0, false
	}
	size := EstimateTokens(state)
	return size, size <= budget
}

// ValidateInput checks the same bounds before reserving a daily attempt and
// at the HTTP boundary. Shared state counts once for the whole request and
// once against each individual question's context window.
func ValidateInput(state string, questions map[string]Question, budget int) error {
	size, ok := stateTokens(state, budget)
	if !ok || len(questions) < 1 || len(questions) > 64 {
		return errors.New("decision input limits exceeded")
	}
	shared := size + stateOverhead
	total := shared
	for name, q := range questions {
		if name == "" || len(q.Choices) < 2 || len(q.Choices) > 255 || strings.TrimSpace(q.Instructions) == "" {
			return errors.New("invalid decision question")
		}
		cost := questionOverhead + EstimateTokens(name) + EstimateTokens(q.Instructions)
		for id, description := range q.Choices {
			if id == "" || strings.TrimSpace(description) == "" {
				return errors.New("invalid decision choice")
			}
			cost += choiceOverhead + EstimateTokens(description)
		}
		total += cost
		if shared+cost > MaxQuestionTokens || total > maxRequestTokens {
			return errors.New("decision questions exceed context limit")
		}
	}
	return nil
}
