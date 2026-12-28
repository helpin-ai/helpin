package service

import (
	"context"
	"errors"

	"github.com/helpin-ai/helpin/server/internal/channels/slack"
	"github.com/helpin-ai/helpin/server/internal/crypto"
	"github.com/helpin-ai/helpin/server/internal/model"
)

type slackThreadReply struct {
	jobID, channel, root, commentKey, href, text string
	blocks                                       []any
}

func (r slackThreadReply) message(author feedSpeaker, apiBase string) map[string]any {
	footer := slackTaskFooter(author, apiBase, r.href)
	text := truncate(r.text, 3600)
	switch {
	case r.commentKey == "":
		// Task changes already name the task in their headline.
		text += " — " + author.name + " · via Helpin"
	case author.name == "":
		footer["block_id"] = slack.TaskReplyEvent + "_" + r.jobID
		text += " — " + r.commentKey + " · via Helpin"
	default:
		text = author.name + " · " + r.commentKey + " — " + text + " — via Helpin"
	}
	return map[string]any{
		"channel": r.channel, "thread_ts": r.root, "client_msg_id": r.jobID,
		"mrkdwn": false, "unfurl_links": false, "unfurl_media": false,
		"text": text, "blocks": append(r.blocks, footer),
	}
}

// Only a human-authored reply in its original two-way discussion is eligible.
// A definitive rejection permits the existing attributed bot fallback. For an
// uncertain outcome, retry the same job ID instead of sending a second message.
func (s *SlackService) postPersonalTaskReply(ctx context.Context, a *model.SupportChannelAccount, c *model.PMComment, p slackTaskDelivery, reply slackThreadReply) (bool, error) {
	if c.AgentID != nil || c.AgentRunID != nil || c.AgentName != "" || c.MCPClientName != "" || c.SlackSourceKey != nil || c.SlackPermalink != nil || !isUUIDString(p.Grant) {
		return false, nil
	}
	sent, err := s.repo.TaskReplyDelivered(ctx, a.ID, reply.jobID)
	if err != nil || sent {
		return sent, err
	}
	g, err := s.repo.TaskReplyGrant(ctx, a.ID, c.AuthorID, p.Grant)
	if err != nil || g.ID == "" {
		return false, err
	}
	token, err := crypto.DecryptStringWithAAD(g.TokenEncrypted, s.channels.cfg.EncryptionKey, slackReplyAAD(a.ID, c.AuthorID, g.SlackUser))
	if err != nil {
		return false, err
	}
	msg := reply.message(feedSpeaker{}, "")
	var result struct{ TS string }
	err = s.api.Call(ctx, token, "chat.postMessage", msg, &result)
	if err == nil {
		if result.TS == "" {
			return false, errors.New("Slack personal reply missing timestamp")
		}
		return true, s.repo.RecordTaskReply(ctx, a.ID, p.Channel, result.TS, reply.jobID)
	}
	var apiErr *slack.APIError
	if !errors.As(err, &apiErr) {
		return false, err
	}
	switch apiErr.Code {
	case "invalid_auth", "account_inactive", "token_revoked", "token_expired", "missing_scope", "not_authed":
		_, err = s.repo.DisableTaskReplies(ctx, a.ID, c.AuthorID, g.ID)
		return false, err
	case "not_in_channel", "channel_not_found", "no_permission", "restricted_action", "restricted_action_read_only_channel", "restricted_action_thread_only_channel":
		return false, nil
	default:
		return false, err
	}
}
