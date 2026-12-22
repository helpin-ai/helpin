package service

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

type EmailDeliveryFilter struct {
	Tab    string `json:"tab"`
	Source string `json:"source"`
	Period string `json:"period"`
	Search string `json:"search"`
	Offset int    `json:"offset"`
}

// Only the identity of the visible event and its owning thread leave the server.
// A version identifies the exact block that a reviewer selected.
type EmailDeliveryRow struct {
	Source         string     `json:"source"`
	Address        string     `json:"address"`
	Reason         string     `json:"reason"`
	At             *time.Time `json:"at,omitempty"`
	Version        string     `json:"version,omitempty"`
	ConversationID string     `json:"conversation_id,omitempty"`
	Subject        string     `json:"subject,omitempty"`
}

type WorkspaceEmailDeliveryView struct {
	Support bool               `json:"support"`
	CRM     bool               `json:"crm"`
	Health  *EmailHealthView   `json:"health,omitempty"`
	Active  int                `json:"active"`
	Recent  int                `json:"recent"`
	Total   int                `json:"total"`
	Offset  int                `json:"offset"`
	Rows    []EmailDeliveryRow `json:"rows"`
}

const deliveryPageSize = 50

// WorkspaceEmailDelivery combines independently authorized sources. A CRM
// sequence opt-out never grants access to the Support mailbox or recovery API.
func (s *SupportInboxService) WorkspaceEmailDelivery(ctx context.Context, ws string, f EmailDeliveryFilter) (*WorkspaceEmailDeliveryView, error) {
	actor := supportActorFromContext(ctx, ws)
	if actor == nil || actor.WorkspaceMemberID == "" || s.authzService == nil || authorization.GetSupportAgentScope(ctx) != nil {
		return nil, ErrDeliveryUnavailable
	}
	modules, err := s.authzService.AccessibleModules(ctx, actor)
	if err != nil {
		return nil, err
	}
	v := &WorkspaceEmailDeliveryView{
		Support: slices.Contains(modules, model.ModuleSupport) && s.authzService.Can(actor, authorization.PermSupportAdmin) && s.authzService.Can(actor, authorization.PermSupportRead),
		CRM:     slices.Contains(modules, model.ModuleCRM) && s.authzService.Can(actor, authorization.PermCRMAdmin) && s.authzService.Can(actor, authorization.PermCRMRead),
	}
	if (!v.Support && !v.CRM) || (!v.Support && (f.Tab == "recent" || f.Source == "support")) || (!v.CRM && f.Source == "crm") {
		return nil, ErrDeliveryUnavailable
	}
	var blocks, bounces []EmailDeliveryRow
	if v.Support {
		now := time.Now().UTC()
		v.Health, err = s.emailHealthSummary(ctx, ws, true, true, now)
		if err != nil {
			return nil, err
		}
		window := 7 * 24 * time.Hour
		if f.Period == "day" {
			window = 24 * time.Hour
		}
		blocks, bounces, err = s.supportDeliveryRows(ctx, actor, now.Add(-window), f.Source != "crm")
		if err != nil {
			return nil, err
		}
	}
	if v.CRM && f.Source != "support" {
		opts, err := repository.NewCRMOutreachRepository(s.conversationRepo.DB()).SequenceOptOuts(ctx, ws)
		if err != nil {
			return nil, err
		}
		for _, opt := range opts {
			address := strings.TrimSpace(opt.Email)
			if address == "" || sampleEmailAddress(address) {
				continue
			}
			blocks = append(blocks, EmailDeliveryRow{Source: "crm", Address: address, Reason: "unsubscribed", At: &opt.CreatedAt})
		}
	}
	v.Active, v.Recent = len(blocks), len(bounces)
	rows := blocks
	if f.Tab == "recent" {
		rows = bounces
	}
	if search := strings.ToLower(strings.TrimSpace(f.Search)); search != "" {
		rows = slices.DeleteFunc(rows, func(row EmailDeliveryRow) bool {
			return !strings.Contains(strings.ToLower(row.Address), search) && !strings.Contains(deliverySearchReason(row.Reason), search)
		})
	}
	slices.SortFunc(rows, func(a, b EmailDeliveryRow) int {
		if a.At == nil && b.At != nil {
			return 1
		}
		if b.At == nil && a.At != nil {
			return -1
		}
		if a.At != nil && !a.At.Equal(*b.At) {
			return b.At.Compare(*a.At)
		}
		return cmp.Or(cmp.Compare(a.Address, b.Address), cmp.Compare(a.Source, b.Source), cmp.Compare(a.Version, b.Version))
	})
	v.Total = len(rows)
	v.Offset = min(max(f.Offset, 0), max(0, (v.Total-1)/deliveryPageSize)*deliveryPageSize)
	v.Rows = append([]EmailDeliveryRow{}, rows[v.Offset:min(v.Offset+deliveryPageSize, v.Total)]...)
	return v, nil
}

func deliverySearchReason(reason string) string {
	switch reason {
	case "soft_bounce":
		return "temporary failure soft bounce"
	case "inactive":
		return "blocked by postmark inactive"
	case "manual":
		return "manually blocked"
	case "complaint":
		return "spam complaint"
	case "legacy":
		return "reason unavailable"
	default:
		return strings.ReplaceAll(reason, "_", " ")
	}
}

func visibleDeliveryAddress(row repository.DeliveryEvidence) bool {
	if row.Address == "" || sampleEmailAddress(row.Address) {
		return false
	}
	same := func(a string) bool { return strings.EqualFold(strings.TrimSpace(a), row.Address) }
	if row.Kind == "inactive" {
		return same(row.CustomerEmail)
	}
	return !slices.ContainsFunc(row.BCCEmails, same) && (same(row.ToEmail) || slices.ContainsFunc(row.CCEmails, same))
}

// Use the send path's policy, including precedence, overrides and legacy
// invalid flags. Only disclose a winning event when that exact evidence is
// visible. A stale public bounce must not expose a newer private complaint.
func (s *SupportInboxService) supportDeliveryRows(ctx context.Context, actor *authorization.Actor, since time.Time, active bool) ([]EmailDeliveryRow, []EmailDeliveryRow, error) {
	ws := actor.WorkspaceID
	events, err := s.conversationRepo.SettingsDeliveryEvents(ctx, ws, actor.WorkspaceMemberID, actor.Role, since, active)
	if err != nil {
		return nil, nil, err
	}
	var bounces, blocks []EmailDeliveryRow
	evidence := map[string]EmailDeliveryRow{}
	addresses := map[string]bool{}
	for _, event := range events {
		if !visibleDeliveryAddress(event) {
			continue
		}
		row := EmailDeliveryRow{Source: "support", Address: event.Address, Reason: event.Reason, At: &event.OccurredAt, ConversationID: event.ConversationID, Subject: event.Subject, Version: event.ID}
		if event.Kind == "bounce" && event.OccurredAt.After(since) && (event.Reason == "hard_bounce" || event.Reason == "soft_bounce") {
			bounces = append(bounces, row)
		}
		if active && event.Reason != "soft_bounce" {
			evidence[event.ID] = row
			addresses[event.Address] = true
		}
	}
	if !active {
		return nil, bounces, nil
	}
	legacy, err := s.conversationRepo.LegacyDeliveryRecipients(ctx, ws, actor.WorkspaceMemberID, actor.Role)
	if err != nil {
		return nil, nil, err
	}
	primary := map[string]repository.DeliveryEvidence{}
	for _, c := range legacy {
		if c.Address != "" && !sampleEmailAddress(c.Address) && primary[c.Address].ConversationID == "" {
			primary[c.Address] = c
			addresses[c.Address] = true
		}
	}
	keys := make([]string, 0, len(addresses))
	for address := range addresses {
		keys = append(keys, address)
	}
	for batch := range slices.Chunk(keys, 400) {
		states, err := deliveryPolicy(s.conversationRepo.DB().WithContext(ctx), ws, batch)
		if err != nil {
			return nil, nil, err
		}
		for _, st := range states {
			if !st.Blocked || st.Reason == sampleAddressReason {
				continue
			}
			if row, ok := evidence[st.Version]; ok && row.Address == st.Address {
				blocks = append(blocks, row)
			} else if c, ok := primary[st.Address]; ok && st.legacyBlock {
				blocks = append(blocks, EmailDeliveryRow{Source: "support", Address: st.Address, Reason: st.Reason, At: st.At, ConversationID: c.ConversationID, Subject: c.Subject, Version: st.Version})
			}
		}
	}
	return blocks, bounces, nil
}
