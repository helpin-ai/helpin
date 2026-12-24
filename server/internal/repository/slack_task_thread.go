package repository

import (
	"context"
	"errors"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrSlackThreadChanged = errors.New("the Slack discussion changed")

// SlackTaskSummary limits the worker to fields shared by a two-way thread.
// The previous label is only available within the same workflow.
type SlackTaskSummary struct {
	ID, Slug, WorkspaceKey, Name                             string
	DisplayID                                                int
	StateID, StateName, StateType, StateColor, PreviousState string
	Priority, Severity, TaskType, Deadline                   string
	Blocked                                                  bool
}

// TaskReference only reads the fields needed for a clickable task key.
func (r *SlackRepository) TaskReference(ctx context.Context, workspace, task string) (SlackTaskSummary, error) {
	var row SlackTaskSummary
	err := r.db.WithContext(ctx).Table("pm_tasks t").Select("t.id, t.display_id, w.workspace_key, w.slug").
		Joins("JOIN workspaces w ON w.id=t.workspace_id").
		Where("t.id=? AND t.workspace_id=?", task, workspace).Scan(&row).Error
	return row, err
}

// TaskSummary reads the current card and the previous state in one workspace-scoped query.
func (r *SlackRepository) TaskSummary(ctx context.Context, workspace, task, previous string) (SlackTaskSummary, error) {
	var row SlackTaskSummary
	err := r.db.WithContext(ctx).Table("pm_tasks t").Select(`t.id, t.display_id, t.name, w.workspace_key, w.slug,
 s.id AS state_id, s.name AS state_name, s.state_type, s.color AS state_color, prev.name AS previous_state,
 t.priority, t.severity, t.task_type, t.blocked, to_char(t.deadline, 'YYYY-MM-DD') AS deadline`).
		Joins("JOIN workspaces w ON w.id=t.workspace_id").
		Joins("LEFT JOIN pm_workflow_states s ON s.id=t.workflow_state_id AND s.workflow_id=t.workflow_id").
		Joins("LEFT JOIN pm_workflow_states prev ON prev.workflow_id=t.workflow_id AND prev.id=NULLIF(?, '')::uuid", previous).
		Where("t.id=? AND t.workspace_id=?", task, workspace).Scan(&row).Error
	return row, err
}

// TaskAuthor resolves the Helpin user on this installation, without using
// email as a public display name or crossing workspace boundaries.
func (r *SlackRepository) TaskAuthor(ctx context.Context, account, workspace, user string) (name, slackID string, err error) {
	var row struct{ DisplayName, FullName, SlackUser string }
	err = r.db.WithContext(ctx).Table("workspace_members m").
		Select("m.display_name, u.full_name, sm.slack_user").
		Joins("JOIN users u ON u.id=m.user_id").
		Joins("LEFT JOIN slack_members sm ON sm.account_id=? AND sm.user_id=m.user_id", account).
		Where("m.workspace_id=? AND m.user_id=? AND m.status='active'", workspace, user).Scan(&row).Error
	for _, value := range []string{row.DisplayName, row.FullName} {
		if value = strings.TrimSpace(value); value != "" && !strings.Contains(value, "@") {
			return value, row.SlackUser, err
		}
	}
	return "", row.SlackUser, err
}

func (r *SlackRepository) TaskThreads(ctx context.Context, account, task string) ([]model.SlackTaskThread, error) {
	rows := make([]model.SlackTaskThread, 0)
	err := r.db.WithContext(ctx).Table("slack_task_threads l").Select(`l.link_id,l.channel_id,l.thread_ts,
 coalesce(r.channel_name,nullif(l.channel_label,''),l.channel_id) AS channel_label, l.source_url, l.sync_mode, l.comment_id,
 coalesce(r.purpose='pm',true) AS project,l.can_send,
 (SELECT count(*) FROM pm_comments c WHERE c.parent_id=l.comment_id) AS replies`).
		Joins("LEFT JOIN slack_channel_routes r ON r.account_id=l.account_id AND r.channel_id=l.channel_id").
		Where("l.account_id=? AND l.task_id=? AND l.sync_mode IS NOT NULL", account, task).
		Order("l.thread_ts DESC,l.channel_id").Scan(&rows).Error
	return rows, err
}

func (r *SlackRepository) SlackUser(ctx context.Context, account, actor string) (string, error) {
	var user string
	err := r.db.WithContext(ctx).Table("slack_members").Select("slack_user").Where("account_id=? AND user_id=?", account, actor).Scan(&user).Error
	return user, err
}

// SaveTaskThread serializes rule changes and binds exactly one task per thread.
// expectedID prevents an older action from changing a replacement link.
func (r *SlackRepository) SaveTaskThread(ctx context.Context, thread model.SlackThread, task, actor, name, mode, expectedID string, history []model.PMComment) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockSlackInstallation(tx, thread.AccountID); err != nil {
			return err
		}
		repo := NewSlackRepository(tx)
		route, err := repo.EffectiveRoute(ctx, thread.AccountID, thread.Channel)
		if err != nil {
			return err
		}
		if route.ChannelID != thread.Channel || strings.HasPrefix(thread.Channel, "D") || !route.AllowsTaskThreads() {
			return ErrSlackThreadChanged
		}
		var feeds int64
		if err := tx.Table("slack_feed_threads").Where("account_id=? AND channel_id=? AND root_ts=?", thread.AccountID, thread.Channel, thread.Root).Count(&feeds).Error; err != nil {
			return err
		}
		if feeds != 0 {
			return ErrSlackThreadChanged
		}
		d, err := repo.Discussion(ctx, thread.AccountID, thread.Channel, thread.Root)
		if err != nil {
			return err
		}
		// Some legacy links predate thread controls.
		// An explicit re-link of the same task may claim it after route checks.
		legacy := d.TaskID == task && d.CommentID == "" && d.SyncMode == "" && expectedID == ""
		if (!legacy && d.LinkID != expectedID) || (d.TaskID != "" && d.TaskID != task) {
			return ErrSlackThreadChanged
		}
		if d.TaskID == "" {
			if err := tx.Exec("INSERT INTO slack_task_threads(account_id,channel_id,thread_ts,task_id) VALUES(?,?,?,?)", thread.AccountID, thread.Channel, thread.Root, task).Error; err != nil {
				return err
			}
		}
		return saveThreadMode(tx, thread, task, actor, name, mode, d, history)
	})
}

func saveThreadMode(tx *gorm.DB, thread model.SlackThread, task, actor, name, mode string, d SlackDiscussion, history []model.PMComment) error {
	if mode != model.SlackLinked && mode != model.SlackImport && mode != model.SlackTwoWay {
		return ErrSlackThreadChanged
	}
	if d.CommentID == "" && mode != model.SlackLinked {
		root := model.PMComment{EntityType: "task", EntityID: task, AuthorID: actor, Body: "Slack discussion in #" + name}
		if thread.Permalink != "" {
			root.SlackPermalink = &thread.Permalink
		}
		if err := tx.Create(&root).Error; err != nil {
			return err
		}
		d.CommentID = root.ID
	}
	if d.CommentID != "" {
		if err := tx.Exec("UPDATE pm_comments SET slack_discussion_channel=? WHERE id=? AND entity_id=?", name, d.CommentID, task).Error; err != nil {
			return err
		}
	}
	stopping := mode == model.SlackLinked && (d.SyncMode == model.SlackTwoWay || d.SyncMode == model.SlackImport)
	if stopping && d.CardTS != "" {
		if err := queueStoppedSlackCard(tx, thread.AccountID, task, d.LinkID, false); err != nil {
			return err
		}
	}
	if err := tx.Exec(`UPDATE slack_task_threads SET sync_mode=?,source_url=coalesce(nullif(?,''),source_url),
 channel_label=?,comment_id=nullif(?,'')::uuid,can_send=NULL WHERE account_id=? AND channel_id=? AND thread_ts=? AND task_id=?`,
		mode, thread.Permalink, name, d.CommentID, thread.AccountID, thread.Channel, thread.Root, task).Error; err != nil {
		return err
	}
	for i := range history {
		history[i].ParentID = &d.CommentID
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&history[i]).Error; err != nil {
			return err
		}
	}
	if stopping || (mode == d.SyncMode && mode != model.SlackTwoWay) {
		return nil
	}
	return tx.Exec(`INSERT INTO support_inbound_jobs(id,kind,workspace_id,channel_account_id,payload,status,available_at)
 SELECT gen_random_uuid(),'slack_pm_delivery',t.workspace_id,l.account_id,
   json_build_object('task',l.task_id,'channel',l.channel_id,'root',l.thread_ts,'link',l.link_id,
     'mode',l.sync_mode,'created',?::boolean,'include_title',?::boolean)::text,'pending',now()
 FROM slack_task_threads l JOIN pm_tasks t ON t.id=l.task_id
 WHERE l.account_id=? AND l.channel_id=? AND l.thread_ts=? AND l.task_id=?`,
		thread.TaskCreated, thread.IncludeTaskTitle, thread.AccountID, thread.Channel, thread.Root, task).Error
}

// Only the existing bot card may be edited once sharing stops. Capture its
// timestamp before a disconnect deletes the link.
func queueStoppedSlackCard(tx *gorm.DB, account, task, id string, remove bool) error {
	return tx.Exec(`INSERT INTO support_inbound_jobs(id,kind,workspace_id,channel_account_id,payload,status,available_at)
 SELECT gen_random_uuid(),'slack_pm_delivery',t.workspace_id,l.account_id,
   json_build_object('task',l.task_id,'channel',l.channel_id,'root',l.thread_ts,'link',l.link_id,
     'stopped_card',l.card_ts)::text,'pending',now()
 FROM slack_task_threads l JOIN pm_tasks t ON t.id=l.task_id
 WHERE l.account_id=? AND l.task_id=? AND l.link_id=? AND l.sync_mode IS NOT NULL
   AND (? OR l.sync_mode<>'linked')
   AND nullif(l.card_ts,'') IS NOT NULL`,
		account, task, id, remove).Error
}

// StopTaskThread keeps the discussion and disables sharing without contacting Slack.
func (r *SlackRepository) StopTaskThread(ctx context.Context, account, task, id string) error {
	return r.changeTaskThread(ctx, account, task, id, false)
}

// RemoveTaskThread disconnects a thread while preserving its existing comments.
func (r *SlackRepository) RemoveTaskThread(ctx context.Context, account, task, id string) error {
	return r.changeTaskThread(ctx, account, task, id, true)
}

func (r *SlackRepository) changeTaskThread(ctx context.Context, account, task, id string, remove bool) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockSlackInstallation(tx, account); err != nil {
			return err
		}
		if err := queueStoppedSlackCard(tx, account, task, id, remove); err != nil {
			return err
		}
		if !remove {
			result := tx.Table("slack_task_threads").Where("account_id=? AND task_id=? AND link_id=? AND sync_mode IS NOT NULL", account, task, id).
				UpdateColumns(map[string]any{"sync_mode": model.SlackLinked, "can_send": nil})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrSlackThreadChanged
			}
			return nil
		}
		var row struct{ CommentID string }
		q := tx.Raw("DELETE FROM slack_task_threads WHERE account_id=? AND task_id=? AND link_id=? AND sync_mode IS NOT NULL RETURNING comment_id", account, task, id).Scan(&row)
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected != 1 {
			return ErrSlackThreadChanged
		}
		if row.CommentID == "" {
			return nil
		}
		return tx.Exec("UPDATE pm_comments SET slack_discussion_channel=NULL WHERE id=? AND entity_id=?", row.CommentID, task).Error
	})
}

// Recheck the link and route after the potentially slow Slack membership lookup.
func (r *SlackRepository) RecordTaskAudience(ctx context.Context, account, link string, allowed bool) (bool, error) {
	result := r.db.WithContext(ctx).Exec(`UPDATE slack_task_threads l SET can_send=?
 WHERE l.account_id=? AND l.link_id=? AND l.sync_mode='two_way' AND l.comment_id IS NOT NULL
 AND slack_allows_task_threads(l.account_id,l.channel_id)`, allowed, account, link)
	return result.RowsAffected == 1, result.Error
}
