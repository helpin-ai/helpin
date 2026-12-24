package service

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/channels/slack"
	"github.com/helpin-ai/helpin/server/internal/model"
)

func (s *SlackService) searchThreadTasks(ctx context.Context, a *model.SupportChannelAccount, query string, limit int) ([]model.BoardTask, error) {
	q := strings.TrimSpace(query)
	if len([]rune(q)) < 2 || len(q) > 240 {
		return nil, nil
	}
	tasks, _, err := s.tasks.ListSummary(ctx, a.WorkspaceID, model.PMTaskFilters{Search: &q}, model.PMPagination{Page: 1, PerPage: limit})
	return tasks, err
}

const slackLinkNotice = "Anyone who can read this thread will see the task key and sharing mode."
const slackSyncNotice = "With two-way sync, channel readers can see the title, status, priority, type, severity, due date, blocked status and replies here, even without a Helpin account. Updates show who made them. Other task comments stay in Helpin."

func threadLinkView(meta string, choose any, pm bool, mode string) map[string]any {
	blocks := []any{choose}
	if pm {
		if mode == "" {
			mode = model.SlackLinked
		}
		var opts []map[string]any
		for _, choice := range [][2]string{{model.SlackTwoWay, "Two-way sync"}, {model.SlackImport, "Import new Slack replies"}, {model.SlackLinked, "Link only"}} {
			opts = append(opts, map[string]any{"text": slackText(choice[1]), "value": choice[0]})
		}
		blocks = append(blocks, selectBlock("mode", "Thread sharing", opts, mode, false),
			map[string]any{"type": "context", "elements": []any{slackText(slackLinkNotice + " " + slackSyncNotice)}})
	}
	return map[string]any{"type": "modal", "callback_id": "helpin_link_task", "private_metadata": meta, "title": slackText("Link task"), "submit": slackText("Continue"), "close": slackText("Cancel"), "blocks": blocks}
}

// Search is a second modal step, so existing Slack installations need no
// new options endpoint. Always resolve the selection again as the submitter.
func (s *SlackService) resolveLinkSelection(ctx context.Context, a *model.SupportChannelAccount, v SlackAction, pm bool) (*model.TaskDetail, any, error) {
	field := v.View.State.Values["key"]["value"]
	query := strings.TrimSpace(field.Value)
	var task *model.TaskDetail
	var err error
	switch {
	case v.View.State.Values["match"]["value"].Selected.Value != "":
		task, err = s.threadTask(ctx, a.WorkspaceID, v.View.State.Values["match"]["value"].Selected.Value, true)
	case s.sharedTask(query).Kind == "task":
		task, err = s.resolveSharedTask(ctx, a, s.sharedTask(query))
	case slackTaskKey.FindString(query) == query && query != "":
		match := slackTaskKey.FindStringSubmatch(query)
		if strings.EqualFold(match[1], s.tasks.GetWorkspaceKey(ctx, a.WorkspaceID)) {
			id, e := strconv.Atoi(match[2])
			if e == nil {
				task, err = s.tasks.GetByDisplayID(ctx, a.WorkspaceID, id)
			}
		}
	default:
		tasks, e := s.searchThreadTasks(ctx, a, query, 25)
		if e != nil {
			return nil, nil, e
		}
		if len(tasks) > 0 {
			var options []map[string]any
			for _, item := range tasks {
				options = append(options, map[string]any{"text": slackText(truncate(item.TaskKey+" · "+item.Name, 75)), "value": item.ID})
			}
			choose := selectBlock("match", "Matching tasks", options, "", false)
			view := threadLinkView(v.View.Metadata, choose, pm, v.View.State.Values["mode"]["value"].Selected.Value)
			view["submit"] = slackText("Link")
			return nil, map[string]any{"response_action": "update", "view": view}, nil
		}
	}
	if err != nil || task == nil || task.Task.WorkspaceID != a.WorkspaceID {
		return nil, nil, nil
	}
	return task, nil, nil
}

var slackLinkByName = regexp.MustCompile(`(?i)^link\s+(?:(?:this(?: thread)?|thread)\s+to\s+)?(?:the\s+)?(.+)$`)

func (s *SlackService) offerThreadMatches(ctx context.Context, a *model.SupportChannelAccount, token string, m slack.Message) error {
	q := slackLinkByName.FindStringSubmatch(strings.TrimSpace(strings.TrimPrefix(m.Text, "<@"+a.Handle+">")))
	if len(q) < 2 {
		return s.taskPrompt(ctx, token, m, "Include a task key, link or title.")
	}
	tasks, err := s.searchThreadTasks(ctx, a, q[1], 5)
	if err != nil {
		return err
	}
	if len(tasks) == 0 {
		return s.taskPrompt(ctx, token, m, "No matching tasks. Try a shorter title or a task key.")
	}
	blocks := []any{map[string]any{"type": "section", "text": slackText("Choose a task to link. " + slackLinkNotice + " Replies stay in Slack until you enable sync.")}}
	for _, item := range tasks {
		data, err := json.Marshal(slackThreadAction{Account: a.ID, Channel: m.Channel, Root: m.Root(), Task: item.ID, User: m.User, Mode: model.SlackLinked, Issued: s.channels.now().Unix()})
		if err != nil {
			return err
		}
		blocks = append(blocks, map[string]any{"type": "section", "text": slackText(truncate(item.TaskKey+" · "+item.Name, 180)), "accessory": map[string]any{"type": "button", "text": slackText("Link"), "action_id": "task_thread_linked", "value": string(data)}})
	}
	return s.taskPrompt(ctx, token, m, "Choose a task to link", blocks...)
}
