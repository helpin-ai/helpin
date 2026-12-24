package model

// SupportSystemEventType enumerates the distinct kinds of system messages we
// persist on a support conversation. Every system message (rows with
// message_type='system') must carry one of these values so renderers can
// branch on intent instead of keyword-matching prose.
//
// Internal events must set is_internal. WidgetVisible additionally allowlists
// public event types so missing flags cannot expose staff routing activity.
type SupportSystemEventType = string

const (
	// SystemEventVerificationRequested records an internal request to verify an email.
	SystemEventVerificationRequested SupportSystemEventType = "email_verification_requested"
	// SystemEventEmailVerified marks proof of mailbox access for this chat.
	SystemEventEmailVerified SupportSystemEventType = "email_verified"
	// SystemEventVerificationSkipped records the visitor's choice to keep chatting.
	SystemEventVerificationSkipped SupportSystemEventType = "email_verification_skipped"
	// SystemEventVisitorEmailRequested marks a chat waiting for required contact details.
	SystemEventVisitorEmailRequested SupportSystemEventType = "visitor_email_requested"
	// SystemEventVisitorEmailProvided marks successful visitor email capture.
	SystemEventVisitorEmailProvided SupportSystemEventType = "visitor_email_provided"
	// Internal teammate actions; never delivered to customers.
	SystemEventAIPaused   SupportSystemEventType = "ai_paused"
	SystemEventAIReturned SupportSystemEventType = "ai_returned"
	// SystemEventTeammateJoined — first non-internal reply by a given
	// teammate on the conversation. Renders a widget-visible
	// "{name} joined the conversation" pill.
	SystemEventTeammateJoined SupportSystemEventType = "teammate_joined"

	// SystemEventAssigned — one user assigns the conversation to another
	// user. Admin-only (is_internal=true).
	SystemEventAssigned SupportSystemEventType = "assigned"

	// SystemEventUnassigned — conversation moved back to unassigned.
	// Admin-only.
	SystemEventUnassigned SupportSystemEventType = "unassigned"

	// SystemEventTook — user self-assigns the conversation. Admin-only.
	SystemEventTook SupportSystemEventType = "took"

	// SystemEventAgentAssigned — an AI agent is assigned to the
	// conversation. Admin-only.
	SystemEventAgentAssigned SupportSystemEventType = "agent_assigned"

	// SystemEventMailboxMoved — manual move of the conversation to a
	// different mailbox.
	SystemEventMailboxMoved SupportSystemEventType = "mailbox_moved"

	// SystemEventTriageRouted — AI triage auto-routed the conversation to
	// a mailbox.
	SystemEventTriageRouted SupportSystemEventType = "triage_routed"

	// SystemEventTriageDismissed — teammate dismissed a triage routing
	// suggestion.
	SystemEventTriageDismissed SupportSystemEventType = "triage_dismissed"

	// SystemEventAIEscalated — AI decided to escalate to a human teammate
	// (low confidence, stuck, action unavailable, etc.). Internal-only;
	// the customer-facing escalation reply is sent as a separate public
	// AI reply.
	SystemEventAIEscalated      SupportSystemEventType = "ai_escalated"
	SystemEventDelayedTeamReply SupportSystemEventType = "delayed_team_reply"

	// SystemEventCustomerRequestedHuman — customer explicitly asked to
	// talk to a human (e.g. "I want to talk to a person"). Internal-only
	// counterpart to SystemEventAIEscalated.
	SystemEventCustomerRequestedHuman SupportSystemEventType = "customer_requested_human"

	// SystemEventResolved — conversation marked resolved.
	SystemEventResolved SupportSystemEventType = "resolved"

	// SystemEventReopened — conversation reopened from resolved.
	SystemEventReopened SupportSystemEventType = "reopened"

	// SystemEventClosed — conversation closed (e.g., spam).
	SystemEventClosed          SupportSystemEventType = "closed"
	SystemEventStatusChanged   SupportSystemEventType = "status_changed"
	SystemEventDeliveryRetried SupportSystemEventType = "delivery_retried"

	// SystemEventEmailRecipientsUpdated — primary email recipient or copied
	// recipients changed. Admin-only.
	SystemEventEmailRecipientsUpdated SupportSystemEventType = "email_recipients_updated"

	// SystemEventTagAdded — user tag added to the conversation. Admin-only.
	SystemEventTagAdded SupportSystemEventType = "tag_added"

	// SystemEventTagRemoved — user tag removed from the conversation.
	// Admin-only.
	SystemEventTagRemoved SupportSystemEventType = "tag_removed"

	// SystemEventTaskCreated — PM task created from the conversation.
	// Admin-only.
	SystemEventTaskCreated SupportSystemEventType = "task_created"

	// SystemEventCSATRated — the customer rated the resolved conversation.
	// Admin-only; metadata carries the rating and optional comment.
	SystemEventCSATRated SupportSystemEventType = "csat_rated"

	// SystemEventPriorityChanged — a teammate or Helpin AI changed the priority.
	// Admin-only.
	SystemEventPriorityChanged SupportSystemEventType = "priority_changed"

	// Waiting changes are visible only to teammates.
	SystemEventWaitingMarked  SupportSystemEventType = "waiting_marked"
	SystemEventWaitingStopped SupportSystemEventType = "waiting_stopped"

	// SystemEventSnoozed / SystemEventUnsnoozed — a teammate snoozed the
	// conversation, or the snooze ended. Admin-only.
	SystemEventSnoozed   SupportSystemEventType = "snoozed"
	SystemEventUnsnoozed SupportSystemEventType = "unsnoozed"

	// SystemEventSLABreached — an SLA target was missed. Admin-only.
	SystemEventSLABreached SupportSystemEventType = "sla_breached"

	// SystemEventTaskLinked — existing PM task linked to the conversation.
	// Admin-only.
	SystemEventTaskLinked SupportSystemEventType = "task_linked"

	// SystemEventTaskUnlinked — PM task unlinked from the conversation.
	// Admin-only.
	SystemEventTaskUnlinked SupportSystemEventType = "task_unlinked"

	// SystemEventRequestTypeChanged — a teammate set, changed or cleared the
	// request type. Admin-only.
	SystemEventRequestTypeChanged SupportSystemEventType = "request_type_changed"

	// SystemEventFieldChanged — a teammate set or cleared a conversation
	// field. Admin-only; metadata carries the key and value.
	SystemEventFieldChanged SupportSystemEventType = "field_changed"
)

// allSupportSystemEventTypes is the authoritative set of valid event types.
// Kept private so callers go through IsValidSupportSystemEventType.
var allSupportSystemEventTypes = map[SupportSystemEventType]struct{}{
	SystemEventVerificationRequested:  {},
	SystemEventEmailVerified:          {},
	SystemEventVerificationSkipped:    {},
	SystemEventVisitorEmailRequested:  {},
	SystemEventVisitorEmailProvided:   {},
	SystemEventAIPaused:               {},
	SystemEventAIReturned:             {},
	SystemEventTeammateJoined:         {},
	SystemEventAssigned:               {},
	SystemEventUnassigned:             {},
	SystemEventTook:                   {},
	SystemEventAgentAssigned:          {},
	SystemEventMailboxMoved:           {},
	SystemEventTriageRouted:           {},
	SystemEventTriageDismissed:        {},
	SystemEventAIEscalated:            {},
	SystemEventDelayedTeamReply:       {},
	SystemEventCustomerRequestedHuman: {},
	SystemEventResolved:               {},
	SystemEventReopened:               {},
	SystemEventClosed:                 {},
	SystemEventStatusChanged:          {},
	SystemEventDeliveryRetried:        {},
	SystemEventEmailRecipientsUpdated: {},
	SystemEventTagAdded:               {},
	SystemEventTagRemoved:             {},
	SystemEventTaskCreated:            {},
	SystemEventCSATRated:              {},
	SystemEventPriorityChanged:        {},
	SystemEventWaitingMarked:          {},
	SystemEventWaitingStopped:         {},
	SystemEventSnoozed:                {},
	SystemEventUnsnoozed:              {},
	SystemEventSLABreached:            {},
	SystemEventTaskLinked:             {},
	SystemEventTaskUnlinked:           {},
	SystemEventRequestTypeChanged:     {},
	SystemEventFieldChanged:           {},
}

// IsValidSupportSystemEventType reports whether s is a recognized event type.
func IsValidSupportSystemEventType(s string) bool {
	_, ok := allSupportSystemEventTypes[s]
	return ok
}

// SupportSystemEventTypeStrPtr returns a pointer to the given constant for
// convenient assignment to the *string field on SupportMessage.
func SupportSystemEventTypeStrPtr(v SupportSystemEventType) *string {
	s := string(v)
	return &s
}
