package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/channels/slack"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/tiptap"
)

// SlackPMDeliveryJob delivers explicitly shared task changes and discussion replies.
const SlackPMDeliveryJob = "slack_pm_delivery"

func (s *SlackService) ingestComment(ctx context.Context, a *model.SupportChannelAccount, token string, m slack.Message) error {
	if m.ThreadTS == "" || m.Text == "" || m.IsTaskReply() {
		return nil
	}
	d, err := s.repo.Discussion(ctx, a.ID, m.Channel, m.Root())
	if err != nil || d.CommentID == "" || (d.SyncMode != model.SlackImport && d.SyncMode != model.SlackTwoWay) {
		return err
	}
	posted, err := s.repo.TaskReplyReceipts(ctx, a.ID, m.Channel, []string{m.TS})
	if err != nil || posted[m.TS] {
		return err
	}
	actor, err := s.linkedActor(ctx, a, m.User)
	if err != nil {
		return err
	}
	if actor == nil {
		// Ordinary replies from unlinked people stay in Slack without a bot prompt.
		return nil
	}
	ok, err := s.authz.CanAccessModule(ctx, actor, model.ModulePM)
	if err != nil {
		return err
	}
	if !ok || !s.authz.Can(actor, authorization.PermPMEdit) {
		return nil
	}
	ctx = authorization.WithActor(ctx, actor)
	task, err := s.tasks.GetByID(ctx, d.TaskID)
	if err != nil || task == nil || task.Task.WorkspaceID != a.WorkspaceID {
		return nil
	}
	ok, err = s.taskChannelAvailable(ctx, token, m.Destination())
	if err != nil || !ok {
		return err
	}
	ctx = model.WithSlackSource(ctx, s.sourceURL(ctx, token, m.Destination(), m.TS))
	key := a.ID + ":" + m.Channel + ":" + m.TS
	_, err = s.comments.Create(ctx, model.CreateCommentRequest{EntityType: "task", EntityID: d.TaskID, ParentID: &d.CommentID, Body: m.Text, SlackSourceKey: &key}, actor.UserID, a.WorkspaceID)
	if err != nil && isUniqueConstraintViolation(err) {
		return nil
	}
	return err
}

func (s *SlackService) audienceCanRead(ctx context.Context, a *model.SupportChannelAccount, token, channel string, task *model.TaskDetail) (bool, error) {
	return s.channelAudience(ctx, a, token, channel, s.canReadTask(ctx, task))
}

func (s *SlackService) canReadTask(ctx context.Context, task *model.TaskDetail) func(*authorization.Actor) (bool, error) {
	return func(actor *authorization.Actor) (bool, error) {
		ok, err := s.authz.CanAccessModule(ctx, actor, model.ModulePM)
		return ok && s.authz.Can(actor, authorization.PermPMRead) && canAccessTeam(authorization.WithActor(ctx, actor), task.Task.TeamID), err
	}
}

// Public channel history is readable by people outside the current membership list.
func (s *SlackService) channelAudience(ctx context.Context, a *model.SupportChannelAccount, token, channel string, canRead func(*authorization.Actor) (bool, error)) (bool, error) {
	var info struct {
		Channel struct {
			IsShared bool `json:"is_ext_shared"`
			Private  bool `json:"is_private"`
			Pending  bool `json:"is_pending_ext_shared"`
			Member   bool `json:"is_member"`
		}
	}
	if err := s.api.Get(ctx, token, "conversations.info", url.Values{"channel": {channel}}, &info); err != nil {
		return false, err
	}
	if info.Channel.IsShared || info.Channel.Pending || !info.Channel.Member || !info.Channel.Private {
		return false, nil
	}
	return s.checkChannelMembers(ctx, a, token, channel, "", canRead)
}

// Task links check only the requesting editor. Support feeds also check every reader.
func (s *SlackService) checkChannelMembers(ctx context.Context, a *model.SupportChannelAccount, token, channel, requester string, canRead func(*authorization.Actor) (bool, error)) (bool, error) {
	found, nonempty := requester == "", false
	cursor := ""
	for {
		var page struct {
			Members  []string
			Metadata struct {
				Next string `json:"next_cursor"`
			} `json:"response_metadata"`
		}
		if err := s.api.Get(ctx, token, "conversations.members", url.Values{"channel": {channel}, "limit": {"200"}, "cursor": {cursor}}, &page); err != nil {
			return false, err
		}
		for _, id := range page.Members {
			nonempty = true
			if id == requester {
				found = true
			}
			if canRead == nil {
				if found {
					return true, nil
				}
				continue
			}
			if id == a.Handle {
				continue
			}
			actor, err := s.linkedActor(ctx, a, id)
			if err != nil {
				return false, err
			}
			if actor == nil {
				return false, nil
			}
			allowed, err := canRead(actor)
			if err != nil || !allowed {
				return false, err
			}
		}
		if page.Metadata.Next == "" {
			return found && nonempty, nil
		}
		if page.Metadata.Next == cursor {
			return false, ErrChannelProviderUnavailable
		}
		cursor = page.Metadata.Next
	}
}

// Recheck Slack because channels can be archived or converted to Slack Connect after linking.
func (s *SlackService) taskChannelAvailable(ctx context.Context, token, channel string) (bool, error) {
	var info struct{ Channel SlackChannel }
	if err := s.api.Get(ctx, token, "conversations.info", url.Values{"channel": {channel}}, &info); err != nil {
		return false, err
	}
	return info.Channel.internalTaskChannel(channel), nil
}

func (s *SlackService) deliverDiscussion(ctx context.Context, j *model.SupportInboundJob) error {
	var p slackTaskDelivery
	if err := json.Unmarshal([]byte(j.Payload), &p); err != nil {
		return err
	}
	a, err := s.channels.accounts.GetForWebhook(ctx, "slack", *j.ChannelAccountID)
	if err != nil || a == nil {
		return err
	}
	if p.Inbox != "" {
		return s.deliverInboxTaskReceipt(ctx, a, p.Inbox, p.Task, j.ID)
	}
	if p.Support != "" {
		return s.notifySupportOwner(ctx, a, p.Support, p.Task)
	}
	return s.deliverTaskThread(ctx, a, j.ID, p)
}

func (s *SlackService) deliverTaskThread(ctx context.Context, a *model.SupportChannelAccount, jobID string, p slackTaskDelivery) error {
	route, err := s.repo.EffectiveRoute(ctx, a.ID, p.Channel)
	if err != nil || !route.AllowsTaskThreads() {
		return err
	}
	if p.StoppedCard != "" || p.Mode == model.SlackLinked || p.Mode == model.SlackImport {
		return s.deliverTaskLinkCard(ctx, a, route.CurrentChannelID, p)
	}
	d, err := s.repo.Discussion(ctx, a.ID, p.Channel, p.Root)
	if err != nil || d.TaskID != p.Task || d.CommentID == "" || d.SyncMode != model.SlackTwoWay || (p.Link != "" && d.LinkID != p.Link) {
		return err
	}
	task, err := s.repo.TaskSummary(ctx, a.WorkspaceID, p.Task, p.State[0])
	if err != nil || task.ID == "" {
		return err
	}
	token, err := s.channels.decryptToken(a)
	if err != nil {
		return err
	}
	ok, err := s.taskChannelAvailable(ctx, token, route.CurrentChannelID)
	if err != nil {
		return err
	}
	var comment *model.PMComment
	var changes []slackTaskChange
	if p.Comment != "" {
		comment, err = s.comments.Get(ctx, p.Comment)
		if err != nil || comment == nil {
			return err
		}
		if comment.ParentID == nil || *comment.ParentID != d.CommentID || comment.EntityID != d.TaskID || comment.EntityType != "task" || comment.SlackSourceKey != nil {
			return nil
		}
		p.Actor = comment.AuthorID
	} else {
		changes = p.changes(task)
	}
	var author feedSpeaker
	if ok && (comment != nil && p.Grant == "" || len(changes) > 0) {
		author, err = s.taskAuthor(ctx, a, token, p.Actor, comment)
		if err != nil {
			return err
		}
	}
	// Recheck sharing after all Slack channel and profile lookups.
	active, err := s.repo.RecordTaskAudience(ctx, a.ID, d.LinkID, ok)
	if err != nil || !active {
		return err
	}
	if !ok {
		if comment == nil || s.tasks.notificationService == nil {
			return nil
		}
		return s.tasks.notificationService.Emit(ctx, model.NotificationEventInput{
			WorkspaceID: a.WorkspaceID, EventType: "task.comment_delivery_failed", EntityType: "task", EntityID: p.Task,
			Title: "Slack reply stayed in Helpin", Body: "Check that the Slack channel is internal, active and still includes @Helpin.",
			Category: model.NotifCategoryComments, ExplicitRecipients: []string{comment.AuthorID}, SkipFollowers: true,
		})
	}
	href := slackTaskURL(s.appURL, task)
	key := model.FormatTaskKey(task.WorkspaceKey, task.DisplayID)
	reply := slackThreadReply{jobID: jobID, channel: route.CurrentChannelID, root: p.Root, href: href}
	if comment != nil {
		if href != "" {
			reply.href += "#comment-" + d.CommentID
		}
		reply.commentKey = key
		reply.text = tiptap.RichTextToMarkdown(comment.Body)
		var clipped bool
		reply.blocks, clipped = feedReplyBody(reply.text, !strings.ContainsAny(reply.text, "<@"))
		if len(reply.blocks) == 0 {
			return nil
		}
		if clipped && href != "" {
			reply.blocks = append(reply.blocks, feedRichText("rich_text_section", map[string]string{"type": "link", "url": reply.href, "text": "Open full reply"}))
		}
	} else {
		// The summary stays current even for a rename or a legacy job without
		// change details. Only real transitions produce a new thread reply.
		text, blocks := slackTaskCard(task, href, p.IncludeTitle && d.CardTS == "")
		if err := s.syncSlackTaskCard(ctx, token, a.ID, route.CurrentChannelID, p, d, text, blocks); err != nil {
			return err
		}
		if len(changes) == 0 {
			return nil
		}
		reply.text, reply.blocks = slackChangeBlocks(key, href, changes)
	}
	if comment != nil && p.Grant != "" {
		sent, err := s.postPersonalTaskReply(ctx, a, comment, p, reply)
		if sent || err != nil {
			return err
		}
		author, err = s.taskAuthor(ctx, a, token, comment.AuthorID, comment)
		if err != nil {
			return err
		}
		// Consent or channel access changed. Recheck sharing before fallback.
		active, err := s.repo.RecordTaskAudience(ctx, a.ID, d.LinkID, true)
		if err != nil || !active {
			return err
		}
	}
	return s.api.Call(ctx, token, "chat.postMessage", reply.message(author, s.channels.cfg.PublicAPIBaseURL), nil)
}

func (s *SlackService) syncSlackTaskCard(ctx context.Context, token, account, channel string, p slackTaskDelivery, d repository.SlackDiscussion, text string, blocks []any) error {
	card := map[string]any{"channel": channel, "mrkdwn": false, "text": text, "blocks": blocks, "unfurl_links": false, "unfurl_media": false}
	if d.CardTS != "" {
		card["ts"] = d.CardTS
		err := s.api.Call(ctx, token, "chat.update", card, nil)
		var apiErr *slack.APIError
		if !errors.As(err, &apiErr) || apiErr.Code != "message_not_found" {
			return err
		}
		if p.StoppedCard != "" {
			return nil // Never recreate a message after stopping or disconnecting.
		}
		// A deleted summary must not block later updates. Use the missing
		// timestamp to make retries of its replacement idempotent.
		delete(card, "ts")
	}
	card["thread_ts"] = p.Root
	card["client_msg_id"] = inboundStableID(account + p.Channel + p.Root + d.LinkID + d.CardTS + "card")
	var response struct{ TS string }
	if err := s.api.Call(ctx, token, "chat.postMessage", card, &response); err != nil {
		return err
	}
	if response.TS == "" {
		return errors.New("Slack task card receipt missing timestamp")
	}
	return s.repo.RecordCard(ctx, account, p.Channel, p.Root, d.LinkID, response.TS)
}

func (s *SlackService) deliverTaskLinkCard(ctx context.Context, a *model.SupportChannelAccount, channel string, p slackTaskDelivery) error {
	if p.Link == "" || (p.StoppedCard != "" && (p.StoppedCard == p.Root || !slackThreadTimestamp.MatchString(p.StoppedCard))) {
		return nil
	}
	task, err := s.repo.TaskReference(ctx, a.WorkspaceID, p.Task)
	if err != nil || task.ID == "" {
		return err
	}
	token, err := s.channels.decryptToken(a)
	if err != nil {
		return err
	}
	ok, err := s.taskChannelAvailable(ctx, token, channel)
	if err != nil || !ok {
		return err
	}
	// The channel may have become a Support destination during the Slack lookup.
	route, err := s.repo.EffectiveRoute(ctx, a.ID, p.Channel)
	if err != nil || !route.AllowsTaskThreads() || route.CurrentChannelID != channel {
		return err
	}
	// An older job must never replace a newer sharing mode or edit a replacement link's card.
	d, err := s.repo.Discussion(ctx, a.ID, p.Channel, p.Root)
	if err != nil {
		return err
	}
	disconnected := d.LinkID == "" && p.StoppedCard != ""
	if disconnected {
		d.CardTS = p.StoppedCard
	} else if d.LinkID != p.Link || d.TaskID != p.Task {
		return nil
	} else if p.StoppedCard != "" {
		if d.CardTS != p.StoppedCard || d.SyncMode != model.SlackLinked {
			return nil
		}
	} else if d.SyncMode != p.Mode || (p.Mode == model.SlackLinked && d.CommentID != "") {
		return nil
	}
	key := model.FormatTaskKey(task.WorkspaceKey, task.DisplayID)
	text, blocks := slackTaskLinkCard(key, slackTaskURL(s.appURL, task), p, disconnected)
	return s.syncSlackTaskCard(ctx, token, a.ID, channel, p, d, text, blocks)
}

func (s *SlackService) notifySupportOwner(ctx context.Context, a *model.SupportChannelAccount, conversationID, taskID string) error {
	inbox := s.channels.inbox
	if inbox.notificationService == nil {
		return nil
	}
	conv, err := inbox.conversationRepo.GetByID(ctx, a.WorkspaceID, conversationID, "", model.RoleOwner)
	if err != nil || conv == nil {
		return err
	}
	if conv.AnonymizedAt != nil || conv.AssignedUserID == nil || derefString(conv.ChannelAccountID) != a.ID || derefString(conv.LinkedTaskID) != taskID {
		return nil
	}
	task, err := s.tasks.taskRepo.GetRawByID(ctx, taskID)
	if err != nil || task == nil || !task.Completed {
		return err
	}
	return inbox.notificationService.Emit(ctx, model.NotificationEventInput{
		WorkspaceID: a.WorkspaceID, EventType: "support_conversation.linked_task_completed", Category: model.NotifCategorySupportReplies,
		EntityType: "support_conversation", EntityID: conv.ID, Title: "Linked task completed", Body: "Review the conversation and send the customer an update.",
		ExplicitRecipients: []string{*conv.AssignedUserID}, SkipFollowers: true,
	})
}

// Check Slack at delivery time because a channel can become externally shared while the agent works.
func (s *SlackService) reply(ctx context.Context, token string, m slack.Message, text string, mrkdwn bool, blocks ...any) error {
	if slackDirect(m) || strings.HasPrefix(m.Channel, "D") {
		return s.sendPrivate(ctx, token, m, text, mrkdwn, blocks...)
	}
	var info struct {
		Channel struct {
			ID       string
			External *bool `json:"is_ext_shared"`
			Pending  bool  `json:"is_pending_ext_shared"`
			Member   bool  `json:"is_member"`
		}
	}
	err := s.api.Get(ctx, token, "conversations.info", url.Values{"channel": {m.Destination()}}, &info)
	if err != nil {
		s.channels.logger.WarnContext(ctx, "Slack channel visibility unavailable", "error", err)
	}
	channel := info.Channel
	if err != nil || channel.ID != m.Destination() || channel.External == nil || *channel.External || channel.Pending || !channel.Member {
		return s.sendPrivate(ctx, token, m, text, mrkdwn, blocks...)
	}
	post := map[string]any{"channel": m.Destination(), "thread_ts": m.Root(), "text": text, "mrkdwn": mrkdwn, "unfurl_links": false, "unfurl_media": false, "client_msg_id": inboundStableID("slack-response:" + m.Channel + ":" + m.TS + ":" + m.Type)}
	if len(blocks) > 0 {
		post["blocks"] = blocks
	}
	return s.api.Call(ctx, token, "chat.postMessage", post, nil)
}
