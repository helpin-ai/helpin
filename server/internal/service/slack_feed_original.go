package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/channels/slack"
	"github.com/helpin-ai/helpin/server/internal/model"
)

const feedOriginalExpandedReceipt = "original_message_expanded"

func feedTicketStatus(c *model.SupportConversation, now time.Time) string {
	switch c.Status {
	case model.SupportConversationStatusResolved:
		return "🟢 Resolved"
	case model.SupportConversationStatusSpam:
		return "🔴 Spam"
	}
	if c.SnoozedUntil != nil && c.SnoozedUntil.After(now) {
		return "⚪ Snoozed until " + c.SnoozedUntil.UTC().Format(time.RFC822)
	}
	if c.Status == model.SupportConversationStatusWaitingOnTeam {
		return "🟣 Waiting on team"
	}
	if c.Status == model.SupportConversationStatusWaitingOnCustomer {
		return "🟡 Waiting on customer"
	}
	switch derefString(c.FlowState) {
	case model.SupportConversationFlowStateAIHandling:
		return "🟣 AI handling"
	case "waiting_for_human", "queued_for_human", "after_hours_queue":
		return "🟠 Needs reply"
	default:
		return "🔵 Open"
	}
}

func (f *feedContext) ticketCustomerName() string {
	name := feedOneLine(derefString(f.conv.CustomerName))
	if name != "" && !strings.EqualFold(name, strings.TrimSpace(derefString(f.conv.CustomerEmail))) {
		return name
	}
	if f.contact != nil {
		name = feedOneLine(f.contact.FirstName + " " + derefString(f.contact.LastName))
		if name != "" && !strings.EqualFold(name, strings.TrimSpace(derefString(f.contact.Email))) {
			return name
		}
	}
	return firstNonEmptyString(feedOneLine(derefString(f.conv.CustomerEmail)), "Visitor")
}

func feedBold(text string) map[string]any {
	return map[string]any{"type": "text", "text": text, "style": map[string]bool{"bold": true}}
}

func (f *feedContext) ticketHeader(now time.Time, owner string) (string, map[string]any) {
	status := feedTicketStatus(f.conv, now)
	number := fmt.Sprintf("#%d", f.conv.DisplayID)
	inbox := firstNonEmptyString(feedOneLine(derefString(f.conv.MailboxName)), "Shared Inbox")
	routing := " · " + truncate(inbox, 80) + " · " + truncate(firstNonEmptyString(owner, "Unassigned"), 80)
	elements := []any{
		feedBold(status),
		map[string]string{"type": "text", "text": " · "},
		map[string]any{"type": "link", "url": f.conversationURL, "text": number, "style": map[string]bool{"bold": true}},
		map[string]string{"type": "text", "text": routing},
	}
	title := status + " · " + number + routing
	var priority string
	switch f.conv.Priority {
	case "urgent":
		priority = "🔴 Urgent"
	case "high":
		priority = "🟠 High"
	}
	if priority != "" {
		title += " · " + priority
		elements = append(elements, map[string]string{"type": "text", "text": " · "}, feedBold(priority))
	}
	return title, feedRichText("rich_text_section", elements...)
}

func (s *SlackService) ticketDetails(ctx context.Context, f *feedContext) (string, map[string]any, error) {
	customer := truncate(f.ticketCustomerName(), 80)
	person := map[string]string{"type": "text", "text": customer}
	crmURL := s.appURL + "/w/" + f.thread.WorkspaceSlug + "/crm/"
	if f.contact != nil && f.contact.ID != "" {
		person["type"], person["url"] = "link", crmURL+"contacts/"+f.contact.ID
	}
	elements := []any{feedBold("From: "), person}
	details := "From: " + customer
	if id := derefString(f.conv.CRMCompanyID); id != "" {
		name, err := s.repo.FeedCompanyName(ctx, f.conv.WorkspaceID, id)
		if err != nil {
			return "", nil, err
		}
		if company := truncate(feedOneLine(name), 80); company != "" {
			details += " · " + company
			elements = append(elements, map[string]string{"type": "text", "text": " · "},
				map[string]string{"type": "link", "url": crmURL + "companies/" + id, "text": company})
		}
	}
	if subject := truncate(feedOneLine(f.conv.Subject), 80); subject != "" {
		details += "\nSubject: " + subject
		elements = append(elements, feedBold("\nSubject: "), map[string]string{"type": "text", "text": subject})
	}
	return details, feedRichText("rich_text_section", elements...), nil
}

func collapsedFeedOriginal(body string) string {
	lines := strings.SplitN(body, "\n", 4)
	preview := body
	if len(lines) > 3 {
		preview = strings.TrimSpace(strings.Join(lines[:3], "\n")) + "…"
	}
	return truncate(preview, 280)
}

func feedOriginalBlocks(body, threadID, messageURL string, expanded bool) []any {
	body = strings.TrimSpace(body)
	if body == "" {
		return nil
	}
	preview := collapsedFeedOriginal(body)
	visible := preview
	if expanded {
		visible = truncate(body, 12000)
	}
	var blocks []any
	runes := []rune(visible)
	for len(runes) > 0 {
		end := min(2800, len(runes))
		blocks = append(blocks, feedRichText("rich_text_quote", map[string]string{"type": "text", "text": string(runes[:end])}))
		runes = runes[end:]
	}
	if preview != body {
		action, label := "feed_expand_original", "See more"
		if expanded {
			action, label = "feed_collapse_original", "See less"
		}
		buttons := []any{feedButton(action, label, threadID)}
		if expanded && visible != body {
			buttons = append(buttons, feedOpenButton(threadID, messageURL))
		}
		blocks = append(blocks, slackButtons(buttons...))
	}
	return blocks
}

func (s *SlackService) feedOriginalMessage(ctx context.Context, f *feedContext) ([]any, string, error) {
	message, attachment, err := s.repo.FeedPreview(ctx, f.conv.WorkspaceID, f.conv.ID)
	if err != nil || message == nil || message.StopsAutomation() {
		return nil, "", err
	}
	f.originalMessageID = message.ID
	body, rich, _, err := s.feedContent(ctx, f, message)
	if err != nil {
		return nil, "", err
	}
	if rich {
		body = supportTranscriptPlainText(renderSupportTranscriptMessageHTML(body))
	}
	if strings.TrimSpace(body) == "" && attachment != "" {
		body = "📎 Attachment: " + attachment
	}
	expanded, err := s.repo.FeedReceipt(ctx, f.thread.ID, feedOriginalExpandedReceipt)
	if err != nil {
		return nil, "", err
	}
	return feedOriginalBlocks(body, f.thread.ID, f.conversationURL+"#message-"+message.ID, expanded == "expanded"), collapsedFeedOriginal(strings.TrimSpace(body)), nil
}

func isFeedOriginalToggle(kind string) bool {
	return kind == "feed_expand_original" || kind == "feed_collapse_original"
}

func (s *SlackService) feedOriginalAction(ctx context.Context, v SlackAction) (any, error) {
	if len(v.Actions) != 1 || !isFeedOriginalToggle(v.Actions[0].ID) || !isUUIDString(v.Actions[0].Value) || v.User.ID == "" || v.Trigger == "" {
		return nil, ErrChannelInvalid
	}
	a, err := s.channels.accounts.FindLive(ctx, "slack", v.Team.ID)
	if err != nil || a == nil {
		return map[string]any{}, err
	}
	t, err := s.repo.FeedThread(ctx, a.ID, v.Actions[0].Value)
	if err != nil || t == nil {
		return map[string]any{}, err
	}
	channel, err := s.repo.CurrentChannelID(ctx, a.ID, t.ChannelID)
	if err != nil {
		return nil, err
	}
	if t.RootTS == "" || v.Message.TS != t.RootTS || v.Channel.ID != channel {
		return map[string]any{}, nil
	}
	p := feedActionJob{Kind: v.Actions[0].ID, User: v.User.ID, Message: v.Message.TS, Destination: channel, Draft: feedDraft{Thread: t.ID}}
	data, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	err = s.channels.jobs.Create(ctx, &model.SupportInboundJob{
		ID: inboundStableID("slack-feed-action:" + a.ID + ":" + v.Trigger), Kind: SlackFeedActionJob,
		WorkspaceID: &a.WorkspaceID, ChannelAccountID: &a.ID, ConversationID: &t.ConversationID,
		Payload: string(data), Status: "pending", AvailableAt: s.channels.now(),
	})
	return map[string]any{}, err
}

func (s *SlackService) processFeedOriginalToggle(ctx context.Context, a *model.SupportChannelAccount, p *feedActionJob) error {
	return s.repo.WithFeedLock(ctx, p.Draft.Thread, func() error {
		t, err := s.repo.FeedThread(ctx, a.ID, p.Draft.Thread)
		if err != nil || t == nil {
			return err
		}
		f, err := s.loadFeed(ctx, a, t)
		if err != nil || f == nil {
			return err
		}
		if f.channel != p.Destination || t.RootTS != p.Message {
			return nil
		}
		actor, err := s.linkedActor(ctx, a, p.User)
		if err != nil {
			return err
		}
		m := slack.Message{Channel: f.channel, User: p.User, TS: t.RootTS, ThreadTS: t.RootTS}
		if actor == nil {
			return s.promptLink(ctx, a, f.token, m)
		}
		allowed, err := s.authz.CanAccessModule(ctx, actor, model.ModuleSupport)
		if err != nil {
			return err
		}
		if !allowed || !s.authz.Can(actor, authorization.PermSupportRead) {
			return s.private(ctx, f.token, m, "You need access to this ticket to view its original message.")
		}
		conversation, err := s.channels.inbox.loadConversationAccessible(authorization.WithActor(ctx, actor), a.WorkspaceID, t.ConversationID)
		if err != nil || conversation == nil {
			return s.private(ctx, f.token, m, "You no longer have access to this ticket.")
		}
		state := "collapsed"
		if p.Kind == "feed_expand_original" {
			state = "expanded"
		}
		if err := s.repo.SaveFeedReceipt(ctx, t.ID, feedOriginalExpandedReceipt, state); err != nil {
			return err
		}
		return s.refreshFeedCard(ctx, f)
	})
}
