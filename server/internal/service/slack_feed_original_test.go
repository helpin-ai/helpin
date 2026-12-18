package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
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
		{name: "waiting", status: "waiting_on_customer", want: "🟡 Waiting on customer"},
		{name: "AI", status: "open", flow: "ai_handling", want: "🟣 AI handling"},
		{name: "human", status: "open", flow: "waiting_for_human", want: "🟠 Needs reply"},
		{name: "snoozed", status: "open", snooze: &snoozed, want: "⚪ Snoozed until " + snoozed.Format(time.RFC822)},
		{name: "resolved wins", status: "resolved", flow: "ai_handling", snooze: &snoozed, want: "🟢 Resolved"},
		{name: "spam wins", status: "spam", snooze: &snoozed, want: "🔴 Spam"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conversation := &model.SupportConversation{DisplayID: 123, Status: tc.status, FlowState: stringPointer(tc.flow), SnoozedUntil: tc.snooze, CustomerName: stringPointer("Jane <&> Doe")}
			f := feedContext{conv: conversation, conversationURL: "https://helpin.example/ticket"}
			fallback, header := f.ticketHeader(now, "")
			if header["type"] != "rich_text" || fallback != tc.want+" · #123 · Shared Inbox · Unassigned" {
				t.Fatalf("header = %q, %+v", fallback, header)
			}
			elements := header["elements"].([]any)[0].(map[string]any)["elements"].([]any)
			status := elements[0].(map[string]any)
			link := elements[2].(map[string]any)
			if status["text"] != tc.want || !status["style"].(map[string]bool)["bold"] ||
				link["type"] != "link" || link["url"] != f.conversationURL || link["text"] != "#123" || !link["style"].(map[string]bool)["bold"] {
				t.Fatalf("expected bold status and bold ticket link: %+v", header)
			}
		})
	}
}

func TestSlackTicketCustomerNameFallback(t *testing.T) {
	email := "customer@example.com"
	f := feedContext{conv: &model.SupportConversation{CustomerEmail: &email, CustomerName: &email}}
	if got := f.ticketCustomerName(); got != email {
		t.Fatalf("email-only customer = %q", got)
	}
	f.contact = &model.CRMContact{FirstName: "Jane", LastName: stringPointer("Doe")}
	if got := f.ticketCustomerName(); got != "Jane Doe" {
		t.Fatalf("linked customer = %q", got)
	}
}

func TestSlackTicketSenderProfiles(t *testing.T) {
	fix := newChannelFixture(t)
	mustExec(t, fix.db, "CREATE TABLE crm_companies(id TEXT PRIMARY KEY, workspace_id TEXT, name TEXT)")
	mustExec(t, fix.db, "INSERT INTO crm_companies VALUES ('company', ?, 'Acme & Co'), ('foreign', 'other', 'Private')", fix.workspace)
	s := NewSlackService(fix.svc, repository.NewSlackRepository(fix.db), SlackConfig{})
	s.appURL = "https://helpin.example"
	f := &feedContext{
		thread: &repository.FeedThread{WorkspaceSlug: "demo"},
		conv: &model.SupportConversation{WorkspaceID: fix.workspace, CRMCompanyID: stringPointer("company"),
			CustomerName: stringPointer("Jane\n<!here>"), Subject: "Checkout <error>", Priority: "urgent", MailboxName: stringPointer("Admin Inbox")},
		contact: &model.CRMContact{ID: "person"},
	}
	title, _ := f.ticketHeader(time.Now(), "Sam")
	if !strings.HasSuffix(title, " · Admin Inbox · Sam · 🔴 Urgent") {
		t.Fatalf("missing routing or priority: %q", title)
	}
	details, block, err := s.ticketDetails(context.Background(), f)
	if err != nil || details != "From: Jane <!here> · Acme & Co\nSubject: Checkout <error>" {
		t.Fatalf("unexpected details: %q, %v", details, err)
	}
	elements := block["elements"].([]any)[0].(map[string]any)["elements"].([]any)
	person, company := elements[1].(map[string]string), elements[3].(map[string]string)
	if person["text"] != "Jane <!here>" || person["url"] != "https://helpin.example/w/demo/crm/contacts/person" ||
		company["text"] != "Acme & Co" || company["url"] != "https://helpin.example/w/demo/crm/companies/company" ||
		elements[4].(map[string]any)["text"] != "\nSubject: " {
		t.Fatalf("unexpected profile links or subject: %+v", block)
	}
	f.contact = nil
	f.conv = &model.SupportConversation{WorkspaceID: fix.workspace, CRMCompanyID: stringPointer("foreign"), CustomerEmail: stringPointer("test@example.com")}
	details, block, err = s.ticketDetails(context.Background(), f)
	if err != nil || details != "From: test@example.com" || strings.Contains(fmt.Sprint(block), "link") {
		t.Fatalf("expected email only: %q, %+v, %v", details, block, err)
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
		if blocks[0].(map[string]any)["type"] != "rich_text" {
			t.Fatal("expected the quoted message first")
		}
		last := blocks[len(blocks)-1].(map[string]any)
		button := last["elements"].([]any)[0].(map[string]any)
		if last["type"] != "actions" || button["value"] != "thread" {
			t.Fatal("toggle is not bound to the main thread")
		}
	}
}

func TestSlackOriginalDeliveryPostsOnlyFollowups(t *testing.T) {
	fix := newChannelFixture(t)
	for _, statement := range []string{
		"CREATE TABLE users(id TEXT PRIMARY KEY, full_name TEXT)",
		"CREATE TABLE support_messages(id TEXT PRIMARY KEY, workspace_id TEXT, conversation_id TEXT, sender_type TEXT, message_type TEXT, is_internal BOOLEAN, content TEXT, created_at DATETIME, deleted_at DATETIME)",
		"CREATE TABLE support_attachments(id TEXT, workspace_id TEXT, message_id TEXT, file_name TEXT, is_uploaded BOOLEAN, content_id TEXT, created_at DATETIME)",
		"CREATE TABLE slack_feed_receipts(thread_id TEXT, part_key TEXT, slack_ts TEXT, PRIMARY KEY(thread_id, part_key))",
	} {
		mustExec(t, fix.db, statement)
	}
	mustExec(t, fix.db, "INSERT INTO users VALUES ('agent','Maya Chen')")
	body := strings.Repeat("Checkout failed. ", 25)
	for i, id := range []string{"original", "followup"} {
		mustExec(t, fix.db, "INSERT INTO support_messages VALUES (?,?,'ticket','customer','reply',false,?,?,NULL)", id, fix.workspace, body, time.Unix(int64(i), 0).UTC())
	}
	var posts int
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			TS, Text string
			Blocks   json.RawMessage
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		switch r.URL.Path {
		case "/chat.update":
			if req.TS == "1.0" {
				card := string(req.Blocks)
				if !strings.HasPrefix(req.Text, "🟢 Resolved · #88 · Shared Inbox · Maya Chen\nFrom: Visitor\nSubject: Checkout <error>\n") {
					t.Errorf("unexpected ticket summary: %s", req.Text)
				}
				if !strings.Contains(card, "See more") || !strings.Contains(card, `"type":"overflow"`) || !strings.Contains(card, "thread:feed_status") || strings.Contains(card, "feed_reopen") {
					t.Errorf("expected the expandable quote and status menu on the resolved card: %s", card)
				}
			}
		case "/chat.postMessage":
			posts++
			if !strings.Contains(string(req.Blocks), "#message-followup") {
				t.Error("posted the original as a thread reply")
			}
		default:
			t.Errorf("unexpected Slack method %s", r.URL.Path)
		}
		fmt.Fprint(w, `{"ok":true,"ts":"2.0"}`)
	}))
	defer stub.Close()
	fix.svc.inbox = &SupportInboxService{messageRepo: repository.NewSupportMessageRepository(fix.db), userRepo: repository.NewUserRepository(fix.db)}
	s := NewSlackService(fix.svc, repository.NewSlackRepository(fix.db), SlackConfig{})
	s.api.BaseURL = stub.URL + "/"
	for _, id := range []string{"followup", "original", "original", "followup"} {
		f := &feedContext{
			conv:    &model.SupportConversation{ID: "ticket", DisplayID: 88, WorkspaceID: fix.workspace, Status: "resolved", Channel: "widget", AssignedUserID: stringPointer("agent"), Subject: "Checkout <error>"},
			thread:  &repository.FeedThread{ID: "thread", RootTS: "1.0", Permalink: "link"},
			account: &model.SupportChannelAccount{WorkspaceID: fix.workspace},
		}
		if err := s.refreshFeedCard(context.Background(), f); err != nil {
			t.Fatal(err)
		}
		if err := s.deliverFeedMessage(context.Background(), f, id); err != nil {
			t.Fatal(err)
		}
	}
	if posts != 1 {
		t.Fatalf("got %d thread posts for two identically worded messages, want one follow-up", posts)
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
