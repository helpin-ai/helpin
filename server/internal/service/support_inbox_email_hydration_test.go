package service

import (
	"context"
	"strings"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/email/inboundhtml"
	"github.com/helpin-ai/helpin/server/internal/model"
)

type fakeSupportEmailLogReader struct {
	logs []model.SupportEmailLog
	err  error
}

func (f fakeSupportEmailLogReader) ListByConversation(context.Context, string, string) ([]model.SupportEmailLog, error) {
	return f.logs, f.err
}

func TestHydrateEmailBodiesHandlesNilRepo(t *testing.T) {
	messages := []model.SupportMessage{
		{ID: "msg-1", Content: "Fallback reply"},
	}

	hydrateEmailBodies(context.Background(), nil, "workspace-1", "conversation-1", messages)

	if messages[0].HTMLBody != "" || messages[0].EmailDeliveryStatus != "" {
		t.Fatalf("expected nil repo to leave message untouched, got %#v", messages[0])
	}
}

func TestHydrateEmailBodiesAddsInboundBodiesAndOutboundStatus(t *testing.T) {
	viaEmail := "email"
	messages := []model.SupportMessage{
		{ID: "inbound-1", ViaChannel: &viaEmail, Content: "Email reply"},
		{ID: "outbound-1", Content: "Agent fallback"},
		{ID: "outbound-2", Content: "Agent fallback failed"},
		{ID: "unmatched", Content: "Widget-only message"},
	}
	reader := fakeSupportEmailLogReader{
		logs: []model.SupportEmailLog{
			{
				Direction:    "inbound",
				MessageIDs:   model.DocsStringArray{"inbound-1"},
				FromEmail:    "website@acme.com",
				ToEmail:      "support@acme.on.helpin.email",
				CCEmails:     model.DocsStringArray{"teammate1@company.com", "teammate2@company.com"},
				BCCEmails:    model.DocsStringArray{"hidden@company.com"},
				ReplyTo:      "Taylor Visitor <taylor.visitor@example.com>",
				HTMLBody:     "<p>Email reply</p>",
				StrippedText: "Email reply",
			},
			{
				Direction:  "outbound",
				MessageIDs: model.DocsStringArray{"outbound-1"},
				Status:     "delivered",
			},
			{
				Direction:    "outbound",
				MessageIDs:   model.DocsStringArray{"outbound-2"},
				Status:       "bounced",
				ErrorMessage: "Mailbox unavailable",
			},
		},
	}

	hydrateEmailBodies(context.Background(), reader, "workspace-1", "conversation-1", messages)

	if messages[0].HTMLBody != "<p>Email reply</p>" || messages[0].StrippedText != "Email reply" {
		t.Fatalf("expected inbound email body hydration, got %#v", messages[0])
	}
	if messages[0].EmailFrom != "website@acme.com" {
		t.Fatalf("expected inbound from hydration, got %#v", messages[0])
	}
	if messages[0].EmailReplyTo != "Taylor Visitor <taylor.visitor@example.com>" {
		t.Fatalf("expected inbound reply-to hydration, got %#v", messages[0])
	}
	if messages[0].EmailTo != "support@acme.on.helpin.email" {
		t.Fatalf("expected inbound to hydration, got %#v", messages[0])
	}
	if len(messages[0].EmailCC) != 2 || messages[0].EmailCC[0] != "teammate1@company.com" || messages[0].EmailCC[1] != "teammate2@company.com" {
		t.Fatalf("expected inbound cc hydration, got %#v", messages[0].EmailCC)
	}
	if len(messages[0].EmailBCC) != 1 || messages[0].EmailBCC[0] != "hidden@company.com" {
		t.Fatalf("expected inbound bcc hydration, got %#v", messages[0].EmailBCC)
	}
	if messages[1].EmailDeliveryStatus != "delivered" || messages[1].EmailDeliveryError != "" {
		t.Fatalf("expected delivered outbound status, got %#v", messages[1])
	}
	if messages[2].EmailDeliveryStatus != "bounced" || messages[2].EmailDeliveryError != "Mailbox unavailable" {
		t.Fatalf("expected bounced outbound status and error, got %#v", messages[2])
	}
	if messages[3].HTMLBody != "" || messages[3].EmailDeliveryStatus != "" {
		t.Fatalf("expected unmatched widget message to remain unhydrated, got %#v", messages[3])
	}
}

func TestHydrateEmailBodiesUsesCurrentProjectionIncludingExplicitFalse(t *testing.T) {
	viaEmail := "email"
	messages := []model.SupportMessage{
		{ID: "quoted", ViaChannel: &viaEmail},
		{ID: "not-quoted", ViaChannel: &viaEmail},
	}
	reader := fakeSupportEmailLogReader{logs: []model.SupportEmailLog{
		{
			Direction:                 "inbound",
			MessageIDs:                model.DocsStringArray{"quoted"},
			EmailVisibleText:          "Fresh reply",
			EmailQuotedText:           "Old reply",
			EmailHasQuotedContent:     true,
			EmailProjectionConfidence: inboundhtml.ProjectionConfidenceHigh,
			EmailProjectionVersion:    inboundhtml.CurrentProjectionVersion,
		},
		{
			Direction:                 "inbound",
			MessageIDs:                model.DocsStringArray{"not-quoted"},
			EmailVisibleText:          "Only reply",
			EmailHasQuotedContent:     false,
			EmailProjectionConfidence: inboundhtml.ProjectionConfidenceNone,
			EmailProjectionVersion:    inboundhtml.CurrentProjectionVersion,
		},
	}}

	hydrateEmailBodies(context.Background(), reader, "workspace-1", "conversation-1", messages)

	if messages[0].EmailVisibleText != "Fresh reply" || messages[0].EmailQuotedText != "Old reply" {
		t.Fatalf("current quoted projection not hydrated: %#v", messages[0])
	}
	if messages[0].EmailHasQuotedContent == nil || !*messages[0].EmailHasQuotedContent {
		t.Fatalf("quoted projection flag = %#v, want true", messages[0].EmailHasQuotedContent)
	}
	if messages[1].EmailHasQuotedContent == nil || *messages[1].EmailHasQuotedContent {
		t.Fatalf("no-quote projection flag = %#v, want explicit false", messages[1].EmailHasQuotedContent)
	}
}

func TestHydrateEmailBodiesProjectsLegacyHTMLInMemory(t *testing.T) {
	viaEmail := "email"
	messages := []model.SupportMessage{{ID: "legacy", ViaChannel: &viaEmail}}
	reader := fakeSupportEmailLogReader{logs: []model.SupportEmailLog{{
		Direction:    "inbound",
		MessageIDs:   model.DocsStringArray{"legacy"},
		HTMLBody:     `<p>Fresh reply</p><div class="gmail_quote"><p>Old reply</p></div>`,
		StrippedText: "Fresh reply",
	}}}

	hydrateEmailBodies(context.Background(), reader, "workspace-1", "conversation-1", messages)

	if messages[0].EmailVisibleText != "Fresh reply" || messages[0].EmailQuotedText != "Old reply" {
		t.Fatalf("legacy projection = %#v", messages[0])
	}
	if messages[0].EmailHasQuotedContent == nil || !*messages[0].EmailHasQuotedContent {
		t.Fatalf("legacy quote flag = %#v, want true", messages[0].EmailHasQuotedContent)
	}
	if messages[0].EmailProjectionVersion != inboundhtml.CurrentProjectionVersion {
		t.Fatalf("legacy projection version = %d, want current", messages[0].EmailProjectionVersion)
	}
	if messages[0].HTMLBody == "" {
		t.Fatal("legacy rich HTML was discarded")
	}
}

func TestHydrateOutgoingEmailKeepsAuthoredReply(t *testing.T) {
	for _, sender := range []string{"ai", "agent"} {
		t.Run(sender, func(t *testing.T) {
			messages := []model.SupportMessage{{ID: "sent", SenderType: sender, ViaChannel: strPtr("email"), Content: "Let me connect you with a team member."}}
			logs := []model.SupportEmailLog{{Direction: "outbound", MessageIDs: model.DocsStringArray{"sent"}, Status: "delivered", FromEmail: "support@example.com", ToEmail: "customer@example.com", HTMLBody: "<p>Please type your reply above this line</p><p>Reply</p><footer>Powered by Helpin AI</footer>", StrippedText: "Please type your reply above this line\nReply\nPowered by Helpin AI"}}
			hydrateEmailBodiesFromLogs(messages, logs)
			if messages[0].EmailVisibleText != "" || messages[0].HTMLBody != "" || messages[0].StrippedText != "" {
				t.Fatalf("transport wrapper leaked into thread: %+v", messages[0])
			}
			if messages[0].Content != "Let me connect you with a team member." || messages[0].EmailDeliveryStatus != "delivered" || messages[0].EmailFrom != "support@example.com" || messages[0].EmailTo != "customer@example.com" {
				t.Fatalf("authored reply or delivery details lost: %+v", messages[0])
			}
			if logs[0].HTMLBody == "" || logs[0].StrippedText == "" {
				t.Fatal("original email must remain available in email details")
			}
		})
	}
}

func TestHydrateEmailBodiesRepairsSavedOutlookQuotes(t *testing.T) {
	messages := []model.SupportMessage{{ID: "outlook", ViaChannel: strPtr("email")}}
	logs := []model.SupportEmailLog{{
		Direction: "inbound", MessageIDs: model.DocsStringArray{"outlook"},
		HTMLBody:         `<div id="appendonsend" data-helpin-quote="true"></div><p data-helpin-quote="true">New reply</p><hr data-helpin-quote="true"/><div data-helpin-quote="true"><b>From:</b> Support<br/><b>Sent:</b> Tuesday<br/><b>To:</b> Customer<br/><b>Subject:</b> Previous reply</div><p data-helpin-quote="true">Old answer</p>`,
		EmailVisibleText: "New reply", EmailQuotedText: "Old answer", EmailHasQuotedContent: true,
		EmailProjectionVersion: 1,
	}}

	hydrateEmailBodiesFromLogs(messages, logs)

	if !strings.Contains(messages[0].HTMLBody, "<p>New reply</p>") {
		t.Errorf("saved reply still hidden: %s", messages[0].HTMLBody)
	}
	if messages[0].EmailVisibleText != "New reply" || !strings.Contains(messages[0].EmailQuotedText, "Old answer") {
		t.Errorf("incorrect repaired projection: %#v", messages[0])
	}
	if messages[0].EmailProjectionVersion != inboundhtml.CurrentProjectionVersion {
		t.Errorf("projection version = %d, want current", messages[0].EmailProjectionVersion)
	}
	if !strings.Contains(logs[0].HTMLBody, `<p data-helpin-quote="true">New reply</p>`) {
		t.Fatal("loading email must not rewrite stored source")
	}
}

func TestHydrateEmailBodiesRepairsStoredReplyBlocks(t *testing.T) {
	const stored = `<div>New answer</div><div>On 5 May 2026, Team wrote:</div>` +
		`<blockquote><div>Preview</div><p>-- Please type your reply above this line --</p><p>Old reply</p></blockquote>`
	messages := []model.SupportMessage{{ID: "incoming", ViaChannel: strPtr("email")}}
	logs := []model.SupportEmailLog{{
		Direction: "inbound", MessageIDs: model.DocsStringArray{"incoming"},
		HTMLBody: stored, EmailVisibleText: "New answer\nPreview", EmailQuotedText: "Old reply",
		EmailHasQuotedContent: true, EmailProjectionVersion: 2,
	}}
	hydrateEmailBodiesFromLogs(messages, logs)

	got := messages[0]
	if got.EmailVisibleText != "New answer" || got.EmailHasQuotedContent == nil || !*got.EmailHasQuotedContent ||
		!strings.Contains(got.EmailQuotedText, "Preview") || !strings.Contains(got.EmailQuotedText, "Old reply") {
		t.Errorf("incorrectly reprojected reply: %#v", got)
	}
	if got.EmailProjectionVersion != inboundhtml.CurrentProjectionVersion ||
		strings.Count(got.HTMLBody, `data-helpin-quote="true"`) != 2 {
		t.Errorf("missing quote markers: %q", got.HTMLBody)
	}
	if logs[0].HTMLBody != stored || logs[0].EmailProjectionVersion != 2 {
		t.Error("reading an old email changed the stored source")
	}
}

func TestHydrateEmailBodiesKeepsProviderSplitWithUnrecognizedHTML(t *testing.T) {
	messages := []model.SupportMessage{{ID: "incoming", ViaChannel: strPtr("email")}}
	logs := []model.SupportEmailLog{{
		Direction: "inbound", MessageIDs: model.DocsStringArray{"incoming"},
		HTMLBody: `<div>New answer</div><div>Old reply</div>`, StrippedText: "New answer",
		EmailVisibleText: "New answer", EmailQuotedText: "Old reply", EmailHasQuotedContent: true,
		EmailProjectionConfidence: inboundhtml.ProjectionConfidenceHigh, EmailProjectionVersion: 2,
	}}
	hydrateEmailBodiesFromLogs(messages, logs)

	got := messages[0]
	if got.EmailVisibleText != "New answer" || got.EmailQuotedText != "Old reply" ||
		got.EmailHasQuotedContent == nil || !*got.EmailHasQuotedContent ||
		got.EmailProjectionConfidence != inboundhtml.ProjectionConfidenceHigh {
		t.Errorf("lost provider split: %#v", got)
	}
}

func TestHydrateEmailBodiesPreservesForwardedRequest(t *testing.T) {
	messages := []model.SupportMessage{{
		ID: "incoming", ViaChannel: strPtr("email"),
		Metadata: `{"forwarded_by_email":"sender@example.org","original_sender_email":"reader@example.net"}`,
		Content:  "Forwarded message\nFrom: Reader <reader@example.net>\n\nCustomer request",
	}}
	logs := []model.SupportEmailLog{{
		Direction: "inbound", MessageIDs: model.DocsStringArray{"incoming"},
		HTMLBody:         `<div>Please help</div><div>On 5 May 2026, Reader wrote:</div><blockquote>Customer request</blockquote>`,
		EmailVisibleText: "Customer request", EmailProjectionVersion: 2,
	}}
	hydrateEmailBodiesFromLogs(messages, logs)

	got := messages[0]
	if got.EmailVisibleText != "Customer request" || got.EmailQuotedText != "" ||
		got.EmailHasQuotedContent == nil || *got.EmailHasQuotedContent || strings.Contains(got.HTMLBody, inboundhtml.QuotedAttr) {
		t.Errorf("forwarded request hidden or replaced: %#v", got)
	}
}

func TestHydrateEmailBodiesKeepsSavedPlainTextQuoteSplit(t *testing.T) {
	messages := []model.SupportMessage{{ID: "plain", ViaChannel: strPtr("email")}}
	logs := []model.SupportEmailLog{{
		Direction: "inbound", MessageIDs: model.DocsStringArray{"plain"},
		StrippedText: "New reply", EmailVisibleText: "New reply", EmailQuotedText: "Old answer",
		EmailHasQuotedContent: true, EmailProjectionVersion: 1,
	}}

	hydrateEmailBodiesFromLogs(messages, logs)

	if messages[0].EmailVisibleText != "New reply" || messages[0].EmailQuotedText != "Old answer" || messages[0].EmailHasQuotedContent == nil || !*messages[0].EmailHasQuotedContent {
		t.Fatalf("saved plain-text history lost: %#v", messages[0])
	}
}
