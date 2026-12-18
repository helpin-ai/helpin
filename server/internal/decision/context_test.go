package decision

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestJevContextBudgetDefaults(t *testing.T) {
	var defaults ContextBudgets
	for feature, want := range map[string]int{
		"routing": 8_000, "tagging": 8_000, "automation_condition": 8_000,
		"answer_evidence": 8_000, "icon_selection": 8_000,
		"handoff": 16_000, "follow_up": 16_000, "pm": 16_000,
		"coverage_classification": 24_000, "coverage_topic_matching": 24_000, "meeting_routing": 24_000,
	} {
		if got := defaults.Tokens(feature); got != want {
			t.Errorf("%s budget = %d, want %d", feature, got, want)
		}
	}
}

func TestJevStateEstimate(t *testing.T) {
	for _, tc := range []struct {
		text   string
		budget int
		want   bool
	}{
		{strings.Repeat("abc", 8_000), 8_000, true},
		{strings.Repeat("abc", 8_000) + "x", 8_000, false},
		{strings.Repeat("字", 4_000), 8_000, true},
		{strings.Repeat("字", 4_001), 8_000, false},
		{"123,\n📝", 8, true},
		{"123,\n📝", 7, false},
		{"   ", 1, false},
		{"\xff", 2, false},
		{"x", 0, false},
		{"x", MaxQuestionTokens + 1, false},
	} {
		if got := FitsState(tc.text, tc.budget); got != tc.want {
			t.Errorf("FitsState(%d bytes, %d) = %t, want %t", len(tc.text), tc.budget, got, tc.want)
		}
	}
}

func TestJevQuestionAndRequestLimits(t *testing.T) {
	state := strings.Repeat("a", 72_000)
	q := Question{Instructions: strings.Repeat("a", 21_000), Choices: map[string]string{"a": "Yes", "b": "No"}}
	questions := map[string]Question{"first": q, "second": q, "third": q, "fourth": q, "fifth": q}
	if err := ValidateInput(state, questions, 24_000); err != nil {
		t.Fatalf("shared state should count once for the request: %v", err)
	}
	questions["sixth"] = q
	if err := ValidateInput(state, questions, 24_000); err == nil {
		t.Fatal("aggregate over 64K accepted")
	}
	q.Choices["b"] = strings.Repeat("b", 3_000)
	if err := ValidateInput(state, map[string]Question{"first": q}, 24_000); err == nil {
		t.Fatal("single question over 32K with instructions, choices and framing accepted")
	}
}

func TestJevClientRejectsInvalidInputBeforeSending(t *testing.T) {
	client, err := NewJev("test", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	client.http.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid input reached the transport")
		return nil, nil
	})
	for _, q := range []Question{
		{Instructions: " ", Choices: map[string]string{"a": "Yes", "b": "No"}},
		{Instructions: "Choose", Choices: map[string]string{"a": "Yes"}},
		{Instructions: "Choose", Choices: map[string]string{"a": "Yes", "b": " "}},
		{Instructions: strings.Repeat("x", 96_000), Choices: map[string]string{"a": "Yes", "b": "No"}},
	} {
		if _, err := client.DecideMany(t.Context(), "evidence", map[string]Question{"q": q}); err == nil {
			t.Fatal("invalid input accepted")
		}
	}
}
