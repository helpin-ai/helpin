package service

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestCompactDockChatMessagePageWorkOutcome(t *testing.T) {
	for _, tc := range []struct {
		name, calls, want string
	}{
		{"failed step", `[{"tool_name":"create_task","status":"failed","error":"invalid id"}]`, "steps_failed"},
		{"blocked", `[{"tool_name":"create_task","status":"failed"},{"tool_name":"finish_turn","status":"completed","input":{"outcome":"blocked"}}]`, "blocked"},
		{"rejected finish", `[{"tool_name":"finish_turn","status":"failed","input":{"outcome":"completed"}}]`, "steps_failed"},
		{"recovered", `[{"tool_name":"create_task","status":"failed"},{"tool_name":"create_task","status":"completed"},{"tool_name":"finish_turn","status":"completed","input":{"outcome":"completed"}}]`, "completed"},
		{"unrelated success", `[{"tool_name":"create_task","error":"invalid id"},{"tool_name":"list_tasks","status":"completed"}]`, "steps_failed"},
		{"different task", `[{"tool_name":"create_task","status":"failed","input":{"name":"Export","team_id":"a"}},{"tool_name":"create_task","status":"completed","input":{"name":"Publish","team_id":"a"}}]`, "steps_failed"},
		{"different team", `[{"tool_name":"create_task","status":"failed","input":{"name":"Export","team_id":"a"}},{"tool_name":"create_task","status":"completed","input":{"name":"Export","team_id":"b"}}]`, "steps_failed"},
		{"corrected optional link", `[{"tool_name":"mcp__helpin__create_task","status":"failed","input":{"name":"Export","team_id":"a","sprint_id":"none"}},{"tool_name":"create_task","status":"completed","input":{"name":"Export","team_id":"a"}},{"tool_name":"finish_turn","status":"completed","input":{"outcome":"completed"}}]`, "completed"},
	} {
		for _, source := range []string{"invocations", "segments"} {
			t.Run(tc.name+"/"+source, func(t *testing.T) {
				progress := model.AgentRunMessage{ID: "progress", Role: "assistant", MessageType: "assistant_progress", ToolInvocations: json.RawMessage(tc.calls)}
				if source == "segments" {
					progress.TurnSegments = runtimeMessageTurnSegments("progress", "", progress.ToolInvocations)
					progress.ToolInvocations = nil
				}
				messages := compactDockChatMessagePage([]model.AgentRunMessage{
					{Role: "user", Content: "Create a task"}, progress,
					{ID: "answer", Role: "assistant", MessageType: "assistant_final", Content: "Result"},
				})
				if len(messages) != 3 || messages[1].DockWorkSummary == nil || messages[1].DockWorkSummary.Outcome != tc.want {
					t.Fatalf("want %s, got %+v", tc.want, messages)
				}
			})
		}
	}
}

func TestCompactDockChatMessagePageKeepsOnlyFinalAssistantResponse(t *testing.T) {
	chatID := "chat-1"
	base := time.Date(2026, 8, 18, 8, 0, 0, 0, time.UTC)
	toolSegments, err := json.Marshal([]model.CodingSessionLiveTurnSegment{
		{
			SegmentID: "progress",
			Kind:      "assistant_message",
			AssistantMessage: &model.CodingSessionLiveAssistantMessage{
				MessageID: "progress",
				Content:   "I will inspect the repository.",
				Status:    "completed",
			},
		},
		{
			SegmentID: "tool-1",
			Kind:      "tool_call",
			ToolCall: &model.CodingSessionLiveToolCall{
				ToolCallID: "tool-1",
				ToolName:   "read_file",
				Status:     "completed",
			},
		},
		{
			SegmentID: "final",
			Kind:      "assistant_message",
			AssistantMessage: &model.CodingSessionLiveAssistantMessage{
				MessageID: "final",
				Content:   "The repository is healthy.",
				Status:    "completed",
			},
		},
	})
	if err != nil {
		t.Fatalf("marshal segments: %v", err)
	}
	messages := []model.AgentRunMessage{
		{ID: "user-1", DockChatID: &chatID, Role: "user", Content: "Check it", DockChatSequence: int64Ptr(1), CreatedAt: base},
		{ID: "assistant-progress", DockChatID: &chatID, Role: "assistant", Content: "Starting now", DockChatSequence: int64Ptr(2), CreatedAt: base.Add(time.Second)},
		{ID: "assistant-final", DockChatID: &chatID, Role: "assistant", Content: "stale aggregate", TurnSegments: toolSegments, DockChatSequence: int64Ptr(3), CreatedAt: base.Add(9 * time.Second)},
	}

	compact := compactDockChatMessagePage(messages)
	if len(compact) != 3 {
		t.Fatalf("compact messages = %#v, want user + work summary + final", compact)
	}
	if compact[0].ID != "user-1" || compact[1].MessageType != dockChatWorkSummaryMessageType || compact[2].ID != "assistant-final" {
		t.Fatalf("unexpected compact order: %#v", compact)
	}
	if compact[2].Content != "The repository is healthy." {
		t.Fatalf("final content = %q", compact[2].Content)
	}
	if len(compact[2].TurnSegments) != 0 || len(compact[2].ToolInvocations) != 0 {
		t.Fatal("compact final response leaked historical work payload")
	}
	if compact[1].DockWorkSummary == nil || compact[1].DockWorkSummary.MessageID != "assistant-final" {
		t.Fatalf("work summary = %#v", compact[1].DockWorkSummary)
	}
	if compact[1].DockWorkSummary.DurationMs != 9000 {
		t.Fatalf("duration = %d, want 9000", compact[1].DockWorkSummary.DurationMs)
	}
}

func TestCompactDockChatMessagePageLeavesDirectAnswerWithoutWorkDisclosure(t *testing.T) {
	chatID := "chat-1"
	messages := []model.AgentRunMessage{
		{ID: "user-1", DockChatID: &chatID, Role: "user", Content: "Hello", DockChatSequence: int64Ptr(1)},
		{ID: "assistant-1", DockChatID: &chatID, Role: "assistant", Content: "Hi", DockChatSequence: int64Ptr(2)},
	}

	compact := compactDockChatMessagePage(messages)
	if len(compact) != 2 || compact[1].ID != "assistant-1" || compact[1].DockWorkSummary != nil {
		t.Fatalf("direct answer changed unexpectedly: %#v", compact)
	}
}

func int64Ptr(value int64) *int64 { return &value }

func TestCompactDockChatMessagePageIncludesDecisionsInOneTurn(t *testing.T) {
	base := time.Date(2026, 9, 22, 12, 0, 0, 0, time.UTC)
	for _, kind := range []string{"approval", "approval_request_resolution", "review_checkpoint_resolution"} {
		t.Run(kind, func(t *testing.T) {
			messages := []model.AgentRunMessage{
				{ID: "user", Role: "user", Content: "Check the data", CreatedAt: base},
				{ID: "progress", Role: "assistant", MessageType: "assistant_progress", Content: "Checking", CreatedAt: base.Add(time.Second)},
				{ID: "decision", Role: "user", MessageType: kind, Content: "Approved. Continue.", CreatedAt: base.Add(2 * time.Second)},
				{ID: "progress-2", Role: "assistant", MessageType: "assistant_progress", Content: "Analyzing", CreatedAt: base.Add(3 * time.Second)},
				{ID: "answer", Role: "assistant", MessageType: "assistant_final", Content: "The findings", CreatedAt: base.Add(4 * time.Second)},
				{ID: "followup", Role: "user", Content: "Next dataset", CreatedAt: base.Add(5 * time.Second)},
			}
			compact := compactDockChatMessagePage(messages)
			if len(compact) != 4 || compact[0].ID != "user" || compact[1].DockWorkSummary == nil || compact[2].ID != "answer" || compact[3].ID != "followup" {
				t.Fatalf("expected user + one activity + final + next user: %+v", compact)
			}
			if compact[1].DockWorkSummary.DurationMs != 4000 || compact[1].DockWorkSummary.ActivityCount != 1 {
				t.Fatalf("summary must span the whole turn and include the decision: %+v", compact[1].DockWorkSummary)
			}
			pending := compactDockChatMessagePage(messages[:4])
			if len(pending) != 4 || pending[2].ID != "decision" {
				t.Fatalf("pending work lost: %+v", pending)
			}
		})
	}
}

func TestCompactDockChatMessagePagePreservesCanonicalAnswerBeforeLateMetadata(t *testing.T) {
	for _, lateContent := range []string{"", "Here is the full answer:"} {
		t.Run(lateContent, func(t *testing.T) {
			messages := []model.AgentRunMessage{
				{ID: "user", Role: "user", Content: "Explain the diagrams", DockChatSequence: int64Ptr(1)},
				{ID: "answer", RuntimeMessageID: "canonical-answer", Role: "assistant", MessageType: "assistant_final", Content: "Mermaid and nwdiag describe diagrams in text; Excalidraw is a drawing canvas.", DockChatSequence: int64Ptr(2)},
				{ID: "late-tools", RuntimeMessageID: "provider-message", Role: "assistant", MessageType: "assistant_turn", Content: lateContent, ToolInvocations: json.RawMessage(`[{"tool_name":"read_document"}]`), DockChatSequence: int64Ptr(3)},
			}
			compact := compactDockChatMessagePage(messages)
			if len(compact) != 3 || compact[2].ID != "answer" || compact[2].RuntimeMessageID != "canonical-answer" || compact[2].Content != messages[1].Content {
				t.Fatalf("canonical answer replaced by late metadata: %+v", compact)
			}
			if compact[1].DockWorkSummary == nil || compact[1].DockWorkSummary.MessageID != "late-tools" {
				t.Fatal("work disclosure must still include trailing tool details")
			}
		})
	}
}

func TestCompactDockChatMessagePageDoesNotPromoteExplicitProgress(t *testing.T) {
	messages := []model.AgentRunMessage{
		{ID: "progress", Role: "assistant", MessageType: "assistant_progress", Content: "Done — here is what changed."},
		{ID: "metadata", Role: "assistant", MessageType: "assistant_turn", Content: "Trailing metadata"},
	}
	result := compactDockChatMessagePage(messages)
	if len(result) != 2 || result[0].ID != "progress" || result[1].ID != "metadata" {
		t.Fatalf("progress was collapsed into a successful answer: %+v", result)
	}
}
