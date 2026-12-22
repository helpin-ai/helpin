package service

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/channels/slack"
	"github.com/helpin-ai/helpin/server/internal/model"
)

type slackShortcutJob struct {
	Command, Requester string
	FileDraft          string             `json:",omitempty"`
	ThreadAction       *slackThreadAction `json:",omitempty"`
	Message            slack.Message
	Inbox              *inboxCreateInteraction `json:",omitempty"`
}

func (s *SlackService) acceptShortcut(ctx context.Context, v SlackAction) (any, error) {
	switch v.Callback {
	case "create_support", "create_task", "link_task":
	default:
		return nil, ErrChannelInvalid
	}
	a, err := s.channels.accounts.FindLive(ctx, "slack", v.Team.ID)
	if a == nil || err != nil {
		return nil, err
	}
	m := v.Message
	m.Type = "message"
	m.Channel = v.Channel.ID
	route, err := s.repo.EffectiveRoute(ctx, a.ID, m.Channel)
	if err != nil || route == nil {
		return map[string]any{}, err
	}
	if route.Purpose == "inbox" {
		if v.Callback != "create_support" || (!m.HumanMessage() && (m.User != a.Handle || m.ThreadTS != "" || m.TS == "")) {
			return map[string]any{}, nil
		}
		m.Channel, m.CurrentChannelID = route.ChannelID, route.CurrentChannelID
		return s.queueInboxInteraction(ctx, a, v, m, inboxCreateInteraction{Action: "shortcut"})
	}
	if !m.HumanMessage() {
		return map[string]any{}, nil
	}
	thread, err := s.repo.FeedByRoot(ctx, a.ID, route.ChannelID, firstNonEmptyString(m.ThreadTS, m.TS))
	if err != nil || thread != nil {
		return map[string]any{}, err
	}
	m.Channel, m.CurrentChannelID = route.ChannelID, route.CurrentChannelID
	if v.Callback == "link_task" {
		return s.linkView(ctx, a, v, route, m)
	}
	payload, err := json.Marshal(slackShortcutJob{Command: v.Callback, Requester: v.User.ID, Message: m})
	if err != nil {
		return nil, err
	}
	subject := model.SupportChannelSubjectKey(a.ID, m.User)
	job := model.SupportInboundJob{ID: inboundStableID("slack_shortcut:" + v.Trigger + ":" + v.Callback), Kind: "slack_shortcut", WorkspaceID: &a.WorkspaceID, ChannelAccountID: &a.ID, SubjectKey: &subject, Payload: string(payload), Status: "pending", AvailableAt: s.channels.now()}
	return map[string]any{}, s.channels.enqueueJob(ctx, &job)
}

func (s *SlackService) shortcutJob(ctx context.Context, job *model.SupportInboundJob) error {
	var payload slackShortcutJob
	if err := json.Unmarshal([]byte(job.Payload), &payload); err != nil {
		return err
	}
	a, err := s.channels.accounts.GetForWebhook(ctx, "slack", *job.ChannelAccountID)
	if a == nil || err != nil {
		return err
	}
	if payload.Inbox != nil {
		return s.processInboxInteraction(ctx, a, payload)
	}
	m := payload.Message
	route, err := s.repo.EffectiveRoute(ctx, a.ID, m.Channel)
	if err != nil || route == nil {
		return err
	}
	token, err := s.channels.decryptToken(a)
	if err != nil {
		return err
	}
	m.Channel, m.CurrentChannelID = route.ChannelID, route.CurrentChannelID
	request := m
	request.User = payload.Requester
	if payload.Command == "attach_task_files" {
		return s.applyFileAttachment(ctx, a, token, route, request, payload.FileDraft)
	}
	if payload.ThreadAction != nil {
		return s.applyThreadAction(ctx, a, token, request, *payload.ThreadAction)
	}
	if route.Purpose == "inbox" {
		return s.private(ctx, token, request, "The channel settings changed. Choose the shortcut again.")
	}
	if payload.Command == "create_support" {
		if route.Purpose == "pm" {
			return s.private(ctx, token, request, "Choose a channel configured for Support.")
		}
		return s.receiveSupport(ctx, a, token, route, m, job, true)
	}
	actor, err := s.requestingActor(ctx, a, token, payload.Requester)
	if err != nil {
		return err
	}
	if actor == nil {
		return s.promptLink(ctx, a, token, request)
	}
	ctx = authorization.WithActor(ctx, actor)
	allowed, err := s.authz.CanAccessModule(ctx, actor, model.ModulePM)
	if err != nil {
		return err
	}
	if !allowed || !s.authz.Can(actor, authorization.PermPMEdit) {
		return s.private(ctx, token, request, "You need permission to edit tasks in Helpin.")
	}
	id, err := s.referencedConversation(ctx, token, request)
	if err != nil {
		return s.private(ctx, token, request, err.Error())
	}
	if id != "" {
		return s.internalSupportAnswer(ctx, a, token, route, request, actor, id, true)
	}
	conv, err := s.repo.SupportThread(ctx, a, m.Channel+":"+m.Root())
	if err != nil {
		return err
	}
	if conv == nil {
		return s.offerDraft(ctx, a, token, route, request, actor, nil)
	}
	return s.internalSupportAnswer(ctx, a, token, route, request, actor, conv.ID, true)
}

func slackCommand(text string) string {
	fields := strings.Fields(strings.ToLower(text))
	if len(fields) > 0 && strings.HasPrefix(fields[0], "<@") {
		fields = fields[1:]
	}
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func (s *SlackService) linkView(ctx context.Context, a *model.SupportChannelAccount, v SlackAction, route *model.SlackRoute, m slack.Message) (any, error) {
	token, err := s.channels.decryptToken(a)
	if err != nil {
		return nil, err
	}
	actor, err := s.requestingActor(ctx, a, token, v.User.ID)
	if err != nil {
		return nil, err
	}
	if actor == nil {
		m.User = v.User.ID
		return map[string]any{}, s.promptLink(ctx, a, token, m)
	}
	meta, err := json.Marshal(model.SlackThread{AccountID: a.ID, Channel: route.ChannelID, Root: m.Root()})
	if err != nil {
		return nil, err
	}
	allowSync := route.AllowsTaskThreads()
	if allowSync {
		support, err := s.repo.SupportThreadOrigin(ctx, a, route.ChannelID+":"+m.Root())
		if err != nil {
			return nil, err
		}
		allowSync = support == nil
	}
	view := threadLinkView(string(meta), inputBlock("key", "Task title, key or Helpin link", "", false), allowSync, "")
	return map[string]any{}, s.api.Call(ctx, token, "views.open", map[string]any{"trigger_id": v.Trigger, "view": view}, nil)
}

func (s *SlackService) submitLink(ctx context.Context, v SlackAction) (any, error) {
	invalid := func(message string) (any, error) {
		field := "key"
		if _, ok := v.View.State.Values["match"]; ok {
			field = "match"
		}
		return map[string]any{"response_action": "errors", "errors": map[string]string{field: message}}, nil
	}
	var thread model.SlackThread
	if err := json.Unmarshal([]byte(v.View.Metadata), &thread); err != nil {
		return nil, ErrChannelInvalid
	}
	a, err := s.channels.accounts.FindLive(ctx, "slack", v.Team.ID)
	if err != nil {
		return nil, err
	}
	if a == nil || a.ID != thread.AccountID {
		return invalid("This installation is unavailable.")
	}
	actor, err := s.linkedActor(ctx, a, v.User.ID)
	if err != nil {
		return nil, err
	}
	if actor == nil || !s.authz.Can(actor, authorization.PermPMEdit) {
		return invalid("You need permission to edit tasks.")
	}
	ctx = authorization.WithActor(ctx, actor)
	pm, err := s.authz.CanAccessModule(ctx, actor, model.ModulePM)
	if err != nil {
		return nil, err
	}
	if !pm {
		return invalid("Project management is unavailable.")
	}
	route, err := s.repo.EffectiveRoute(ctx, a.ID, thread.Channel)
	if err != nil {
		return nil, err
	}
	if route == nil || route.Purpose == "inbox" {
		return invalid("This channel is no longer connected.")
	}
	c, err := s.repo.SupportThread(ctx, a, thread.Channel+":"+thread.Root)
	if err != nil {
		return nil, err
	}
	allowSync := c == nil && route.AllowsTaskThreads()
	mode := v.View.State.Values["mode"]["value"].Selected.Value
	if !allowSync && mode != "" && mode != model.SlackLinked {
		return invalid("This thread is reserved for Support. Choose another thread to sync task replies.")
	}
	task, next, err := s.resolveLinkSelection(ctx, a, v, allowSync)
	if err != nil || next != nil {
		return next, err
	}
	if task == nil {
		return invalid("No accessible tasks matched. Try a different title, key or Helpin link.")
	}
	token, err := s.channels.decryptToken(a)
	if err != nil {
		return nil, err
	}
	if allowSync {
		d, err := s.repo.Discussion(ctx, a.ID, thread.Channel, thread.Root)
		if err != nil {
			return nil, err
		}
		if d.TaskID != "" && d.TaskID != task.Task.ID {
			return invalid("This thread is already linked to a different task.")
		}
		if mode == "" {
			mode = model.SlackLinked
		}
		mode, err = s.setThreadMode(ctx, a, token, thread, task, threadSettings{user: v.User.ID, link: d.LinkID, mode: mode})
		if err != nil {
			return invalid(threadFailure(err))
		}
		return s.taskReviewReceipt(ctx, a.WorkspaceID, task.Task.ID, task.Task.TaskKey, threadReceipt(mode)), nil
	}
	ctx = model.WithSlackSource(ctx, s.sourceURL(ctx, token, route.CurrentChannelID, thread.Root))
	if c == nil {
		current, err := s.repo.ThreadTask(ctx, a.ID, thread.Channel, thread.Root)
		if err != nil {
			return nil, err
		}
		if current != "" && current != task.Task.ID {
			return invalid("This thread is already linked to a different task.")
		}
		if current == "" {
			if err := s.repo.LinkTask(ctx, thread, task.Task.ID, actor.UserID); err != nil {
				return nil, err
			}
		}
	} else {
		allowed, err := s.authz.CanAccessModule(ctx, actor, model.ModuleSupport)
		if err != nil {
			return nil, err
		}
		if !allowed || !s.authz.Can(actor, authorization.PermSupportEdit) {
			return invalid("You need permission to edit this support conversation.")
		}
		if err = s.channels.inbox.LinkConversationTask(ctx, a.WorkspaceID, c.ID, task.Task.ID, actor.UserID); err != nil {
			return invalid("The conversation or task is unavailable.")
		}
	}
	return s.taskReviewReceipt(ctx, a.WorkspaceID, task.Task.ID, task.Task.TaskKey, "Task linked"), nil
}
