package model

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// SupportScreeningDecision records the inbound automation policy on its source message.
// No customer identifiers, message text, prompts or model explanations belong here.
type SupportScreeningDecision struct {
	Action  string `json:"action"`
	Reason  string `json:"reason"`
	Version int    `json:"version"`
	Bucket  string `json:"bucket,omitempty"`
	// Verification is a suggestion for the teammate. It never proves identity.
	Verification string     `json:"verification,omitempty"`
	Resolution   string     `json:"resolution,omitempty"`
	ReviewedAt   *time.Time `json:"reviewed_at,omitempty"`
	ReviewedBy   string     `json:"reviewed_by,omitempty"`
}

// Inbound screening decisions affect automation, independently of recipient eligibility.
const (
	ScreeningAllow    = "allow"
	ScreeningReview   = "review"
	ScreeningSuppress = "suppress"
)

// ScreeningDecision preserves compatibility for messages created before screening.
// A malformed decision must never be treated as permission to run automation.
func (m *SupportMessage) ScreeningDecision() SupportScreeningDecision {
	if m == nil || !strings.Contains(m.Metadata, `"support_screening"`) {
		return SupportScreeningDecision{}
	}
	var data struct {
		Decision SupportScreeningDecision `json:"support_screening"`
	}
	err := json.Unmarshal([]byte(m.Metadata), &data)
	d := data.Decision
	if err != nil || d.Version != 1 || d.Reason == "" || (d.Action != ScreeningAllow && d.Action != ScreeningReview && d.Action != ScreeningSuppress) {
		return SupportScreeningDecision{Version: 1, Action: ScreeningReview, Reason: "invalid_decision"}
	}
	return d
}

// StopsAutomation distinguishes held input from ordinary historical messages.
// The one fixed widget response is also excluded from agent and delivery work.
func (m *SupportMessage) StopsAutomation() bool {
	if m == nil {
		return false
	}
	d := m.ScreeningDecision()
	return d.Action == ScreeningReview || d.Action == ScreeningSuppress
}

// SetScreeningDecision merges a server decision without coercing unrelated metadata.
func (m *SupportMessage) SetScreeningDecision(decision SupportScreeningDecision) error {
	var fields map[string]json.RawMessage
	if m.Metadata != "" {
		if err := json.Unmarshal([]byte(m.Metadata), &fields); err != nil {
			return fmt.Errorf("decode inbound metadata: %w", err)
		}
	}
	if fields == nil {
		fields = make(map[string]json.RawMessage)
	}
	value, err := json.Marshal(decision)
	if err != nil {
		return fmt.Errorf("encode support screening: %w", err)
	}
	fields["support_screening"] = value
	if decision.Action != ScreeningAllow {
		if _, ok := fields["email_ai_request"]; ok {
			fields["email_ai_request"] = json.RawMessage("false")
		}
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		return fmt.Errorf("save inbound metadata: %w", err)
	}
	m.Metadata = string(raw)
	return nil
}

// WithoutScreenedMessages omits quarantined input from automated consumers of history.
// The inbox keeps the full history for people reviewing the conversation.
func WithoutScreenedMessages(messages []SupportMessage) []SupportMessage {
	for i := range messages {
		if !messages[i].StopsAutomation() {
			continue
		}
		out := append([]SupportMessage(nil), messages[:i]...)
		for j := i + 1; j < len(messages); j++ {
			if !messages[j].StopsAutomation() {
				out = append(out, messages[j])
			}
		}
		return out
	}
	return messages
}
