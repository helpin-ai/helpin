package service

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/improvement"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestImprovementSnapshotPinsAnalysisSegmentAndCitations(t *testing.T) {
	now := time.Now().UTC()
	thread := "thread"
	gap := "gap"
	build := func(id string, at time.Time, content string) repository.ReplayMessage {
		return repository.ReplayMessage{ConversationID: thread, ID: id, SenderType: "customer", MessageType: "reply", CreatedAt: at, Content: content}
	}
	raw := repository.ReplayInput{
		Gaps:          []repository.ReplayGap{{SupportCoverageGap: model.SupportCoverageGap{ID: gap, WorkspaceID: "ws", Title: "Refund status"}}},
		Evidence:      []model.SupportGapEvidence{{ID: "e", GapID: gap, ConversationID: &thread, CreatedAt: now.Add(-time.Hour)}},
		Analyses:      []model.SupportCoverageConversationAnalysis{{ID: "new", ConversationID: thread, GapID: &gap, CreatedAt: now, MaterializationMetadata: json.RawMessage(`{"segment_start_message_id":"start","segment_end_message_id":"resolved"}`)}},
		Conversations: []repository.ReplayConversation{{ID: thread, Channel: "email"}},
		Messages: []repository.ReplayMessage{
			build("old", now.Add(-2*time.Hour), "Unrelated closed issue"),
			build("start", now.Add(-5*time.Minute), "Where is my refund?"),
			build("later", now.Add(-4*time.Minute), "It was approved last week."),
			{ConversationID: thread, ID: "reply", CreatedAt: now.Add(-3 * time.Minute), SenderType: "agent", Content: "Please confirm the payment method."},
			{ConversationID: thread, ID: "resolved", CreatedAt: now.Add(-2 * time.Minute), MessageType: "system"},
			build("reopen", now.Add(-time.Minute), "Do not use the reopened request."),
		},
	}
	item := buildImprovementSnapshot(raw).items[0]
	if item.Hold != "" || len(item.messages) != 3 || len(item.Sources) != 1 || item.Sources[0].Question != "Where is my refund?" || item.Sources[0].Answer != "Please confirm the payment method." {
		t.Fatal(item)
	}
	item.Issues = []ImprovementIssue{{MessageIDs: []string{"later", "start"}}, {MessageIDs: []string{"later", "reply", "old", "reopen"}}}
	item.messages = append(item.messages, improvementMessage{thread: "other", MessageID: "old", Role: "customer", at: now})
	observed, refs := arrivalEvidence(&item)
	if len(refs) != 2 || refs[0].MessageID != "start" || refs[1].MessageID != "later" ||
		refs[1].ConversationID != thread || !refs[1].CustomerAt.Equal(raw.Messages[2].CreatedAt) ||
		observed != raw.Messages[2].CreatedAt.UnixMicro() || observed <= item.Sources[0].CustomerAt.UnixMicro() {
		t.Fatalf("incorrect availability or citations: %v %v", observed, refs)
	}
	item.Issues = nil
	if at, refs := arrivalEvidence(&item); at != item.Sources[0].CustomerAt.UnixMicro() || len(refs) > 0 {
		t.Fatal("an unanalyzed request must retain its source time without synthetic citations")
	}
	raw.Messages[2].ID = "replaced"
	next := buildImprovementSnapshot(raw).items[0]
	if next.Version == item.Version {
		t.Fatal("replacement with same wording retained stale citations")
	}
	raw.Messages[1].ID = "deleted"
	missing := buildImprovementSnapshot(raw).items[0]
	if missing.Hold == "" || len(missing.Sources) != 1 || missing.Sources[0].ConversationID != thread ||
		!strings.Contains(missing.Sources[0].Warning, "first message") || missing.Sources[0].Question != "" || len(missing.messages) != 0 {
		t.Fatal("deleted anchor lost the authorized link or selected a different exchange")
	}
	raw.Messages[1].ID = "start"
	raw.Messages[4].CreatedAt = now.Add(time.Hour)
	// Keep the fixture in the repository's chronological order.
	raw.Messages[4], raw.Messages[5] = raw.Messages[5], raw.Messages[4]
	unavailable := buildImprovementSnapshot(raw).items[0]
	if unavailable.Hold == "" || len(unavailable.Sources) != 1 || !strings.Contains(unavailable.Sources[0].Warning, "last message") || len(unavailable.messages) != 0 {
		t.Fatal("a later turn entered the earlier request")
	}
}

func TestImprovementExtractionRequiresActualCustomerEvidence(t *testing.T) {
	row := ImprovementPreviewItem{Item: improvement.Item{ID: "row", Scope: improvement.Scope{Workspace: "workspace"}, Version: "v1"}, messages: []improvementMessage{
		{MessageID: "private-customer-id", Role: "customer", Channel: "web", Text: "Stop renewal and request a refund."},
		{MessageID: "private-team-id", Role: "teammate", Text: "Confirm who purchased it."},
	}}
	result := `{"status":"issues","reason":"Two decisions","issues":[{"request":"Stop renewal","failure":"Missing instructions","response":"","diagnosis":"missing_guidance","change":"Explain the renewal setting","conditions":"","unknowns":"","source_quote":"","messages":["m1"]},{"request":"Return payment","failure":"Unknown eligibility","response":"","diagnosis":"policy","change":"Confirm eligibility","conditions":"","unknowns":"Purchase channel","source_quote":"","messages":["m1"]}]}`
	for _, ref := range []string{"m1", "m2", "m9"} {
		response := strings.ReplaceAll(result, "m1", ref)
		provider := &scriptedImprovementJudge{answers: []string{response, response}}
		extracted, calls, failure := (improvementJudge{provider: provider}).extract(context.Background(), row)
		schema, _ := json.Marshal(provider.requests[0].JSONSchema)
		payload := provider.requests[0].Messages[0].Content
		if !strings.Contains(string(schema), `"enum":["m1"]`) || strings.Contains(payload, `"ref":"m2"`) || !strings.Contains(payload, "Confirm who purchased it") {
			t.Fatal("only customer references may be cited, with teammate evidence still available")
		}
		if strings.Contains(provider.requests[0].Messages[0].Content, "private-") || provider.operations[0] != improvementAnalyze || provider.requests[0].Model != improvementFlash {
			t.Fatal("unscoped analysis")
		}
		if ref == "m1" {
			if failure != "" || len(extracted.Issues) != 2 || extracted.Issues[0].MessageIDs[0] != "private-customer-id" {
				t.Fatal(extracted, failure)
			}
			copy := row
			applyImprovementExtraction(&copy, extracted)
			if copy.Parts != 2 || copy.Hold == "" {
				t.Fatal("independent corrections collapsed")
			}
		} else if failure != "schema" {
			t.Fatalf("invalid anchor %s was accepted", ref)
		} else if len(calls) != 2 || calls[0].Validation != "customer_refs" || calls[1].Validation != "customer_refs" || provider.requests[0].SystemPrompt == provider.requests[1].SystemPrompt {
			t.Fatal("invalid citation was not diagnosed and retried with corrective guidance")
		}
	}
}

func TestImprovementEditsRequireVerifiedQuoteAndDocument(t *testing.T) {
	row := ImprovementPreviewItem{Item: improvement.Item{ID: "row", Scope: improvement.Scope{Workspace: "workspace"}, Documents: []string{"doc"}, Facts: improvement.Facts{Request: "Cancel renewal"}}, Published: "Owners can cancel from account settings."}
	valid := `{"action":"edit","change":"Explain owner access","basis":"Owners can cancel from account settings.","test":"Ask as a viewer","unknowns":""}`
	for _, basis := range []string{row.Published, "All viewers can cancel from settings."} {
		response := strings.Replace(valid, row.Published, basis, 1)
		provider := &scriptedImprovementJudge{answers: []string{response, response}}
		got, _, failure := (improvementJudge{provider: provider}).propose(context.Background(), row)
		if (failure == "") != (basis == row.Published) || (got != nil) != (basis == row.Published) {
			t.Fatal(got, failure)
		}
	}
}

func TestImprovementDraftRoutesOnly(t *testing.T) {
	answer := `{"title":"Reset a password","content":"Request a reset link."}`
	provider := &scriptedImprovementJudge{answers: []string{answer, answer}}
	service := &SupportCoverageDraftService{llmProvider: provider}
	detail := &model.SupportCoverageGapDetail{SupportCoverageGap: model.SupportCoverageGap{Title: "Password reset", WorkspaceID: "workspace"}}
	if _, err := service.generateDraftFromEvidence(context.Background(), detail); err != nil {
		t.Fatal(err)
	}
	if _, err := service.generateUpdateFromEvidence(context.Background(), detail, &model.DocsContent{ContentText: "Reset a password."}); err != nil {
		t.Fatal(err)
	}
	for i, request := range provider.requests {
		if request.Model != improvementFlash || provider.operations[i] != improvementPropose || !request.JSONSchemaStrict {
			t.Fatalf("wrong draft route: %s", request.Model)
		}
	}
}

func TestImprovementSnapshotPairsRepliesWithTheRelevantQuestion(t *testing.T) {
	now := time.Now().UTC()
	thread := "thread"
	gap := "gap"
	rows := repository.ReplayInput{
		Gaps:          []repository.ReplayGap{{SupportCoverageGap: model.SupportCoverageGap{ID: gap, WorkspaceID: "ws", Title: "Update an incorrect logo"}}},
		Evidence:      []model.SupportGapEvidence{{ID: "one", GapID: gap, ConversationID: &thread, CreatedAt: now}},
		Conversations: []repository.ReplayConversation{{ID: thread, Channel: "email"}},
	}
	add := func(id, role, text string) {
		rows.Messages = append(rows.Messages, repository.ReplayMessage{ConversationID: thread, ID: id, SenderType: role, MessageType: "reply", CreatedAt: now.Add(time.Duration(len(rows.Messages)-30) * time.Minute), Content: text})
	}
	add("intro", "customer", "Hello")
	add("greeting", "ai", "How can I help?")
	for range 4 {
		add("details", "customer", "Here are the additional details")
		add("ack", "user", "Checking now.")
	}
	add("brand", "customer", "How do I replace an incorrect logo?")
	add("firstAI", "ai", "Please ask a teammate to replace the logo.")
	add("firstReply", "agent", "Choose your new logo in the editor.")
	add("closing", "user", "Glad to help!")
	add("payment", "customer", "What is the new billing frequency?")
	add("lastAI", "ai", "Ask about the invoice.")
	add("lastReply", "agent", "The billing interval is annual.")
	for range 4 {
		add("followup", "customer", "More details")
		add("thanks", "user", "Thank you.")
	}
	first := buildImprovementSnapshot(rows).items[0]
	if len(first.Sources) != 1 || first.Sources[0].MessageID != "brand" || !strings.Contains(first.Facts.AIAnswer, "logo") || first.Facts.Reply != "Choose your new logo in the editor." || !first.Sources[0].CustomerAt.Equal(rows.Messages[10].CreatedAt) {
		t.Fatalf("first question joined to the wrong reply: %+v", first.Sources)
	}
	if len(first.messages) > 10 || !slices.ContainsFunc(first.messages, func(m improvementMessage) bool { return m.MessageID == "brand" }) {
		t.Fatal("the selected customer message was omitted")
	}
	rows.Gaps[0].Title = "Explain the billing frequency"
	second := buildImprovementSnapshot(rows).items[0]
	if second.Sources[0].MessageID != "payment" || second.Facts.AIAnswer != "Ask about the invoice." || second.Facts.Reply != "The billing interval is annual." {
		t.Fatal("did not find the later independent request")
	}
}

func TestImprovementSnapshotLimitsPersonalDetailsAndQuotedReplies(t *testing.T) {
	thread, gap, customer, staff := "thread", "gap", "Sample Visitor", "Example Teammate"
	now := time.Now().UTC()
	raw := repository.ReplayInput{
		Gaps:          []repository.ReplayGap{{SupportCoverageGap: model.SupportCoverageGap{ID: gap, WorkspaceID: "ws", Title: "Help Sample Visitor with password resets"}}},
		Evidence:      []model.SupportGapEvidence{{ID: "one", GapID: gap, ConversationID: &thread, CreatedAt: now}},
		Conversations: []repository.ReplayConversation{{ID: thread, Channel: "email", CustomerName: &customer}},
		Messages: []repository.ReplayMessage{
			{ConversationID: thread, ID: "m1", SenderType: "customer", CreatedAt: now, Content: "Sample Visitor here. Can I reset a password? +44 7700 900123\nBest regards,\nPrivate signature"},
			{ConversationID: thread, ID: "m2", SenderType: "user", CreatedAt: now, SenderDisplayName: &staff, Content: "Example Teammate here. Request a reset link.\nOn Monday someone wrote:\nQuoted history"},
		}}
	item := buildImprovementSnapshot(raw).items[0]
	body, _ := json.Marshal([]any{item, item.messages})
	for _, leak := range []string{customer, staff, "Quoted history", "Private signature", "900123"} {
		if strings.Contains(string(body), leak) {
			t.Fatalf("unnecessary detail %q", leak)
		}
	}
	if !strings.Contains(item.Facts.Question, "password") || !strings.Contains(item.Facts.Reply, "reset link") {
		t.Fatal("lost issue or response")
	}
	if improvementExcerpt("界面测试", 3) != "界面测" {
		t.Fatal("invalid Unicode excerpt")
	}
}

func TestImprovementLegacyExchangePrioritizesQuestionOverCopiedReply(t *testing.T) {
	now := time.Now().UTC()
	thread := "thread"
	form := "- **First name:** Sample - **Last name:** Tester - **Email:** example@example.invalid - **Company name:** Sample Company - **Message:** How can I set a tracking domain?"
	if got := improvementExcerpt(form, 440); strings.Contains(got, "Sample") || strings.Contains(got, "Tester") || strings.Contains(got, "example.invalid") || !strings.Contains(got, "tracking domain?") {
		t.Fatalf("contact fields included or the request was lost: %q", got)
	}
	if got := improvementExcerpt("I need to change the workspace name: where can I do that?", 440); !strings.Contains(got, "where can I do that?") {
		t.Fatal("a product question was mistaken for a form")
	}
	gap := model.SupportCoverageGap{ID: "gap", WorkspaceID: "workspace", Title: "Configure a tracking domain"}
	data := repository.ReplayInput{
		Gaps:          []repository.ReplayGap{{SupportCoverageGap: gap}},
		Evidence:      []model.SupportGapEvidence{{ID: "e", GapID: "gap", ConversationID: &thread, CreatedAt: now, Excerpt: "Thanks for getting back to us."}},
		Conversations: []repository.ReplayConversation{{ID: thread, Channel: "email"}},
		Messages:      []repository.ReplayMessage{{ID: "m", ConversationID: thread, SenderType: "customer", MessageType: "reply", CreatedAt: now, Content: form}},
	}
	item := buildImprovementSnapshot(data).items[0]
	if item.Facts.Request != gap.Title || !strings.Contains(item.Facts.Question, "tracking domain?") || strings.Contains(item.messages[0].Text, "Tester") {
		t.Fatal("legacy evidence displaced the actual request")
	}
}
