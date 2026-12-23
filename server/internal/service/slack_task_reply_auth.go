package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/channels/slack"
	"github.com/helpin-ai/helpin/server/internal/crypto"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

const slackTaskReplyScope = "chat:write"
const slackReplyStatePrefix = "reply-"

func slackReplyAAD(account, user, slackUser string) []byte {
	return []byte("slack-task-reply:" + account + ":" + user + ":" + slackUser)
}

func (s *SlackService) saveReplyGrant(ctx context.Context, a *model.SupportChannelAccount, user string, grant slack.UserGrant) error {
	if grant.TokenType != "user" || grant.ID == "" || grant.ID == a.Handle || grant.Token == "" || !slices.Contains(strings.Split(grant.Scope, ","), slackTaskReplyScope) {
		return fmt.Errorf("%w: Slack did not grant permission to post replies as you", ErrChannelInvalid)
	}
	encrypted, err := crypto.EncryptStringWithAAD(grant.Token, s.channels.cfg.EncryptionKey, slackReplyAAD(a.ID, user, grant.ID))
	if err != nil {
		return err
	}
	var expires *time.Time
	if grant.ExpiresIn > 0 {
		until := s.channels.now().Add(time.Duration(grant.ExpiresIn) * time.Second)
		expires = &until
	}
	err = s.repo.AuthorizeTaskReplies(ctx, a, user, grant.ID, encrypted, expires)
	if errors.Is(err, repository.ErrSlackMemberMismatch) {
		return fmt.Errorf("%w: use the Slack account linked to your Helpin profile", ErrChannelInvalid)
	}
	return err
}

func (s *SlackService) replyInstallation(ctx context.Context, workspace string) (*model.SupportChannelAccount, error) {
	if !s.enabled() {
		return nil, ErrChannelProviderUnavailable
	}
	a, err := s.repo.Installation(ctx, workspace)
	if err == nil && a == nil {
		return nil, repository.ErrSupportChannelAccountNotFound
	}
	return a, err
}

// Email matching establishes identity, without granting posting permission.
func (s *SlackService) personalReplyHint(ctx context.Context, a *model.SupportChannelAccount, user string) string {
	if !s.enabled() || s.appURL == "" || s.tasks == nil || s.tasks.workspaceRepo == nil {
		return ""
	}
	g, err := s.repo.TaskReplyGrant(ctx, a.ID, user, "")
	if err != nil || g.ID != "" {
		return ""
	}
	ws, err := s.tasks.workspaceRepo.GetByID(ctx, a.WorkspaceID)
	if err != nil || ws == nil {
		return ""
	}
	return "\n<" + s.appURL + "/w/" + url.PathEscape(ws.Slug) + "/settings/notifications?slack=task-replies|Allow Helpin to post your synced task replies as you>."
}

// StartTaskReplyAuthorization asks for just the signed-in member's posting
// permission, without giving them access to workspace installation settings.
func (s *SlackService) StartTaskReplyAuthorization(ctx context.Context, workspace, user string) (string, error) {
	a, err := s.replyInstallation(ctx, workspace)
	if err != nil {
		return "", err
	}
	raw, hash, err := newWebhookSecret()
	if err != nil {
		return "", err
	}
	if err = s.repo.SaveState(ctx, "task-reply:"+a.ID+":"+hash, workspace, user); err != nil {
		return "", err
	}
	params := url.Values{"client_id": {s.cfg.ClientID}, "redirect_uri": {s.cfg.RedirectURL}, "team": {a.ExternalAccountID}, "user_scope": {slackTaskReplyScope}, "state": {slackReplyStatePrefix + raw}}
	return "https://slack.com/oauth/v2/authorize?" + params.Encode(), nil
}

// CompleteTaskReplyAuthorization never modifies the workspace bot token.
func (s *SlackService) CompleteTaskReplyAuthorization(ctx context.Context, workspace, user, state, code string) error {
	raw, ok := strings.CutPrefix(state, slackReplyStatePrefix)
	if !ok || raw == "" || code == "" {
		return ErrChannelInvalid
	}
	a, err := s.replyInstallation(ctx, workspace)
	if err != nil {
		return err
	}
	hash := sha256.Sum256([]byte(raw))
	valid, err := s.repo.ConsumeState(ctx, "task-reply:"+a.ID+":"+hex.EncodeToString(hash[:]), workspace, user)
	if err != nil {
		return err
	}
	if !valid {
		return fmt.Errorf("%w: expired Slack authorization", ErrChannelInvalid)
	}
	grant, err := s.api.ExchangeUser(ctx, s.cfg.ClientID, s.cfg.ClientSecret, s.cfg.RedirectURL, code)
	if err != nil {
		return ErrChannelProviderUnavailable
	}
	if grant.Team.ID != a.ExternalAccountID {
		return fmt.Errorf("%w: choose the Slack workspace connected to Helpin", ErrChannelInvalid)
	}
	return s.saveReplyGrant(ctx, a, user, grant.User)
}

// DisablePersonalTaskReplies removes permission locally first. Bot posting,
// account linking and direct messages remain available.
func (s *SlackService) DisablePersonalTaskReplies(ctx context.Context, workspace, user string) error {
	a, err := s.repo.Installation(ctx, workspace)
	if err != nil || a == nil {
		return err
	}
	g, err := s.repo.DisableTaskReplies(ctx, a.ID, user, "")
	if err != nil || g.ID == "" {
		return err
	}
	token, err := crypto.DecryptStringWithAAD(g.TokenEncrypted, s.channels.cfg.EncryptionKey, slackReplyAAD(a.ID, user, g.SlackUser))
	if err == nil {
		err = s.api.Call(ctx, token, "auth.revoke", map[string]string{}, nil)
	}
	if err != nil {
		s.channels.logger.WarnContext(ctx, "Slack user token revocation failed after local removal", "workspace_id", workspace)
	}
	return nil
}
