package service

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestCoverageAutomatedMailRequiresCorroboration(t *testing.T) {
	const report = "Report Domain: example.org Submitter: example.net Report-ID: 45"
	const sender = "noreply-dmarc@example.net"
	const prospect = "person@example.org"
	const pitch = "I'd like to contribute a paid guest post on your blog. Do you accept submissions?"
	tests := []struct {
		name, from, subject, body, want string
	}{
		{"report", sender, report, "DMARC report attached", "transactional"},
		{"attachment only", sender, report, "", "transactional"},
		{"alternate format", sender, "DMARC Aggregate Report for example.org", "Find the aggregate report attached.", "transactional"},
		{"forwarded", sender, "Fwd: " + report, "DMARC report attached", ""},
		{"forwarded template", prospect, "Fwd: " + report, "This is a DMARC aggregate report generated with Mail::DMARC", ""},
		{"human", prospect, report, "Please check the DMARC report", ""},
		{"human report", prospect, report, "DMARC report attached", ""},
		{"unknown sender", "", report, "DMARC report attached", ""},
		{"technical question", sender, report, "Does this DMARC report indicate a failure?", ""},
		{"request without question", sender, report, "I need help reading this DMARC report.", ""},
		{"unrelated no reply", sender, "Payment failed", "My payment failed again", ""},
		{"placement offer", prospect, "Partnership", pitch, "cold_outreach"},
		{"publishing question", prospect, "Guest posts", "Can I schedule a guest post on your website?", ""},
		{"help with a pitch", prospect, "Re: Publishing", "Please help. " + pitch, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := model.SupportConversation{Channel: "email", Subject: tc.subject, CustomerEmail: &tc.from}
			m := model.SupportMessage{ID: "first", SenderType: "customer", Content: tc.body, MessageType: "reply"}
			in, err := BuildCoverageConversationAnalysisInputForSegment(c, CoverageConversationSegment{PublicMessages: []model.SupportMessage{m}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal(in)
			if err != nil || (tc.from != "" && strings.Contains(string(data), tc.from)) {
				t.Fatal("sender escaped local classification")
			}
			got, skip := classifyCoverageConversationLocally(in)
			if skip != (tc.want != "") || got.ConversationType != tc.want {
				t.Fatalf("got %+v skip %v", got, skip)
			}
			in.Channel = "widget"
			if _, skip := classifyCoverageConversationLocally(in); skip {
				t.Error("skipped a chat")
			}
			in.Channel = "email"
			in.Messages = append(in.Messages, CoverageConversationMessage{SenderType: "customer", Content: "Why is this failing?"})
			if _, skip := classifyCoverageConversationLocally(in); skip {
				t.Error("skipped a follow-up")
			}
		})
	}
}

func TestCoverageHumanReplyAfterAI(t *testing.T) {
	for _, tc := range []struct {
		roles string
		want  bool
	}{
		{"customer ai user", true},
		{"customer ai customer user", true},
		{"user customer ai", false},
		{"customer ai", false},
		{"customer user", false},
		{"ai customer user", false},
	} {
		var messages []CoverageConversationMessage
		for _, role := range strings.Fields(tc.roles) {
			messages = append(messages, CoverageConversationMessage{SenderType: role, CreatedAt: time.Unix(int64(len(messages)+1), 0)})
		}
		if (lastHumanReplyAfterAI(messages) != nil) != tc.want {
			t.Errorf("unexpected handoff for %s", tc.roles)
		}
	}
}

func TestCoverageFixCompatibility(t *testing.T) {
	issue := func(fixes ...CoverageRecommendedFix) model.SupportCoverageConversationAnalysis {
		raw, err := json.Marshal(CoverageConversationAnalysisResult{RecommendedFixes: fixes})
		if err != nil {
			t.Fatal(err)
		}
		return model.SupportCoverageConversationAnalysis{
			PrimaryRecommendationType: primaryRecommendationType(fixes), CustomerNeed: "Cannot invite coworkers",
			AIFailure: "AI gave an obsolete limit", RawOutput: raw,
		}
	}
	fix := CoverageRecommendedFix{Type: "update_article", TargetID: "one", TargetType: "docs", TargetURL: "https://example.org/a", Priority: "primary", SuggestedChange: "Update the invitation limit"}
	extra := CoverageRecommendedFix{Type: "add_action", TargetType: "tool_action", Priority: "secondary", SuggestedChange: "Allow admins to resend"}
	a := issue(fix, extra)
	if !strings.Contains(coverageFixDescription(issue(extra, fix)), fix.SuggestedChange) {
		t.Error("did not compare primary change")
	}
	other := fix
	other.TargetURL = "https://example.org/renamed"
	if !compatibleCoverageFixes(a, issue(extra, other)) {
		t.Error("same target and reordered fixes should be reviewed together")
	}
	other.TargetID = "two"
	if compatibleCoverageFixes(a, issue(extra, other)) || compatibleCoverageFixes(a, issue(fix)) || compatibleCoverageFixes(a, issue(extra)) {
		t.Error("different targets or different work must not be grouped")
	}
}
