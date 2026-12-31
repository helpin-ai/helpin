package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestSupportEscalateWorkspaceOverview(t *testing.T) {
	tests := []struct {
		name, input, headline, step string
	}{
		{"new topic", `{"headline":"Kiln firing slot changed","next_step":"Confirm the new firing time."}`, "Kiln firing slot changed", "Confirm the new firing time."},
		{"multilingual", `{"headline":"変更された\n 配送希望日"}`, "変更された 配送希望日", ""},
		{"invalid suggestion", `{"headline":"Late hive inspection","next_step":"https://example.test/visit"}`, "Late hive inspection", ""},
		{"contact details", `{"headline":"Change the itinerary","next_step":"Call 800-555-1234"}`, "Change the itinerary", ""},
		{"oversized heading", `{"headline":"` + strings.Repeat("界", 91) + `"}`, "", ""},
		{"blank heading", `{"headline":"   "}`, "", ""},
		{"old caller", `null`, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			commands, db, meta := setupSupportHandoffCheckTest(t)
			input := json.RawMessage(`{"reason":"agent_requested","overview":` + tt.input + `}`)
			if _, err := commands.executeSupportEscalate(context.Background(), meta, input); err != nil {
				t.Fatal(err)
			}
			card := savedHandoffCard(t, db)
			var note model.SupportMessage
			if err := db.Where("message_type = 'note' AND sender_display_name = 'AI control'").First(&note).Error; err != nil {
				t.Fatal(err)
			}
			if tt.headline == "" {
				if card.Overview != nil || !strings.HasPrefix(note.Content, "AI handoff\n") {
					t.Fatalf("expected fallback, got %q", note.Content)
				}
				return
			}
			if card.Overview == nil || card.Overview.Headline != tt.headline || card.Overview.NextStep != tt.step ||
				!strings.HasPrefix(note.Content, tt.headline+"\n") || !strings.Contains(note.Content, tt.step) || strings.Contains(note.Content, "Nothing.") {
				t.Fatalf("unexpected note: %q, overview: %+v", note.Content, card.Overview)
			}
		})
	}
}

func TestSkipSupportReplyOverviewDoesNotControlRouting(t *testing.T) {
	chat, db, conv, source, _, _, _ := setupSupportGreetingTest(t)
	ai := chat.supportAIService
	ai.conversationRepo, ai.messageRepo, ai.processingRepo = chat.conversationRepo, chat.messageRepo, chat.processingRepo
	commands := &InternalCommandService{supportAIService: ai, supportProcessingRepo: chat.processingRepo}
	meta := model.InternalCommandContext{WorkspaceID: conv.WorkspaceID, TargetID: conv.ID, TargetType: "support_conversation"}
	input := json.RawMessage(`{"reason":"needs_review","overview":{"headline":"Suspected diversion of freight","next_step":"Verify the destination independently.","warning":true},"summary":"The destination differs from the signed order."}`)
	if _, err := commands.executeSupportSkipReply(context.Background(), meta, input); err != nil {
		t.Fatal(err)
	}
	var note model.SupportMessage
	if err := db.Where("conversation_id = ? AND id <> ?", conv.ID, source.ID).First(&note).Error; err != nil {
		t.Fatal(err)
	}
	var fields struct {
		Overview supportNoteOverview `json:"overview"`
		Reason   string              `json:"reason"`
		Summary  string              `json:"summary"`
	}
	if err := json.Unmarshal([]byte(note.Metadata), &fields); err != nil {
		t.Fatal(err)
	}
	if !note.IsInternal || !fields.Overview.Warning || fields.Reason != "needs_review" || fields.Summary == "" ||
		note.Content != "Suspected diversion of freight\n\nThe destination differs from the signed order.\n\nVerify the destination independently." {
		t.Fatalf("unexpected review note: %q, metadata: %s", note.Content, note.Metadata)
	}
	var current model.SupportConversation
	if err := db.First(&current, "id = ?", conv.ID).Error; err != nil {
		t.Fatal(err)
	}
	if current.Status == "spam" || current.HumanTakeover == nil || !*current.HumanTakeover {
		t.Fatal("presentation changed the review decision")
	}
}
