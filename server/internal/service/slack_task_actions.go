package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/channels/slack"
	"github.com/helpin-ai/helpin/server/internal/linkpreview"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

var sharedSlackURL = regexp.MustCompile(`https?://[^<>|\s]+`)

// Resolve the same URLs as Helpin's existing preview without replacing the
// unfurl. Ambiguous messages and links to other installations get no prompt.
func (s *SlackService) sharedTask(text string) linkpreview.Target {
	if s.appURL == "" || !strings.Contains(text, "/w/") {
		return linkpreview.Target{}
	}
	base, err := url.Parse(s.appURL)
	if err != nil || base.Host == "" {
		return linkpreview.Target{}
	}
	var found linkpreview.Target
	for _, raw := range sharedSlackURL.FindAllString(text, -1) {
		u, e := url.Parse(strings.TrimRight(strings.ReplaceAll(raw, "&amp;", "&"), ".,;!)"))
		if e != nil || u.User != nil || !strings.EqualFold(u.Host, base.Host) || u.Scheme != base.Scheme {
			continue
		}
		path, ok := strings.CutPrefix(u.Path, strings.TrimSuffix(base.Path, "/")+"/")
		if !ok {
			continue
		}
		t := linkpreview.Resolve("/"+path, u.RawQuery)
		if t.Kind != "task" || t.Slug == "" || t.ID == "" && t.Task == "" {
			continue
		}
		if found.Kind != "" && (found.ID != t.ID || found.Task != t.Task || found.Slug != t.Slug) {
			return linkpreview.Target{}
		}
		found = t
	}
	return found
}

func (s *SlackService) resolveSharedTask(ctx context.Context, a *model.SupportChannelAccount, t linkpreview.Target) (*model.TaskDetail, error) {
	ws, err := s.tasks.workspaceRepo.GetByID(ctx, a.WorkspaceID)
	if err != nil || ws == nil || ws.Slug != t.Slug {
		return nil, err
	}
	if t.ID != "" {
		return s.threadTask(ctx, a.WorkspaceID, t.ID, false)
	}
	display := t.Task
	if key, number, ok := strings.Cut(display, "-"); ok {
		if !strings.EqualFold(ws.WorkspaceKey, key) {
			return nil, nil
		}
		display = number
	}
	n, err := strconv.Atoi(display)
	if err != nil || n <= 0 {
		return nil, nil
	}
	return s.tasks.GetByDisplayID(ctx, a.WorkspaceID, n)
}

type slackThreadAction struct {
	Account, Channel, Root, Task, User, Link, Mode string
	Issued                                         int64
}

// Top-level ephemeral messages must omit thread_ts until a thread exists.
func (s *SlackService) taskPrompt(ctx context.Context, token string, m slack.Message, text string, blocks ...any) error {
	p := map[string]any{"channel": m.Destination(), "user": m.User, "text": text, "mrkdwn": false}
	if m.ThreadTS != "" && m.ThreadTS != m.TS {
		p["thread_ts"] = m.ThreadTS
	}
	if len(blocks) > 0 {
		p["blocks"] = blocks
	}
	return s.api.Call(ctx, token, "chat.postEphemeral", p, nil)
}

func (s *SlackService) threadActionButton(a *model.SupportChannelAccount, m slack.Message, task, link, mode, label string) (map[string]any, error) {
	data, err := json.Marshal(slackThreadAction{Account: a.ID, Channel: m.Channel, Root: m.Root(), Task: task, User: m.User, Link: link, Mode: mode, Issued: s.channels.now().Unix()})
	if err != nil {
		return nil, err
	}
	return map[string]any{"type": "button", "text": slackText(label), "action_id": "task_thread_" + mode, "value": string(data)}, nil
}

func (s *SlackService) confirmThreadSync(ctx context.Context, a *model.SupportChannelAccount, token string, m slack.Message, task *model.TaskDetail, link string) error {
	button, err := s.threadActionButton(a, m, task.Task.ID, link, model.SlackTwoWay, "Enable two-way sync")
	if err != nil {
		return err
	}
	text := task.Task.TaskKey + " · " + slackSyncNotice
	return s.taskPrompt(ctx, token, m, text, map[string]any{"type": "section", "text": slackText(text)}, slackButtons(button))
}

func (s *SlackService) offerThreadActions(ctx context.Context, a *model.SupportChannelAccount, token string, route *model.SlackRoute, m slack.Message, t linkpreview.Target) error {
	actor, err := s.linkedActor(ctx, a, m.User)
	if err != nil || actor == nil {
		return err
	}
	allowed, err := s.authz.CanAccessModule(ctx, actor, model.ModulePM)
	if err != nil || !allowed || !s.authz.Can(actor, authorization.PermPMRead) {
		return err
	}
	ctx = authorization.WithActor(ctx, actor)
	task, err := s.resolveSharedTask(ctx, a, t)
	if err != nil || task == nil || task.Task.WorkspaceID != a.WorkspaceID {
		return nil
	}
	d, err := s.repo.Discussion(ctx, a.ID, m.Channel, m.Root())
	if err != nil || d.TaskID != "" && d.TaskID != task.Task.ID {
		return err
	}
	var info struct{ Channel SlackChannel }
	if err := s.api.Get(ctx, token, "conversations.info", url.Values{"channel": {m.Destination()}}, &info); err != nil {
		return err
	}
	c := info.Channel
	if !c.internalTaskChannel(m.Destination()) {
		return nil
	}
	taskURL := s.appURL + "/w/" + url.PathEscape(t.Slug) + "/pm/tasks/" + task.Task.ID
	buttons := []any{map[string]any{"type": "button", "text": slackText("Open task"), "action_id": "open_task", "url": taskURL}}
	if d.CommentID != "" {
		buttons = append(buttons, map[string]any{"type": "button", "text": slackText("View discussion"), "action_id": "open_task_discussion", "url": taskURL + "#comment-" + d.CommentID})
	}
	add := func(mode, label string) error {
		button, err := s.threadActionButton(a, m, task.Task.ID, d.LinkID, mode, label)
		if err != nil {
			return err
		}
		if mode == model.SlackTwoWay || mode == model.SlackImport {
			notice := "Task viewers can read new replies from linked task editors."
			if mode == model.SlackTwoWay {
				notice += " " + slackSyncNotice
			}
			button["confirm"] = map[string]any{"title": slackText(label + "?"), "text": slackText(notice), "confirm": slackText(label), "deny": slackText("Cancel")}
		}
		buttons = append(buttons, button)
		return nil
	}
	if s.authz.Can(actor, authorization.PermPMEdit) {
		if route.AllowsTaskThreads() {
			if d.SyncMode != model.SlackTwoWay {
				if err := add(model.SlackTwoWay, "Sync thread"); err != nil {
					return err
				}
			}
			if d.SyncMode != model.SlackImport && d.SyncMode != model.SlackTwoWay {
				if err := add(model.SlackImport, "Import new replies"); err != nil {
					return err
				}
			}
		}
		if d.TaskID == "" {
			if err := add(model.SlackLinked, "Link only"); err != nil {
				return err
			}
		} else if d.SyncMode == model.SlackImport || d.SyncMode == model.SlackTwoWay {
			if err := add(model.SlackLinked, "Stop syncing"); err != nil {
				return err
			}
		}
	}
	if len(buttons) == 1 {
		return nil
	}
	label := task.Task.TaskKey + " · " + task.Task.Name
	contextLabel := truncate(label, 180)
	if d.TaskID == "" {
		contextLabel += "\n" + slackLinkNotice
	}
	return s.taskPrompt(ctx, token, m, label, map[string]any{"type": "context", "elements": []any{slackText(contextLabel)}}, slackButtons(buttons...))
}

func (s *SlackService) queueThreadAction(ctx context.Context, v SlackAction) (any, error) {
	var p slackThreadAction
	if json.Unmarshal([]byte(v.Actions[0].Value), &p) != nil || v.Actions[0].ID != "task_thread_"+p.Mode || p.User != v.User.ID || v.Trigger == "" || !slackThreadTimestamp.MatchString(p.Root) {
		return nil, ErrChannelInvalid
	}
	a, err := s.channels.accounts.FindLive(ctx, "slack", v.Team.ID)
	if err != nil || a == nil || a.ID != p.Account {
		return nil, err
	}
	route, err := s.repo.EffectiveRoute(ctx, a.ID, v.Channel.ID)
	if err != nil || route == nil || route.ChannelID != p.Channel {
		return nil, err
	}
	m := slack.Message{Channel: p.Channel, TS: p.Root, User: p.User, Type: "message"}
	payload, err := json.Marshal(slackShortcutJob{Command: "task_thread", Requester: p.User, Message: m, ThreadAction: &p})
	if err != nil {
		return nil, err
	}
	subject := model.SupportChannelSubjectKey(a.ID, p.User)
	job := model.SupportInboundJob{ID: inboundStableID("slack-task-action:" + a.ID + ":" + v.Trigger), Kind: "slack_shortcut", WorkspaceID: &a.WorkspaceID, ChannelAccountID: &a.ID, SubjectKey: &subject, Payload: string(payload), Status: "pending", AvailableAt: s.channels.now()}
	return map[string]any{}, s.channels.enqueueJob(ctx, &job)
}

func (s *SlackService) applyThreadAction(ctx context.Context, a *model.SupportChannelAccount, token string, m slack.Message, p slackThreadAction) error {
	actor, err := s.linkedActor(ctx, a, m.User)
	if err != nil {
		return err
	}
	if actor == nil || p.Account != a.ID || p.User != m.User || p.Channel != m.Channel || p.Root != m.Root() || s.channels.now().Sub(time.Unix(p.Issued, 0)) > 24*time.Hour {
		return s.taskPrompt(ctx, token, m, "Share the task again to get fresh actions.")
	}
	ctx = authorization.WithActor(ctx, actor)
	task, err := s.threadTask(ctx, a.WorkspaceID, p.Task, true)
	if err != nil {
		return s.taskPrompt(ctx, token, m, "You need permission to edit this task.")
	}
	return s.changeThreadFromSlack(ctx, a, token, m, task, p.Link, p.Mode)
}

func (s *SlackService) changeThreadFromSlack(ctx context.Context, a *model.SupportChannelAccount, token string, m slack.Message, task *model.TaskDetail, link, mode string) error {
	ref := model.SlackThread{AccountID: a.ID, Channel: m.Channel, Root: m.Root()}
	mode, err := s.setThreadMode(ctx, a, token, ref, task, threadSettings{user: m.User, link: link, mode: mode})
	if errors.Is(err, repository.ErrSlackThreadChanged) {
		return s.taskPrompt(ctx, token, m, "This thread is already linked or has changed. Check its settings in Helpin.")
	}
	if errors.Is(err, ErrChannelInvalid) {
		return s.taskPrompt(ctx, token, m, strings.TrimPrefix(err.Error(), ErrChannelInvalid.Error()+": "))
	}
	if err != nil {
		return err
	}
	// The shared card confirms the change. Keep the optional upgrade private
	// and bind it to this link so it cannot change a replacement.
	if mode == model.SlackLinked && link == "" {
		d, err := s.repo.Discussion(ctx, a.ID, ref.Channel, ref.Root)
		if err != nil || d.TaskID != task.Task.ID || d.SyncMode != model.SlackLinked {
			return err
		}
		return s.confirmThreadSync(ctx, a, token, m, task, d.LinkID)
	}
	return nil
}

func threadFailure(err error) string {
	if errors.Is(err, ErrChannelInvalid) {
		return strings.TrimPrefix(err.Error(), ErrChannelInvalid.Error()+": ")
	}
	if errors.Is(err, repository.ErrSlackThreadChanged) {
		return "The thread changed. Check its link in Helpin."
	}
	return "Could not verify the Slack channel. Try again."
}

func threadReceipt(mode string) string {
	switch mode {
	case model.SlackTwoWay:
		return "Two-way sync enabled"
	case model.SlackImport:
		return "Importing new replies"
	default:
		return "Linked without sync"
	}
}
