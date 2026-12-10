package service

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestTaskUpdateCursorRoundTrip(t *testing.T) {
	want := time.Date(2026, time.August, 11, 12, 34, 56, 789, time.UTC)
	cursor := encodeTaskUpdateCursor(want, "activity:123")
	got, err := decodeTaskUpdateCursor(cursor)
	if err != nil {
		t.Fatalf("decode cursor: %v", err)
	}
	if !got.Time.Equal(want) || got.ID != "activity:123" {
		t.Fatalf("decoded time = %v, want %v", got, want)
	}
}

func TestNormalizeTaskStandingBriefOutput(t *testing.T) {
	output := normalizeTaskStandingBriefOutput(taskStandingBriefGenerationOutput{
		Narrative: "  A grounded summary.  ",
		Suggestions: []model.TaskStandingBriefSuggestion{
			{Label: "Retry the failed run", Action: model.TaskStandingBriefSuggestionAction{Type: "retry_run", RunID: "run-1"}},
			{Label: "Invent an action", Action: model.TaskStandingBriefSuggestionAction{Type: "delete_task"}},
			{Label: "   ", Action: model.TaskStandingBriefSuggestionAction{Type: "open_related_object"}},
		},
	})

	if output.Narrative != "A grounded summary." {
		t.Fatalf("narrative = %q", output.Narrative)
	}
	if len(output.Suggestions) != 1 {
		t.Fatalf("suggestion count = %d, want 1", len(output.Suggestions))
	}
	if output.Suggestions[0].Key == "" {
		t.Fatal("expected a stable suggestion key")
	}
	wantKey := output.Suggestions[0].Key
	again := normalizeTaskStandingBriefOutput(taskStandingBriefGenerationOutput{Suggestions: []model.TaskStandingBriefSuggestion{
		{Label: "Retry the failed run", Action: model.TaskStandingBriefSuggestionAction{Type: "retry_run", RunID: "run-1"}},
	}})
	if again.Suggestions[0].Key != wantKey {
		t.Fatalf("suggestion key changed: %q != %q", again.Suggestions[0].Key, wantKey)
	}
}

func TestTaskUpdateLegacyCursor(t *testing.T) {
	stamp := time.Now().UTC()
	cursor := base64.RawURLEncoding.EncodeToString([]byte(stamp.Format(time.RFC3339Nano)))
	got, err := decodeTaskUpdateCursor(cursor)
	if err != nil || !got.Time.Equal(stamp) || got.ID != "" {
		t.Fatalf("legacy cursor: %+v, %v", got, err)
	}
}
