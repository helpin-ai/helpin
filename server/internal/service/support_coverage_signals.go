package service

import (
	"strings"
	"time"
)

// Only count an observed public exchange in order. A human opening the
// conversation or a thread-level AI turn count is not evidence of a takeover.
func lastHumanReplyAfterAI(messages []CoverageConversationMessage) *time.Time {
	var customer, answered bool
	var latest time.Time
	for _, m := range messages {
		switch m.SenderType {
		case "customer":
			customer = true
		case "ai":
			answered = customer
		case "user":
			if answered && m.CreatedAt.After(latest) {
				latest = m.CreatedAt.UTC()
			}
		}
	}
	return timePtrIfNonZero(latest)
}

func automatedReportSender(address *string) bool {
	if address == nil {
		return false
	}
	local, _, ok := strings.Cut(strings.ToLower(strings.TrimSpace(*address)), "@")
	return ok && containsMailMarker(local, "dmarc", "postmaster", "mailer-daemon", "noreply", "no-reply", "no_reply")
}

func containsMailMarker(text string, markers ...string) bool {
	for _, marker := range markers {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

// A human request can include a report, a newsletter or a vendor pitch.
// In ambiguous cases keep the message for normal analysis.
func hasMailRequest(subject, body string) bool {
	return strings.HasPrefix(subject, "re:") || strings.HasPrefix(subject, "fw:") ||
		strings.HasPrefix(subject, "fwd:") ||
		containsMailMarker(body, "please help", "need help", "need assistance", "please check",
			"can you help", "could you help", "please explain", "my account", "my subscription",
			"i need", "we need", "i can't", "i cannot", "not working", "forwarded message")
}

func isMachineReport(sender bool, subject, body string) bool {
	if !sender || strings.ContainsAny(subject+body, "?？") {
		return false
	}
	// The standardized subject carries three independent fields. Some
	// reporting services send only a compressed attachment and no text.
	standard := strings.HasPrefix(subject, "report domain:") &&
		strings.Contains(subject, "submitter:") && strings.Contains(subject, "report-id:")
	aggregate := strings.HasPrefix(subject, "dmarc aggregate report") ||
		strings.HasPrefix(subject, "aggregate dmarc report")
	return (standard || aggregate) && (body == "" ||
		containsMailMarker(body, "dmarc", "aggregate report", "report domain:", "report-id:"))
}

func isUnsolicitedPitch(body string) bool {
	if !containsMailMarker(body,
		"guest post", "link insertion", "backlink", "sponsored post", "link exchange") {
		return false
	}
	// Require both a sales proposal and a reference to the recipient's
	// publication. A question about a publishing feature is still support.
	return containsMailMarker(body, "your blog", "your website", "your site", "your publication") &&
		containsMailMarker(body, "i'd like to contribute", "i would like to contribute",
			"i'm reaching out to offer", "we offer guest post", "we offer link insertion",
			"paid guest post on your", "buy a backlink on your", "link exchange with your")
}
