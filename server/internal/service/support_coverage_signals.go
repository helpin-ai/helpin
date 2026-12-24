package service

import (
	"regexp"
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

// The model estimates avoidability. Ground that estimate in the exact public
// reply, including its original time, independently of the observed count.
func (input CoverageConversationAnalysisInput) avoidableReplyAt(id string) *time.Time {
	if id == "" {
		return nil
	}
	var customer, engaged, requestedPerson bool
	for _, m := range input.Messages {
		switch m.SenderType {
		case "customer":
			customer = true
			requestedPerson = requestedPerson || containsCoveragePhrase(strings.ToLower(m.Content),
				"talk to a human", "speak to a human", "real person", "human agent", "talk to someone",
				"speak to someone", "live agent", "human support")
		case "ai":
			if customer && m.AIReplyKind != supportReplyKindGreeting && m.AIReplyKind != "inactivity_follow_up" && m.AIReplyKind != "conversational" {
				engaged = true
			}
		case "user":
			if m.ID != id || !engaged || requestedPerson || m.MessageType == "system" {
				continue
			}
			// A recorded request is independent of the language in which the
			// customer asked. A later request or an older segment cannot veto it.
			if at := input.requestedHumanAt; at != nil && !at.After(m.CreatedAt) &&
				(input.SegmentStartAt == nil || !at.Before(*input.SegmentStartAt)) {
				return nil
			}
			body := strings.Trim(strings.ToLower(strings.ReplaceAll(m.Content, "’", "'")), " .!?\t\n")
			if containsCoveragePhrase(body, "requires manual approval", "one-time exception", "approved a special exception",
				"custom discount", "requires manager approval") {
				return nil
			}
			switch body {
			case "", "thanks", "thank you", "you're welcome", "happy to help", "ok", "okay", "you're all set":
				return nil
			}
			return timePtrIfNonZero(m.CreatedAt.UTC())
		}
	}
	return nil
}

func automatedReportSender(address *string) bool {
	if address == nil {
		return false
	}
	local, _, ok := strings.Cut(strings.ToLower(strings.TrimSpace(*address)), "@")
	return ok && containsCoveragePhrase(local, "dmarc", "postmaster", "mailer-daemon", "noreply", "no-reply", "no_reply")
}

func containsCoveragePhrase(text string, markers ...string) bool {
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
		containsCoveragePhrase(body, "please help", "need help", "need assistance", "please check",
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
		containsCoveragePhrase(body, "dmarc", "aggregate report", "report domain:", "report-id:"))
}

// An automated acknowledgement or routing message doesn't turn a placement
// offer into a support request. Defer mixed threads and ambiguous follow-ups
// to normal analysis, even when the first email looked like a pitch.
func unsolicitedPlacementThread(subject string, input CoverageConversationAnalysisInput) bool {
	// Selling placements can itself be a workspace's business. A linked task,
	// matching product knowledge or a substantive answer warrants review.
	if input.hasLinkedTask {
		return false
	}
	for _, trace := range input.RetrievalTraces {
		if len(trace.Results) > 0 || len(trace.CitedSourceIDs) > 0 {
			return false
		}
	}
	found := false
	for _, m := range input.Messages {
		if m.SenderType == "ai" {
			if m.AIReplyKind == supportReplyKindAnswer || m.AIReplyKind == supportReplyKindClarify {
				return false
			}
			continue
		}
		body := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(m.Content, "’", "'")))
		if m.SenderType != "customer" || hasMailRequest(subject, body) ||
			containsCoveragePhrase(" "+subject+" "+body, "my site", "my website", "my blog", " our site", " our website",
				"your platform", "your tool", "your app", "your service", "your software", "your plan", "my order",
				"invoice", "refund", "payment", "paid for", "subscription", "integration", "support request",
				"as agreed", "our agreement", "as discussed", "previous order", "our contract", "our partnership", "we agreed",
				"sent the draft", "the attached draft", "already published", "our last", "you quoted", "your quote", "accepted offer",
				"your marketplace", "your agency", "your package", "our campaign", "your listing", "my campaign", "client portal", "my dashboard", "wrote:",
				"can't ", "cannot ", "failed", "error", "trouble", "schedule", "how do i", "how can i", "isn't working") {
			return false
		}
		if found {
			switch strings.Trim(body, " .!?\n\t") {
			case "following up", "just following up", "any update", "any updates", "thanks", "thank you":
				continue
			}
		}
		if !isUnsolicitedPitch(body) {
			return false
		}
		found = true
	}
	return found
}

// A domain in a signature is insufficient. Require an explicit proposal for
// placement on the named property and an additional commercial signal.
var coveragePlacementDomain = regexp.MustCompile(`(?i)\b(?:guest post(?:ing)?|guest article|link insertion|backlink|sponsored post|sponsored article)\s+(?:on|at|for)\s+(?:https?://)?(?:[a-z0-9-]+\.)+[a-z]{2,}\b`)

func isUnsolicitedPitch(body string) bool {
	if !containsCoveragePhrase(body,
		"guest post", "guest article", "link insertion", "backlink", "sponsored post", "sponsored article", "link exchange") {
		return false
	}
	// Require both a sales proposal and a reference to the recipient's
	// publication. A question about a publishing feature is still support.
	if coveragePlacementDomain.MatchString(body) &&
		containsCoveragePhrase(body, "your rates", "your price", "your pricing", "best price", "rate card", "your fee", "your charges", "how much do you charge", "dofollow", "do-follow", "paid placement") {
		return true
	}
	return containsCoveragePhrase(body, "your blog", "your website", "your site", "your publication") &&
		containsCoveragePhrase(body, "i'd like to contribute", "i would like to contribute",
			"i'm reaching out to offer", "we offer guest post", "we offer link insertion",
			"paid guest post on your", "buy a backlink on your", "link exchange with your",
			"your rates", "your price", "your pricing", "your charges", "how much do you charge",
			"price for", "rates for", "cost of a", "do you accept paid", "paid placement")
}
