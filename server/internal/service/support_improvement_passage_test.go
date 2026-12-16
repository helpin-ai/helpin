package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/helpin-ai/helpin/server/internal/improvement"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestImprovementPassageRetainsSpecificQuestionAndConditions(t *testing.T) {
	setup := strings.Repeat("There has been a lot of activity on this project. ", 35)
	question := "Only workspace owners may request an invoice correction. How can an owner change the invoice address?"
	body := setup + question + " " + strings.Repeat("Additional background. ", 30) + "\nBest regards,\nPrivate signature"
	got := improvementPassage(body, "Change invoice address and request invoice correction", 365)
	if !strings.Contains(got, question) || !strings.HasPrefix(got, "…") || strings.Contains(got, "Private") || utf8.RuneCountInString(got) > 365 {
		t.Fatalf("lost question or conditions %q", got)
	}
	for i := 1; i < 80; i++ {
		if text := improvementPassage(strings.Repeat("質問と返答。", 100), "返答", i); !utf8.ValidString(text) || utf8.RuneCountInString(text) > i {
			t.Fatal(i)
		}
	}
	now := time.Now()
	source, excerpts := improvementPublicExchange(repository.ReplayConversation{ID: "one"}, []repository.ReplayMessage{
		{ID: "reply", SenderType: "customer", MessageType: "reply", Content: body, CreatedAt: now},
		{ID: "csat", SenderType: "agent", MessageType: "csat_survey", Content: "Private survey text", CreatedAt: now},
	}, "Change invoice address and request invoice correction")
	if len(excerpts) != 1 || source.MessageID != "reply" || source.Answer != "" || !strings.Contains(source.Question, question) {
		t.Fatalf("invalid public exchange: %v", source)
	}
}

func TestImprovementClaimsRequireActualEvidence(t *testing.T) {
	row := ImprovementPreviewItem{Item: improvement.Item{ID: "one", Scope: improvement.Scope{Workspace: "workspace"}, Version: "v", Documents: []string{"doc"}},
		Published: "Owners can change the invoice address from billing settings.",
		messages:  []improvementMessage{{Role: "customer", MessageID: "customer", Text: "How do I change the address?"}, {Role: "teammate", MessageID: "team", Text: "I did this for you once."}}}
	run := func(result ImprovementExtraction) ImprovementExtraction {
		for i := range result.Issues {
			if result.Issues[i].SourceQuote == "" {
				// The provider must send this field even when the persisted
				// result can omit an empty quote.
				result.Issues[i].SourceQuote = " "
			}
		}
		raw, _ := json.Marshal(result)
		p := &scriptedImprovementJudge{answers: []string{string(raw)}}
		got, _, err := (improvementJudge{provider: p}).extract(context.Background(), row)
		if err != "" {
			t.Fatal(err)
		}
		return got
	}
	solved := run(ImprovementExtraction{Status: "handled", Reason: "Staff resolved it", Issues: []ImprovementIssue{}})
	if solved.Status != "insufficient" {
		t.Fatal("human resolution passed as a correct AI response")
	}
	for _, quote := range []string{"", "All visitors can do this.", row.Published} {
		result := run(ImprovementExtraction{Status: "issues", Reason: "Check current guidance", Issues: []ImprovementIssue{{
			Request: "Change invoice address", Change: "Test whether billing instructions are found", Diagnosis: "retrieval", SourceQuote: quote, MessageIDs: []string{"m1"},
		}}})
		got := result.Issues[0]
		if (got.Diagnosis == "retrieval") != (quote == row.Published) || (got.SourceQuote != "") != (quote == row.Published) {
			t.Fatal(got)
		}
	}
	feedback := ImprovementExtraction{Status: "issues", Reason: "Independent requests", Issues: []ImprovementIssue{}}
	for i := 0; i < 8; i++ {
		feedback.Issues = append(feedback.Issues, ImprovementIssue{Request: fmt.Sprint("Question ", i), Change: fmt.Sprint("Fix ", i), Diagnosis: "missing_guidance", MessageIDs: []string{"m1"}})
	}
	if len(run(feedback).Issues) != 8 {
		t.Fatal("multi-issue feedback was silently truncated")
	}
}

func TestImprovementTruncatedResponseRecordedAndRejected(t *testing.T) {
	raw := `{"status":"insufficient","reason":"Check with owner","issues":[]}`
	provider := &scriptedImprovementJudge{answers: []string{raw, raw}, finishes: []string{"length", "stop"}}
	row := ImprovementPreviewItem{Item: improvement.Item{ID: "r", Scope: improvement.Scope{Workspace: "ws"}, Version: "v"}, messages: []improvementMessage{{Role: "customer", MessageID: "id", Text: "Can I edit my invoice?"}}}
	r, usage, failure := (improvementJudge{provider: provider}).extract(context.Background(), row)
	if failure != "" || r.Status != "insufficient" || len(usage) != 2 || usage[0].Validation != "output_limit" || usage[0].Failure != "schema" || usage[0].Output == 0 || usage[0].Model == "" || !strings.Contains(provider.requests[1].SystemPrompt, "output space") {
		t.Fatalf("invalid recovery %+v %q", usage, failure)
	}
}

func TestImprovementAllSourcesRequiredForSingleCorrection(t *testing.T) {
	for _, both := range []bool{false, true} {
		row := ImprovementPreviewItem{Item: improvement.Item{ID: "a", Conversations: []string{"t1", "t2"}}, messages: []improvementMessage{
			{thread: "t1", Role: "customer", MessageID: "m1"}, {thread: "t2", Role: "customer", MessageID: "m2"},
		}}
		messages := []string{"m1"}
		if both {
			messages = append(messages, "m2")
		}
		applyImprovementExtraction(&row, ImprovementExtraction{Status: "issues", Issues: []ImprovementIssue{{Request: "Read invoices", Change: "Test authorized access", MessageIDs: messages}}})
		if both != (row.Hold == "") {
			t.Fatal("a judgment could absorb unexamined evidence")
		}
	}
}

func TestImprovementMachineReportsRequireConsistentSource(t *testing.T) {
	m := improvementMessage{Channel: "email", Role: "customer", Text: "This is a DMARC aggregate report for an account. Generated with Mail::DMARC"}
	if !onlyAutomatedReports([]improvementMessage{m, m}, 2) {
		t.Fatal("repeated automated reports missed")
	}
	for _, other := range []improvementMessage{
		{Role: "customer", Channel: "web", Text: m.Text},
		{Role: "customer", Channel: "email", Text: m.Text + " How do I resolve these failures?"},
		{Role: "customer", Channel: "email", Text: "Find attached the DMARC aggregate report."},
		{Role: "teammate", Channel: "email", Text: m.Text},
	} {
		if onlyAutomatedReports([]improvementMessage{m, other}, 2) {
			t.Fatal("reported error suppressed")
		}
	}
}

func TestImprovementSplitOnlyUsesCitedExchanges(t *testing.T) {
	now := time.Now()
	parent := ImprovementPreviewItem{Item: improvement.Item{ID: "old", Conversations: []string{"thread", "other"}, Scope: improvement.Scope{Workspace: "workspace"}, Parts: 2, Version: "v1", Drafts: 1},
		Sources:        []ImprovementSource{{ConversationID: "thread", MessageID: "q1", Question: "Turn off renewal", Answer: "Open subscriptions"}, {ConversationID: "other", MessageID: "q3", Question: "Separate question"}},
		threadEvidence: map[string][]string{"thread": {"e1", "e2"}, "other": {"e3"}},
		messages: []improvementMessage{
			{thread: "thread", Role: "customer", MessageID: "q1", Text: "Turn off renewal"},
			{thread: "thread", Role: "teammate", Text: "Open subscriptions"},
			{thread: "thread", Role: "customer", MessageID: "q2", Text: "Can I get a refund?", at: now},
			{thread: "thread", Role: "teammate", Text: "Confirm who made the purchase"},
			{thread: "other", Role: "customer", MessageID: "q3", Text: "Separate question"},
		},
		Issues: []ImprovementIssue{{Request: "Turn off renewal", Change: "Explain renewal steps", MessageIDs: []string{"q1"}}, {Request: "Get refund", Change: "Check eligibility", MessageIDs: []string{"q2"}}},
	}
	// A bundle with an unaccounted-for source must stay together for review.
	incomplete := parent
	incomplete.Parts = 0
	applyImprovementExtraction(&incomplete, ImprovementExtraction{Status: "issues", Issues: parent.Issues})
	if incomplete.Hold == "" || incomplete.Parts != 0 || len(improvementParts(incomplete)) != 0 {
		t.Fatal("omitted one of the source conversations")
	}
	// A single correction also needs the right reply when the heuristic
	// initially focused on another question in the same conversation.
	single := parent
	single.Parts, single.Conversations = 0, []string{"thread"}
	single.Sources = []ImprovementSource{parent.Sources[0]}
	applyImprovementExtraction(&single, ImprovementExtraction{Status: "issues", Issues: parent.Issues[1:]})
	if single.Hold != "" || single.Sources[0].MessageID != "q2" || single.Facts.Reply != "Confirm who made the purchase" || !single.Sources[0].CustomerAt.Equal(now) {
		t.Fatal("did not update the focus to the cited exchange")
	}
	a := improvementParts(parent)
	parent.Issues[0], parent.Issues[1] = parent.Issues[1], parent.Issues[0]
	b := improvementParts(parent)
	if len(a) != 2 || len(b) != 2 || a[0].ID == a[1].ID {
		t.Fatal("missing independent changes")
	}
	for i, part := range a {
		if part.ID != b[i].ID || part.ProposalVersion != b[i].ProposalVersion || part.Drafts != 1 || part.Origin != "old" || len(part.Sources) != 1 || part.Hold != "" || len(part.Evidence) != 2 || part.Conversations[0] != "thread" {
			t.Fatal(part)
		}
		if part.Facts.Request == "Get refund" && (part.Sources[0].MessageID != "q2" || part.Facts.Reply != "Confirm who made the purchase" || !part.Sources[0].CustomerAt.Equal(now)) {
			t.Fatal("mixed replies across separate issues")
		}
	}
}
