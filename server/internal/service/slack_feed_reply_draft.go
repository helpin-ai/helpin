package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/channels/slack"
	"github.com/helpin-ai/helpin/server/internal/model"
)

const feedDraftReplyAction = "feed_draft_reply"

func feedActionLoadingText(kind string) string {
	switch kind {
	case "feed_resolve":
		return "Resolving conversation…"
	case "feed_reopen":
		return "Reopening conversation…"
	case "feed_claim":
		return "Assigning conversation…"
	case "feed_retry":
		return "Retrying delivery…"
	case "feed_reply":
		return "Opening reply form…"
	case "feed_assign":
		return "Loading assignees…"
	default:
		return "Loading conversation settings…"
	}
}

func (s *SlackService) feedReplyDraftAvailable(account *model.SupportChannelAccount) bool {
	return account != nil && !account.AIRepliesDisabled && s.channels != nil && s.channels.inbox != nil &&
		s.channels.inbox.supportAIService != nil && s.channels.inbox.supportAIService.llmProvider != nil
}

// A modal button includes the current form state, just like submission. Keep
// the original send token so drafting cannot create a second send identity.
func captureFeedReplyDraft(v SlackAction) (feedActionJob, error) {
	p := feedActionJob{Kind: feedDraftReplyAction, User: v.User.ID, View: v.View.ID, Submit: true}
	if v.View.Callback != "feed_reply" || v.View.ID == "" || v.View.Hash == "" {
		return p, ErrChannelInvalid
	}
	if err := json.Unmarshal([]byte(v.View.Metadata), &p.Draft); err != nil {
		return p, ErrChannelInvalid
	}
	if !isUUIDString(p.Draft.Thread) || p.Draft.Token == "" || len(v.Actions) != 1 || v.Actions[0].Value != p.Draft.Thread {
		return p, ErrChannelInvalid
	}
	values := v.View.State.Values
	p.Body = values[firstNonEmptyString(p.Draft.BodyBlock, "body")]["value"].Value
	p.Destination = values["destination"]["value"].Selected.Value
	p.To, p.CC = values["to"]["value"].Value, values["cc"]["value"].Value
	p.Files = values["files"]["value"].Files
	if retained, exists := values["retained"]; exists {
		keep := map[string]bool{}
		for _, option := range retained["value"].Multiple {
			keep[option.Value] = true
		}
		p.Draft.Files = slices.DeleteFunc(p.Draft.Files, func(file slack.File) bool { return !keep[file.ID] })
	}
	if len(feedFiles(p)) > 5 {
		return p, ErrChannelInvalid
	}
	return p, nil
}

func (s *SlackService) feedReplyDraftAction(ctx context.Context, v SlackAction) (any, error) {
	p, err := captureFeedReplyDraft(v)
	if err != nil {
		return nil, err
	}
	a, err := s.channels.accounts.FindLive(ctx, "slack", v.Team.ID)
	if err != nil || a == nil {
		return map[string]any{}, err
	}
	t, err := s.repo.FeedThread(ctx, a.ID, p.Draft.Thread)
	if err != nil || t == nil {
		return map[string]any{}, err
	}
	f, _, err := s.editableFeed(ctx, a, t, p.User)
	if err != nil {
		return nil, err
	}
	if !s.feedReplyDraftAvailable(a) {
		p.ViewHash = v.View.Hash
		p.AIError = "AI drafting is unavailable. Your reply has been kept."
		return map[string]any{}, s.restoreFeedReplyDraft(ctx, f, &p)
	}
	var response struct{ View struct{ Hash string } }
	err = s.api.Call(ctx, f.token, "views.update", map[string]any{
		"view_id": p.View, "hash": v.View.Hash,
		"view": feedNotice("Drafting reply", "Drafting a reply with AI…"),
	}, &response)
	if staleSlackDraftView(err) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	p.ViewHash = response.View.Hash
	data, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	job := &model.SupportInboundJob{ID: inboundStableID("slack-feed-action:" + a.ID + ":" + v.Trigger),
		Kind: SlackFeedActionJob, WorkspaceID: &a.WorkspaceID, ChannelAccountID: &a.ID,
		ConversationID: &t.ConversationID, Payload: string(data), Status: "pending", AvailableAt: s.channels.now()}
	if err = s.channels.jobs.Create(ctx, job); err != nil {
		p.AIError = "I couldn’t start the AI draft. Your reply has been kept. Try again."
		if restoreErr := s.restoreFeedReplyDraft(ctx, f, &p); restoreErr != nil {
			return nil, fmt.Errorf("restore reply after queue failure: %w", restoreErr)
		}
		return nil, err
	}
	return map[string]any{}, nil
}

func staleSlackDraftView(err error) bool {
	var apiErr *slack.APIError
	return errors.As(err, &apiErr) && (apiErr.Code == "hash_conflict" || apiErr.Code == "not_found")
}

func (s *SlackService) restoreFeedReplyDraft(ctx context.Context, f *feedContext, p *feedActionJob) error {
	p.Kind = "feed_reply"
	view, err := s.feedForm(ctx, f, p, p.AIError)
	if err != nil {
		return err
	}
	return s.updateFeedDraftView(ctx, f.token, p, view)
}

func (s *SlackService) updateFeedDraftView(ctx context.Context, token string, p *feedActionJob, view map[string]any) error {
	input := map[string]any{"view_id": p.View, "view": view}
	if p.ViewHash != "" {
		input["hash"] = p.ViewHash
	}
	err := s.api.Call(ctx, token, "views.update", input, nil)
	if staleSlackDraftView(err) {
		return nil
	}
	return err
}

// Generation runs outside the feed's database lock and only updates a private
// composer. The ordinary Send reply path retains its permission and stale-state
// checks. Save the result before updating Slack so retries do not regenerate it.
func (s *SlackService) processFeedReplyDraft(ctx context.Context, job *model.SupportInboundJob, a *model.SupportChannelAccount, token string, p *feedActionJob) error {
	if job.WorkspaceID == nil || *job.WorkspaceID != a.WorkspaceID {
		return ErrChannelInvalid
	}
	t, err := s.repo.FeedThread(ctx, a.ID, p.Draft.Thread)
	if err != nil || t == nil {
		return err
	}
	if job.ConversationID == nil || *job.ConversationID != t.ConversationID {
		return ErrChannelInvalid
	}
	f, actor, err := s.editableFeed(ctx, a, t, p.User)
	if err != nil {
		return s.updateFeedDraftView(ctx, token, p, feedNotice("Draft unavailable", "Your access to this conversation changed. Reopen its reply form to continue."))
	}
	if !s.feedReplyDraftAvailable(a) {
		p.AIError = "AI drafting is unavailable. Your reply has been kept."
		return s.restoreFeedReplyDraft(ctx, f, p)
	}
	if !p.AIComplete {
		ctx = authorization.WithActor(ctx, actor)
		draft, draftErr := s.channels.inbox.supportAIService.DraftReplyForReview(ctx, a.WorkspaceID, t.ConversationID, p.Body, job.ID)
		p.AIComplete = true
		if draftErr != nil {
			p.AIError = slackFailureReason(draftErr, "I couldn’t draft a reply. Your original text has been kept. Try again.")
		} else {
			p.Body = draft
			// A new block ID makes Slack replace the old input's value.
			p.Draft.BodyBlock = "body_" + job.ID
			p.AIError = "AI draft — review it before sending."
		}
		data, err := json.Marshal(p)
		if err != nil {
			return err
		}
		job.Payload = string(data)
		if err := s.channels.jobs.SavePayload(ctx, job); err != nil {
			return err
		}
	}
	// Access may have changed during generation; never return customer text
	// through a modal whose linked member can no longer read the conversation.
	f, _, err = s.editableFeed(ctx, a, t, p.User)
	if err != nil {
		return s.updateFeedDraftView(ctx, token, p, feedNotice("Draft unavailable", "Your access to this conversation changed. Reopen its reply form to continue."))
	}
	latest, err := s.repo.FeedLatestReply(ctx, t.ConversationID)
	if err != nil {
		return err
	}
	if latest != p.Draft.Latest || f.conv.MergeRevision != p.Draft.Revision {
		p.AIError = "The conversation changed while drafting. Review the latest messages and this draft before sending."
	}
	return s.restoreFeedReplyDraft(ctx, f, p)
}
