package service

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestCoveragePlacementThreads(t *testing.T) {
	const pitch = "What are your rates for a sponsored article on your site?"
	for _, evidence := range []CoverageConversationAnalysisInput{
		{hasLinkedTask: true},
		{RetrievalTraces: []CoverageRetrievalTraceInput{{CitedSourceIDs: []string{"placement-rates"}}}},
		{Messages: []CoverageConversationMessage{{SenderType: "ai", AIReplyKind: supportReplyKindAnswer}}},
	} {
		evidence.Channel = "email"
		evidence.Messages = append([]CoverageConversationMessage{{SenderType: "customer", Content: pitch}}, evidence.Messages...)
		if _, skip := classifyCoverageConversationLocally(evidence); skip {
			t.Error("discarded a possible customer request for the workspace's own services")
		}
	}
	for _, tc := range []struct {
		name, subject, body, followup string
		skip                          bool
	}{
		{"acknowledged", "Publishing", pitch, "", true},
		{"reminder", "Publishing", pitch, "Just following up!", true},
		{"insert", "Placement", "How much do you charge for link insertion on your blog?", "Thanks!", true},
		{"mixed", "Publishing", pitch, "I need to access my subscription", false},
		{"genuine prospect", "Publishing", "What are your rates for a platform to schedule sponsored posts on your site?", "", false},
		{"support", "Payment failed", pitch, "", false},
		{"reported", "Fwd: Publishing", pitch, "", false},
		{"different topic", "Placement", pitch, "Can I change my login?", false},
		{"feature", "Pricing", "Does your platform support guest posts? What are your rates?", "", false},
		{"keyword", "Guest posts", "Do you have a tutorial on guest posts on your site?", "", false},
		{"named publication", "Outreach", "Please share your rates for a guest post on magazine.example.", "Any updates?", true},
		{"named backlink", "Partnership", "I'd like a dofollow backlink on https://www.magazine.example.", "", true},
		{"ongoing", "Sale", "As agreed, please confirm your rates for a guest post on magazine.example.", "", false},
		{"paid service", "Order", "My dashboard shows your rates for a guest post on magazine.example. Can I change the date?", "", false},
		{"ambiguous domain", "Pricing", "What are your rates for guest posts? Contact me at agency.example.", "", false},
		{"handoff to deal", "Outreach", pitch, "We agreed to your rates. Here is the draft.", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := CoverageConversationAnalysisInput{Channel: "email", Subject: tc.subject, Messages: []CoverageConversationMessage{
				{SenderType: "customer", Content: tc.body},
				{SenderType: "ai", AIReplyKind: supportReplyKindHandoff, Content: "I have passed this to the team."},
			}}
			if tc.followup != "" {
				input.Messages = append(input.Messages, CoverageConversationMessage{SenderType: "customer", Content: tc.followup})
			}
			got, skip := classifyCoverageConversationLocally(input)
			if skip != tc.skip || skip && got.ConversationType != "cold_outreach" {
				t.Fatalf("unexpected classification %+v skip %v", got, skip)
			}
			input.HasHumanReply = true
			if _, skip := classifyCoverageConversationLocally(input); skip {
				t.Fatal("human thread should reach analysis")
			}
			input.Channel, input.HasHumanReply = "widget", false
			if _, skip := classifyCoverageConversationLocally(input); skip {
				t.Fatal("customer chat filtered")
			}
		})
	}
}

func TestCoverageAvoidableReplyEvidence(t *testing.T) {
	at := time.Now().UTC()
	messages := []CoverageConversationMessage{
		{ID: "start", SenderType: "customer", Content: "How do I enable weekly summaries?"},
		{ID: "answer", SenderType: "ai", AIReplyKind: supportReplyKindAnswer},
		{ID: "solution", SenderType: "user", CreatedAt: at, Content: "In Reports select Weekly, then click Save."},
		{ID: "extra", SenderType: "user", CreatedAt: at.Add(time.Hour), Content: "You're welcome!"},
	}
	input := CoverageConversationAnalysisInput{Messages: messages}
	for _, id := range []string{"", "start", "answer", "extra", "missing"} {
		if input.avoidableReplyAt(id) != nil {
			t.Errorf("unverified reply %q", id)
		}
	}
	if got := input.avoidableReplyAt("solution"); got == nil || !got.Equal(at) {
		t.Fatalf("wrong reply time %v", got)
	}
	for _, m := range [][]CoverageConversationMessage{messages[1:], {messages[0], messages[2], messages[1]}, {messages[2]}} {
		if (CoverageConversationAnalysisInput{Messages: m}).avoidableReplyAt("solution") != nil {
			t.Error("accepted a reply without a customer then AI exchange")
		}
	}
	for _, kind := range []string{supportReplyKindGreeting, "inactivity_follow_up"} {
		messages[1].AIReplyKind = kind
		if input.avoidableReplyAt("solution") != nil {
			t.Errorf("accepted %q alone as AI engagement", kind)
		}
	}
	messages[1].AIReplyKind = supportReplyKindHandoff
	messages[0].Content = "Please let me speak to a human."
	if input.avoidableReplyAt("solution") != nil || lastHumanReplyAfterAI(messages) == nil {
		t.Error("explicit handoff should only count as observed")
	}
	messages[0].Content = "¿Puedo hablar con alguien?"
	start, requested := at.Add(-time.Hour), at.Add(-time.Minute)
	input.SegmentStartAt, input.requestedHumanAt = &start, &requested
	if input.avoidableReplyAt("solution") != nil {
		t.Error("ignored recorded customer request")
	}
	for _, requested = range []time.Time{start.Add(-time.Hour), at.Add(time.Hour)} {
		if input.avoidableReplyAt("solution") == nil {
			t.Error("request outside the relevant exchange blocked a valid signal")
		}
	}
}

func TestCoverageFixHintsAndSecondarySteps(t *testing.T) {
	analysis := func(title, change string, extra ...CoverageRecommendedFix) model.SupportCoverageConversationAnalysis {
		first := CoverageRecommendedFix{Type: "update_article", Priority: "primary", TargetID: "doc1", SuggestedChange: change}
		raw, err := json.Marshal(CoverageConversationAnalysisResult{RecommendedFixes: append([]CoverageRecommendedFix{first}, extra...)})
		if err != nil {
			t.Fatal(err)
		}
		return model.SupportCoverageConversationAnalysis{CanonicalTitle: title, CustomerNeed: "Help with message delivery", AIFailure: "No instructions", PrimaryRecommendationType: first.Type, RawOutput: raw}
	}
	original := analysis("Relay version 551908 disabled", "Explain how to restore relay delivery")
	hints := coverageFixHints(original)
	data, err := json.Marshal(map[string]any{"fix_hints": hints})
	if err != nil || len(hints) > 12 || strings.Contains(string(data), "551908") {
		t.Fatalf("unexpected stored hints %s %v", data, err)
	}
	for _, other := range []model.SupportCoverageConversationAnalysis{
		analysis("Outgoing messages blocked", "Document recovery for version: 551908"),
		analysis("Outgoing messages blocked", "To restore delivery, relay settings must be reset"),
	} {
		if !sharesCoverageFixHint(coverageFixHints(other), data) {
			t.Error("did not retrieve a paraphrased correction")
		}
	}
	if sharesCoverageFixHint(coverageFixHints(analysis("Unrelated", "Order 551908 is late")), data) || sharesCoverageFixHint(hints, json.RawMessage(`{}`)) {
		t.Error("bare numbers or missing metadata should not match")
	}
	if got := coverageFixHints(analysis("HTTP 500", "Order-73194")); len(got) != 0 {
		t.Error("a generic status or order number is not a grouping signal")
	}
	secondary := CoverageRecommendedFix{Type: "update_article", Priority: "secondary", TargetID: "doc1", SuggestedChange: "Include a screenshot"}
	other := analysis("Delivery blocked", "Explain the delivery remedy", secondary)
	if !strings.Contains(coverageFixDescription(other), secondary.SuggestedChange) {
		t.Fatal("omitted extra work from the matching decision")
	}
	if !compatibleOpenCoverageFixes(original, other) || compatibleCoverageFixes(original, other) {
		t.Error("allow an extra step on the same target only for open work")
	}
	for _, change := range []func(*CoverageRecommendedFix){
		func(f *CoverageRecommendedFix) { f.Priority = "primary" },
		func(f *CoverageRecommendedFix) { f.TargetID = "doc2" },
		func(f *CoverageRecommendedFix) { f.Type = "add_action" },
	} {
		altered := secondary
		change(&altered)
		if compatibleOpenCoverageFixes(original, analysis("New work", "Other", altered)) {
			t.Error("independent action or target merged")
		}
	}
}

func TestCoverageShippedRepairNeedsCorroboration(t *testing.T) {
	at := time.Now().UTC()
	const shipped = "We've deployed a fix. Please retry."
	messages := []CoverageConversationMessage{
		{SenderType: "customer", Content: "Export stops with EXP_904", CreatedAt: at},
		{SenderType: "user", Content: shipped, CreatedAt: at.Add(time.Minute)},
	}
	for _, tc := range []struct {
		name, reply, task, category, change string
		extra, followup, exclude            bool
	}{
		{"shipped", shipped, "Handle EXP_904", "bug", "Repair EXP_904", false, false, true},
		{"confirmed then offered follow-up", "This issue has been fixed. Please let us know if the issue persists.", "Handle EXP_904", "bug", "Repair EXP_904", false, false, true},
		{"deployment contingent", "If we've deployed a fix please retry", "Handle EXP_904", "bug", "Repair EXP_904", false, false, false},
		{"multiple task errors", shipped, "Handle EXP_904 and EXP_906", "bug", "Repair EXP_904", false, false, false},
		{"new detection", shipped, "Handle EXP_904", "bug", "Detect EXP_904 automatically", false, false, false},
		{"task alone", "We'll investigate", "Handle EXP_904", "bug", "Repair EXP_904", false, false, false},
		{"no matching task", shipped, "Handle EXP_901", "bug", "Repair EXP_904", false, false, false},
		{"new failure", shipped, "Handle EXP_904", "bug", "Repair EXP_905", false, false, false},
		{"different deployment", "We've deployed a fix for EXP_905", "Handle EXP_904", "bug", "Repair EXP_904", false, false, false},
		{"mixed codes", shipped, "Handle EXP_904", "bug", "Repair EXP_904 and EXP_905", false, false, false},
		{"unfinished", "We have not deployed a fix", "Handle EXP_904", "bug", "Repair EXP_904", false, false, false},
		{"future", "Once we've deployed a fix we will reply", "Handle EXP_904", "bug", "Repair EXP_904", false, false, false},
		{"test only", "We've deployed a fix to staging", "Handle EXP_904", "bug", "Repair EXP_904", false, false, false},
		{"knowledge", shipped, "Handle EXP_904", "outdated_knowledge", "Document EXP_904", false, false, false},
		{"independent", shipped, "Handle EXP_904", "bug", "Repair EXP_904", true, false, false},
		{"recurrence", shipped, "Handle EXP_904", "bug", "Repair EXP_904", false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			thread := slices.Clone(messages)
			thread[1].Content = tc.reply
			if tc.followup {
				thread = append(thread, CoverageConversationMessage{SenderType: "customer", Content: "I still get EXP_904", CreatedAt: at.Add(time.Hour)})
			}
			incident := coverageIncidentFrom(thread)
			incident.matchTasks([]string{tc.task})
			result := CoverageConversationAnalysisResult{HasGap: true, IsSupportQuery: true, ConversationType: "support_query", GapCategory: tc.category, Confidence: 0.91, ShouldRunRetrieval: true,
				RecommendedFixes: []CoverageRecommendedFix{{Type: "improve_workflow", SuggestedChange: tc.change}}}
			if tc.extra {
				result.RecommendedFixes = append(result.RecommendedFixes, CoverageRecommendedFix{SuggestedChange: "Document recovery"})
			}
			incident.excludeShippedRepair(&result)
			if result.HasGap == tc.exclude || !result.IsSupportQuery || tc.exclude && (len(result.RecommendedFixes) != 0 || result.ShouldRunRetrieval || result.Confidence > 0) {
				t.Fatalf("unexpected result %+v", result)
			}
		})
	}
}

func TestCoverageIncidentBoundaries(t *testing.T) {
	for _, report := range []string{"Error 500", "Ticket-41476 failed", "I have version 12345678", "Unsupported version 123", "version 12345678 and version 12345679 failed", "Cannot open order-32479", "Error 000000", "My account failed with HTTP 401"} {
		if got := crossThreadIncidentCode(report); got != "" {
			t.Errorf("weak identifier %q => %q", report, got)
		}
	}
	if got := crossThreadIncidentCode("Publishing failed with unsupported version: 12345678"); got != "version12345678" {
		t.Errorf("missed version %q", got)
	}
	at := time.Now().UTC()
	incident := coverageIncidentFrom([]CoverageConversationMessage{
		{SenderType: "customer", Content: "Export failed with EXP_904", CreatedAt: at},
		{SenderType: "user", Content: "We deployed a fix for EXP_904.", CreatedAt: at.Add(time.Minute)},
		{SenderType: "customer", Content: "Thanks, that worked!", CreatedAt: at.Add(2 * time.Minute)},
		{SenderType: "user", Content: "You're welcome.", CreatedAt: at.Add(3 * time.Minute)},
	})
	incident.matchTasks([]string{"Fix export error EXP_904"})
	for _, tc := range []struct {
		change string
		keep   bool
	}{
		{"Document the temporary workaround for EXP_904.", false},
		{"Explain when to retry after deployment for EXP_904.", false},
		{"Document the temporary workaround for EXP_905.", true},
		{"Explain when to escalate EXP_904 and how to retry after deployment.", true},
		{"Document the temporary workaround for EXP_904 and how to recover files.", true},
		{"Document how to diagnose EXP_904.", true},
	} {
		out := CoverageConversationAnalysisResult{HasGap: true, GapCategory: "knowledge", RecommendedFixes: []CoverageRecommendedFix{{Type: "create_article", SuggestedChange: tc.change}}}
		incident.excludeShippedRepair(&out)
		if out.HasGap != tc.keep {
			t.Errorf("incorrect disposition for %q", tc.change)
		}
	}
}
