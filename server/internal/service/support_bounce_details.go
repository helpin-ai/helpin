package service

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"unicode"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// EmailBounceDetails exposes only the provider's diagnostic fields to the
// conversation reader. The UI continues to use the stable reason code.
type EmailBounceDetails struct {
	Type        string `json:"type,omitempty"`
	Description string `json:"description,omitempty"`
	Details     string `json:"details,omitempty"`
}

// SMTP replies can echo addresses (including Bcc) and signed links.
var bouncePrivateText = regexp.MustCompile(`(?i)https?://[^\s<>]+|[^\s<>]*@[^\s<>]*`)

func bounceText(value string, limit int) string {
	fields := strings.FieldsFunc(value, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	})
	text := bouncePrivateText.ReplaceAllString(strings.Join(fields, " "), "[REDACTED]")
	return truncateEmailFallbackString(stripPII(text), limit)
}

func (s *EmailFallbackService) addBounceDetails(ctx context.Context, c *model.SupportConversation,
	logs []model.SupportEmailLog, events []model.SupportDeliveryEvent, messages map[string]*MessageDeliveryView,
) {
	if s == nil || s.webhookRepo == nil {
		return
	}
	// A single email can contain several support messages.
	visible := make(map[string][]*EmailHistoryItem)
	for _, message := range messages {
		for i := range message.History {
			item := &message.History[i]
			if item.Kind == "bounce" {
				visible[item.ID] = append(visible[item.ID], item)
			}
		}
	}
	if len(visible) == 0 {
		return
	}
	rows, err := s.webhookRepo.ConversationBounces(ctx, c.WorkspaceID, c.ID)
	if err != nil {
		// Missing diagnostics must not disable delivery history or recovery.
		s.logger.WarnContext(ctx, "load bounce details", "workspace_id", c.WorkspaceID,
			"conversation_id", c.ID, "error", err)
		return
	}
	byLog := make(map[string]*model.SupportEmailLog)
	for i := range logs {
		byLog[logs[i].ID] = &logs[i]
	}
	byID := make(map[string]model.SupportDeliveryEvent)
	for _, event := range events {
		if len(visible[event.ID]) > 0 {
			byID[event.ID] = event
		}
	}
	for _, row := range rows {
		log := byLog[derefString(row.EmailLogID)]
		eventID, details := bounceDetailsForReceipt(row, log, byID)
		if details == nil {
			continue
		}
		for _, item := range visible[eventID] {
			item.BounceDetails = details
		}
		delete(byID, eventID)
	}
}

// Match the exact attempt and recipient, even when a resend or a different
// recipient has a more recent failure on the same support message.
func bounceDetailsForReceipt(row model.SupportEmailWebhookEvent, log *model.SupportEmailLog,
	events map[string]model.SupportDeliveryEvent,
) (string, *EmailBounceDetails) {
	if log == nil || log.Direction != "outbound" || derefString(log.PostmarkMessageID) == "" ||
		derefString(row.PostmarkMessageID) != *log.PostmarkMessageID {
		return "", nil
	}
	var p deliveryReceipt
	if json.Unmarshal([]byte(row.RawPayload), &p) != nil {
		return "", nil
	}
	p.MessageID = strings.TrimSpace(p.MessageID)
	if (p.RecordType != "" && p.RecordType != "Bounce") || p.MessageID != *log.PostmarkMessageID ||
		p.MessageStream != derefString(row.MessageStream) {
		return "", nil
	}
	address, ok := p.address(log)
	if !ok || address == "" {
		return "", nil
	}
	expected := p.event(log, address, "bounce")
	event, ok := events[expected.ID]
	if !ok || event.Source != expected.Source || event.LogID != expected.LogID ||
		event.ProviderID != expected.ProviderID || event.Stream != expected.Stream ||
		event.ServerID != expected.ServerID || event.BounceID != expected.BounceID ||
		event.Address != expected.Address || event.Reason != expected.Reason {
		return "", nil
	}
	details := EmailBounceDetails{
		Type:        bounceText(p.Type, 64),
		Description: bounceText(p.Description, 512),
		Details:     bounceText(p.Details, 1024),
	}
	if details == (EmailBounceDetails{}) {
		return "", nil
	}
	return event.ID, &details
}
