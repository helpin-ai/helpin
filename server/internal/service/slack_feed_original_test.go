package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestSlackTicketStatusFirstHeader(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	snoozed := now.Add(time.Hour)
	for _, tc := range []struct {
		name, status, flow, want string
		snooze                   *time.Time
	}{
		{name: "open", status: "open", want: "🔵 Open"},
		{name: "waiting", status: "waiting_on_customer", want: "⏳ Waiting on customer"},
		{name: "AI", status: "open", flow: "ai_handling", want: "🤖 AI handling"},
		{name: "human", status: "open", flow: "waiting_for_human", want: "🙋 Needs human reply"},
		{name: "snoozed", status: "open", snooze: &snoozed, want: "💤 Snoozed until " + snoozed.Format(time.RFC822)},
		{name: "resolved wins", status: "resolved", flow: "ai_handling", snooze: &snoozed, want: "✅ Resolved"},
		{name: "spam wins", status: "spam", snooze: &snoozed, want: "🚫 Spam"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conversation := &model.SupportConversation{DisplayID: 123, Status: tc.status, FlowState: stringPointer(tc.flow), SnoozedUntil: tc.snooze, Subject: "Cannot sign in <again>"}
			fallback, label := feedTicketHeader(conversation, "https://helpin.example/ticket", now)
			if !strings.HasPrefix(fallback, tc.want+" · #123") || !strings.HasPrefix(label, "*"+tc.want+"* · <https://helpin.example/ticket|#123>") {
				t.Fatalf("header = %q, %q", fallback, label)
			}
			if !strings.HasSuffix(label, "Cannot sign in &lt;again&gt;") || strings.Contains(label, "|#123 ·") {
				t.Fatal("ticket link includes the subject or fails to escape it")
			}
		})
	}
}

func TestSlackOriginalMessageExpandAndCollapse(t *testing.T) {
	body := "First line\nSecond line\nThird line\n" + strings.Repeat("Original customer detail. ", 40)
	collapsed := feedOriginalBlocks(body, "thread", "https://helpin.example/ticket#message-original", false)
	short := fmt.Sprint(collapsed)
	if !strings.Contains(short, "First line") || strings.Contains(short, "Original customer detail.") || !strings.Contains(short, "See more") {
		t.Fatalf("collapsed card = %s", short)
	}
	expanded := feedOriginalBlocks(body, "thread", "https://helpin.example/ticket#message-original", true)
	full := fmt.Sprint(expanded)
	if !strings.Contains(full, body) || !strings.Contains(full, "See less") || strings.Contains(full, "feed_expand_original") {
		t.Fatalf("expanded card lost original content or toggle: %s", full)
	}
	if again := fmt.Sprint(feedOriginalBlocks(body, "thread", "https://helpin.example/ticket#message-original", false)); again != short {
		t.Fatal("collapsing did not restore the original preview")
	}
	for _, blocks := range [][]any{collapsed, expanded} {
		last := blocks[len(blocks)-1].(map[string]any)
		button := last["elements"].([]any)[0].(map[string]any)
		if last["type"] != "actions" || button["value"] != "thread" {
			t.Fatal("toggle is not bound to the main thread")
		}
	}
}

func TestSlackOriginalShortAndLargeMessages(t *testing.T) {
	short := feedOriginalBlocks("Opening message", "thread", "link", false)
	if strings.Contains(fmt.Sprint(short), "See more") {
		t.Fatal("short original message has an unnecessary expander")
	}
	long := strings.Repeat("詳細🙂", 5000)
	blocks := feedOriginalBlocks(long, "thread", "https://helpin.example/original", true)
	if !strings.Contains(fmt.Sprint(blocks), "https://helpin.example/original") || !strings.Contains(fmt.Sprint(blocks), "See less") {
		t.Fatal("large original message lacks collapse and full-message controls")
	}
	for _, block := range blocks {
		encoded, err := json.Marshal(block)
		if err != nil || !utf8.Valid(encoded) {
			t.Fatal("Unicode message was split incorrectly")
		}
	}
}

func TestSlackOriginalToggleRejectsUnboundActions(t *testing.T) {
	service := &SlackService{}
	for _, raw := range []string{
		`{"trigger_id":"click","user":{"id":"user"},"actions":[{"action_id":"feed_expand_original","value":"not-a-thread"}]}`,
		`{"actions":[{"action_id":"feed_resolve","value":"thread"}]}`,
		`{"actions":[]}`,
	} {
		var action SlackAction
		if err := json.Unmarshal([]byte(raw), &action); err != nil {
			t.Fatal(err)
		}
		if _, err := service.feedOriginalAction(context.Background(), action); err == nil {
			t.Fatal("unbound action was accepted")
		}
	}
}

func TestSlackOriginalToggleBindsCurrentChannelRootAndRetry(t *testing.T) {
	f := newChannelFixture(t)
	a := f.connect(t, f.workspace)
	mustExec(t, f.db, "UPDATE support_channel_accounts SET provider='slack' WHERE id=?", a.ID)
	for _, statement := range []string{
		"CREATE TABLE workspaces(id TEXT PRIMARY KEY,slug TEXT)",
		"CREATE TABLE slack_feed_threads(id TEXT PRIMARY KEY,account_id TEXT,channel_id TEXT,conversation_id TEXT,root_ts TEXT,permalink TEXT,active BOOLEAN)",
		"CREATE TABLE slack_channel_ids(account_id TEXT,channel_id TEXT,routing_id TEXT,current_id TEXT)",
	} {
		mustExec(t, f.db, statement)
	}
	threadID, conversationID := uuid.NewString(), uuid.NewString()
	mustExec(t, f.db, "INSERT INTO workspaces VALUES (?,'workspace')", f.workspace)
	mustExec(t, f.db, "INSERT INTO slack_feed_threads VALUES (?,?,'C-old',?,'123.1','permalink',true)", threadID, a.ID, conversationID)
	mustExec(t, f.db, "INSERT INTO slack_channel_ids VALUES (?,'C-old','C-old','C-current')", a.ID)
	service := NewSlackService(f.svc, repository.NewSlackRepository(f.db), SlackConfig{})
	var action SlackAction
	raw := fmt.Sprintf(`{"team":{"id":%q},"user":{"id":"U1"},"trigger_id":"toggle","channel":{"id":"C-old"},"message":{"ts":"123.1"},"actions":[{"action_id":"feed_expand_original","value":%q}]}`, a.ExternalAccountID, threadID)
	if err := json.Unmarshal([]byte(raw), &action); err != nil {
		t.Fatal(err)
	}
	count := func() int64 {
		t.Helper()
		var count int64
		if err := f.db.Model(&model.SupportInboundJob{}).Where("kind=?", SlackFeedActionJob).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		return count
	}
	if _, err := service.feedOriginalAction(context.Background(), action); err != nil || count() != 0 {
		t.Fatal("old channel ID accepted a root action", err)
	}
	action.Channel.ID = "C-current"
	for range 2 {
		if _, err := service.feedOriginalAction(context.Background(), action); err != nil {
			t.Fatal(err)
		}
	}
	if count() != 1 {
		t.Fatal("replayed toggle created duplicate jobs")
	}
	action.Trigger, action.Message.TS = "foreign-root", "999.1"
	if _, err := service.feedOriginalAction(context.Background(), action); err != nil || count() != 1 {
		t.Fatal("a reply or foreign root accepted the toggle", err)
	}
}
