package commandtools

import (
	"slices"

	"github.com/helpin-ai/helpin/server/internal/model"
)

var supportQueueFilters = []string{
	model.SupportConversationListFilterInbox,
	model.SupportConversationListFilterWaiting,
	model.SupportConversationListFilterSnoozed,
}

// ValidSupportQueueFilter accepts the optional queue shared by agent and MCP lists.
func ValidSupportQueueFilter(filter string) bool {
	return filter == "" || slices.Contains(supportQueueFilters, filter)
}

// SupportQueueFilterSchema distinguishes a queue from a mailbox or a single status.
func SupportQueueFilterSchema() map[string]any {
	return map[string]any{
		"type": "string", "enum": slices.Clone(supportQueueFilters),
		"description": "Use inbox for open conversations in the human queue, waiting for both waiting reasons, or snoozed for conversations hidden until they wake. Omit for all accessible unsnoozed conversations. Combine with inbox_id to select a mailbox.",
	}
}

// SupportStatusFilterSchema keeps legacy status aliases available to existing callers.
func SupportStatusFilterSchema() map[string]any {
	return map[string]any{
		"type":        "string",
		"description": "Match one status within the selected queue. Use open, waiting_on_customer, waiting_on_team, resolved or spam. The legacy status waiting means waiting_on_customer. Use filter=waiting for both reasons.",
	}
}
