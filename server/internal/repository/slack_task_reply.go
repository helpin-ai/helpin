package repository

import (
	"context"
	"errors"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm"
)

// ErrSlackMemberMismatch prevents an OAuth grant from taking over another link.
var ErrSlackMemberMismatch = errors.New("Slack account does not match the Helpin member")

// SlackReplyGrant is a server-only credential for one installation and member.
type SlackReplyGrant struct {
	ID, SlackUser, TokenEncrypted string `json:"-"`
}

// AuthorizeTaskReplies links the two authenticated identities without replacing
// an existing association. Reauthorization invalidates the previous grant ID.
func (r *SlackRepository) AuthorizeTaskReplies(ctx context.Context, a *model.SupportChannelAccount, user, slackUser, encrypted string, expires *time.Time) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockSlackInstallation(tx, a.ID); err != nil {
			return err
		}
		if err := tx.Exec("INSERT INTO slack_members(account_id,slack_user,user_id) VALUES (?,?,?) ON CONFLICT DO NOTHING", a.ID, slackUser, user).Error; err != nil {
			return err
		}
		res := tx.Exec(`INSERT INTO slack_task_reply_grants (account_id,user_id,slack_user,member_id,token_encrypted,expires_at)
			SELECT a.id,m.user_id,m.slack_user,w.id,?,?
			FROM support_channel_accounts a
			JOIN slack_members m ON m.account_id=a.id
			JOIN workspace_members w ON w.workspace_id=a.workspace_id AND w.user_id=m.user_id AND w.status='active'
			WHERE a.id=? AND a.workspace_id=? AND a.external_account_id=? AND a.disabled_at IS NULL
			  AND m.user_id=? AND m.slack_user=?
			ON CONFLICT (account_id,user_id) DO UPDATE SET id=gen_random_uuid(),slack_user=excluded.slack_user,
			  member_id=excluded.member_id,token_encrypted=excluded.token_encrypted,expires_at=excluded.expires_at,granted_at=clock_timestamp()`,
			encrypted, expires, a.ID, a.WorkspaceID, a.ExternalAccountID, user, slackUser)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrSlackMemberMismatch
		}
		return NewSlackRepository(tx).ResumeFeedNotes(ctx, a.ID, slackUser)
	})
}

// TaskReplyGrant resolves only a still-active grant on the original identity.
// Settings use an empty ID and never read encrypted tokens.
func (r *SlackRepository) TaskReplyGrant(ctx context.Context, account, user, id string) (SlackReplyGrant, error) {
	var grant SlackReplyGrant
	q := r.db.WithContext(ctx).Table("slack_task_reply_grants g").
		Joins("JOIN slack_members m ON m.account_id=g.account_id AND m.user_id=g.user_id AND m.slack_user=g.slack_user").
		Joins("JOIN support_channel_accounts a ON a.id=g.account_id AND a.disabled_at IS NULL").
		Joins("JOIN workspace_members w ON w.id=g.member_id AND w.user_id=m.user_id AND w.workspace_id=a.workspace_id AND w.status='active'").
		Where("g.account_id=? AND g.user_id=? AND (g.expires_at IS NULL OR g.expires_at>?)", account, user, time.Now())
	if id == "" {
		q = q.Select("g.id")
	} else {
		q = q.Select("g.id,g.slack_user,g.token_encrypted").Where("g.id=?", id)
	}
	err := q.Scan(&grant).Error
	return grant, err
}

// DisableTaskReplies removes the caller's grant and unfinished consent flows.
// A provider rejection invalidates only the exact credential used for that send.
func (r *SlackRepository) DisableTaskReplies(ctx context.Context, account, user, id string) (SlackReplyGrant, error) {
	var grant SlackReplyGrant
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if id == "" {
			if err := tx.Exec("DELETE FROM slack_install_states WHERE user_id=? AND state_hash LIKE ?", user, "task-reply:"+account+":%").Error; err != nil {
				return err
			}
		}
		return tx.Raw(`DELETE FROM slack_task_reply_grants WHERE account_id=? AND user_id=?
			AND (?='' OR id::text=?) RETURNING id,slack_user,token_encrypted`, account, user, id, id).Scan(&grant).Error
	})
	return grant, err
}

// RevokeTaskReplies accepts Slack's user token revocations. Delayed notifications
// cannot remove a new grant made after the event.
func (r *SlackRepository) RevokeTaskReplies(ctx context.Context, account string, users []string, sentAt int64) error {
	if len(users) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Exec(`DELETE FROM slack_task_reply_grants
		WHERE account_id=? AND slack_user IN ? AND granted_at<?`, account, users, time.Unix(sentAt+1, 0)).Error
}

// RecordTaskReply saves the Slack message ID before the worker acknowledges delivery.
func (r *SlackRepository) RecordTaskReply(ctx context.Context, account, channel, ts, job string) error {
	return r.db.WithContext(ctx).Exec(`INSERT INTO slack_task_reply_receipts(account_id,channel_id,message_ts,delivery_id)
		VALUES (?,?,?,?) ON CONFLICT DO NOTHING`, account, channel, ts, job).Error
}

// TaskReplyDelivered keeps an already accepted message from being retried as the bot.
func (r *SlackRepository) TaskReplyDelivered(ctx context.Context, account, job string) (bool, error) {
	var found bool
	err := r.db.WithContext(ctx).Raw("SELECT EXISTS(SELECT 1 FROM slack_task_reply_receipts WHERE account_id=? AND delivery_id=?)", account, job).Scan(&found).Error
	return found, err
}

// TaskReplyReceipts filters a live message or one page of thread history.
func (r *SlackRepository) TaskReplyReceipts(ctx context.Context, account, channel string, timestamps []string) (map[string]bool, error) {
	if len(timestamps) == 0 {
		return nil, nil
	}
	var rows []string
	err := r.db.WithContext(ctx).Table("slack_task_reply_receipts").Where("account_id=? AND channel_id=? AND message_ts IN ?", account, channel, timestamps).Pluck("message_ts", &rows).Error
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(rows))
	for _, ts := range rows {
		out[ts] = true
	}
	return out, nil
}
