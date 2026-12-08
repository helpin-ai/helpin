package service

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/channels/slack"
)

const feedHintReceipt = "latest_thread_reply"

// Slack uses Unix seconds followed by a fixed-width fractional part.
func feedTSBefore(a, b string) bool {
	secA, _, _ := strings.Cut(a, ".")
	secB, _, _ := strings.Cut(b, ".")
	if len(secA) != len(secB) {
		return len(secA) < len(secB)
	}
	return a < b
}

type feedHintMessage struct {
	TS, User, Text string
	Blocks         []json.RawMessage
}

func (m feedHintMessage) hasHint(botUser string) bool {
	if botUser == "" || m.User != botUser || len(m.Blocks) == 0 {
		return false
	}
	var footer struct {
		Type     string
		Elements []struct{ Type, Text string }
	}
	if err := json.Unmarshal(m.Blocks[len(m.Blocks)-1], &footer); err != nil {
		return false
	}
	return footer.Type == "context" && len(footer.Elements) == 1 &&
		footer.Elements[0].Type == "plain_text" && footer.Elements[0].Text == feedHintText
}

// The first sync also cleans up threads created before the hint was movable.
// Revisit the last observed reply inclusively since it may now have a successor.
func (s *SlackService) syncFeedHint(ctx context.Context, f *feedContext) error {
	params := url.Values{"channel": {f.channel}, "ts": {f.thread.RootTS}, "limit": {"50"}}
	if f.latestReplyTS != "" {
		params.Set("oldest", f.latestReplyTS)
		params.Set("inclusive", "true")
	}
	visited := map[string]bool{}
	var last feedHintMessage
	for {
		var page struct {
			Messages []feedHintMessage
			More     bool `json:"has_more"`
			Metadata struct {
				Next string `json:"next_cursor"`
			} `json:"response_metadata"`
		}
		if err := s.api.Get(ctx, f.token, "conversations.replies", params, &page); err != nil {
			return err
		}
		for _, msg := range page.Messages {
			if msg.TS == f.thread.RootTS || !feedTSBefore(last.TS, msg.TS) {
				continue
			}
			if last.hasHint(f.account.Handle) {
				if err := s.removeFeedHint(ctx, f, last); err != nil {
					return err
				}
			}
			last = msg
		}
		if feedTSBefore(f.latestReplyTS, last.TS) {
			if err := s.repo.SaveFeedReceipt(ctx, f.thread.ID, feedHintReceipt, last.TS); err != nil {
				return err
			}
			f.latestReplyTS = last.TS
		}
		if page.Metadata.Next == "" && !page.More {
			return nil
		}
		if page.Metadata.Next == "" || visited[page.Metadata.Next] {
			return errors.New("incomplete Slack inbox thread history")
		}
		visited[page.Metadata.Next] = true
		params.Set("cursor", page.Metadata.Next)
	}
}

func (s *SlackService) removeFeedHint(ctx context.Context, f *feedContext, msg feedHintMessage) error {
	payload := map[string]any{
		"channel": f.channel, "ts": msg.TS, "text": msg.Text, "blocks": msg.Blocks[:len(msg.Blocks)-1],
		"mrkdwn": false, "unfurl_links": false, "unfurl_media": false,
	}
	err := s.api.Call(ctx, f.token, "chat.update", payload, nil)
	var apiErr *slack.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.Code {
		case "message_not_found":
			return nil
		case "edit_window_closed":
			slog.WarnContext(ctx, "Slack edit window closed for inbox reminder", "thread_id", f.thread.ID, "ts", msg.TS)
			return nil
		}
	}
	return err
}
