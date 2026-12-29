package service

import (
	"context"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// Match the envelope before considering other recipients. Use the same
// lookup at webhook receipt and when a previously queued email is processed.
func (s *EmailFallbackService) inboundEmailRoute(ctx context.Context, p model.PostmarkInboundPayload) (*model.SupportEmailRoute, error) {
	if s.supportInboxService == nil || s.supportInboxService.emailRouteRepo == nil {
		return nil, nil
	}
	key := mailboxHashFromInboundPayload(p)
	// A Cc may carry a valid route or conversation hash of its own.
	if key != "" && strings.TrimSpace(p.OriginalRecipient) != "" && mailboxHashFromRecipient(p.OriginalRecipient) != key {
		for _, address := range normalizedEmailAddressList([]string{p.OriginalRecipient}) {
			route, err := s.supportInboxService.emailRouteRepo.InboundRoute(ctx, "", address)
			if err != nil || (route != nil && route.ArchivedAt != nil) {
				return route, err
			}
		}
	}
	if strings.HasPrefix(key, "route-") {
		return s.supportInboxService.emailRouteRepo.InboundRoute(ctx, key, "")
	}
	if key != "" {
		return nil, nil
	}
	for _, address := range inboundRecipientAddresses(p) {
		route, err := s.supportInboxService.emailRouteRepo.InboundRoute(ctx, "", address)
		if err != nil || route != nil {
			return route, err
		}
	}
	return nil, nil
}

func (s *EmailFallbackService) ignoreArchivedForward(ctx context.Context, route *model.SupportEmailRoute, p model.PostmarkInboundPayload) error {
	return s.supportInboxService.emailRouteRepo.IgnoreForward(ctx, route, inboundStableID("email:"+strings.TrimSpace(p.MessageID)), s.now().UTC())
}

// Only let a referenced thread in this inbox pass through to the normal
// participant checks. A reference to a different inbox cannot reroute mail.
func archivedRouteReply(route *model.SupportEmailRoute, conv *model.SupportConversation) bool {
	return conv != nil && conv.WorkspaceID == route.WorkspaceID && route.MailboxID != nil &&
		conv.MailboxID != nil && *route.MailboxID == *conv.MailboxID
}
