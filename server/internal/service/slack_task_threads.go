package service

import (
	"context"
	"fmt"
	"html"
	"log/slog"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/channels/slack"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func threadInputError(message string) error { return fmt.Errorf("%w: %s", ErrChannelInvalid, message) }

func (s *SlackService) threadTask(ctx context.Context, workspace, task string, edit bool) (*model.TaskDetail, error) {
	actor := authorization.GetActor(ctx)
	if actor == nil || actor.WorkspaceID != workspace || !isUUIDString(task) || !s.authz.Can(actor, authorization.PermPMRead) || edit && !s.authz.Can(actor, authorization.PermPMEdit) {
		return nil, ErrChannelWebhookUnauthorized
	}
	allowed, err := s.authz.CanAccessModule(ctx, actor, model.ModulePM)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrChannelWebhookUnauthorized
	}
	// Avoid loading the entire task sidebar again on every thread refresh.
	row, err := s.tasks.taskRepo.GetRawByID(ctx, task)
	if err != nil {
		return nil, err
	}
	if row == nil || row.WorkspaceID != workspace || requireTeamAccess(ctx, row.TeamID) != nil {
		return nil, ErrChannelWebhookUnauthorized
	}
	s.tasks.populateTaskKey(ctx, row)
	return &model.TaskDetail{Task: *row}, nil
}

func (s *SlackService) TaskThreads(ctx context.Context, workspace, task string) (model.SlackTaskThreads, error) {
	out := model.SlackTaskThreads{Threads: []model.SlackTaskThread{}}
	if actor := authorization.GetActor(ctx); actor == nil || actor.WorkspaceID != workspace {
		return out, ErrChannelWebhookUnauthorized
	}
	a, err := s.repo.Installation(ctx, workspace)
	if err != nil || a == nil {
		return out, err
	}
	if _, err := s.threadTask(ctx, workspace, task, false); err != nil {
		return out, err
	}
	out.Connected = true
	out.Threads, err = s.repo.TaskThreads(ctx, a.ID, task)
	return out, err
}

var slackThreadPath = regexp.MustCompile(`^/archives/([CG][0-9A-Z]+)/p([0-9]{9,12})([0-9]{6})/?$`)
var slackThreadTimestamp = regexp.MustCompile(`^[0-9]{9,12}\.[0-9]{6}$`)

func parseSlackThread(raw string) (channel, root, host string, err error) {
	u, e := url.Parse(strings.TrimSpace(raw))
	invalid := threadInputError("Paste a Slack channel message or thread link.")
	if e != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || !(strings.HasSuffix(u.Hostname(), ".slack.com") || strings.HasSuffix(u.Hostname(), ".slack-gov.com") || u.Hostname() == "slack.com") {
		return "", "", "", invalid
	}
	match := slackThreadPath.FindStringSubmatch(u.EscapedPath())
	if match == nil {
		return "", "", "", invalid
	}
	root = match[2] + "." + match[3]
	if ts := u.Query().Get("thread_ts"); ts != "" {
		if !slackThreadTimestamp.MatchString(ts) {
			return "", "", "", invalid
		}
		root = ts
	}
	return match[1], root, u.Hostname(), nil
}

// The signed Slack path supplies its own user and root. Helpin requests must
// establish both independently before saving a pasted URL or enabling sync.
func (s *SlackService) SaveTaskThread(ctx context.Context, workspace, task, id string, in model.SlackTaskThreadInput) error {
	detail, err := s.threadTask(ctx, workspace, task, true)
	if err != nil {
		return err
	}
	// Editors must always be able to stop sharing, even if the bot lost access.
	if id != "" && in.Mode == model.SlackLinked && !in.ImportHistory {
		return s.stopOrRemoveTaskThread(ctx, workspace, task, id, false)
	}
	a, token, err := s.account(ctx, workspace)
	if err != nil {
		return err
	}
	actor := authorization.GetActor(ctx)
	user, err := s.repo.SlackUser(ctx, a.ID, actor.UserID)
	if err != nil {
		return err
	}
	if user == "" {
		return threadInputError("Mention @Helpin in Slack to link your account first.")
	}
	var ch, root, host string
	if id == "" {
		ch, root, host, err = parseSlackThread(in.Permalink)
		if err != nil {
			return err
		}
	} else {
		rows, err := s.repo.TaskThreads(ctx, a.ID, task)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if row.LinkID == id {
				ch, root = row.ChannelID, row.ThreadTS
				break
			}
		}
		if ch == "" {
			return repository.ErrSlackThreadChanged
		}
	}
	route, err := s.repo.EffectiveRoute(ctx, a.ID, ch)
	if err != nil {
		return err
	}
	ref := model.SlackThread{AccountID: a.ID, Channel: route.ChannelID, Root: root}
	_, err = s.setThreadMode(ctx, a, token, ref, detail, threadSettings{user: user, link: id, host: host, mode: in.Mode, history: in.ImportHistory})
	return err
}

func (s *SlackService) RemoveTaskThread(ctx context.Context, workspace, task, id string) error {
	if _, err := s.threadTask(ctx, workspace, task, true); err != nil {
		return err
	}
	return s.stopOrRemoveTaskThread(ctx, workspace, task, id, true)
}

func (s *SlackService) stopOrRemoveTaskThread(ctx context.Context, workspace, task, id string, remove bool) error {
	a, err := s.repo.Installation(ctx, workspace)
	if err != nil {
		return err
	}
	if a == nil || !isUUIDString(id) {
		return repository.ErrSlackThreadChanged
	}
	if !remove {
		return s.repo.StopTaskThread(ctx, a.ID, task, id)
	}
	return s.repo.RemoveTaskThread(ctx, a.ID, task, id)
}

type threadSettings struct {
	user, link, host, mode string
	history                bool
}

func (s *SlackService) setThreadMode(ctx context.Context, a *model.SupportChannelAccount, token string, ref model.SlackThread, detail *model.TaskDetail, opts threadSettings) (string, error) {
	mode := opts.mode
	switch mode {
	case model.SlackTwoWay, model.SlackImport:
	case model.SlackLinked:
		if opts.history {
			return "", threadInputError("Choose a sync mode to include earlier replies.")
		}
	default:
		return "", threadInputError("Select how to connect this thread.")
	}
	route, err := s.repo.EffectiveRoute(ctx, a.ID, ref.Channel)
	if err != nil {
		return "", err
	}
	if !route.AllowsTaskThreads() {
		return "", threadInputError("Choose an internal channel that isn’t used for Support.")
	}
	if ref.AccountID != a.ID || route.ChannelID != ref.Channel || !slackThreadTimestamp.MatchString(ref.Root) || strings.HasPrefix(ref.Channel, "D") {
		return "", ErrChannelInvalid
	}
	if origin, err := s.repo.SupportThreadOrigin(ctx, a, ref.Channel+":"+ref.Root); err != nil {
		return "", err
	} else if origin != nil {
		return "", threadInputError("Use the support conversation to link this thread.")
	}
	ch := route.CurrentChannelID
	var info struct{ Channel SlackChannel }
	if err := s.api.Get(ctx, token, "conversations.info", url.Values{"channel": {ch}}, &info); err != nil {
		return "", threadInputError("Invite @Helpin to this channel first.")
	}
	c := info.Channel
	if !c.internalTaskChannel(ch) {
		return "", threadInputError("Choose an internal channel that includes @Helpin.")
	}
	ok, err := s.checkChannelMembers(ctx, a, token, ch, opts.user, nil)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", threadInputError("Join the Slack channel with your linked account first.")
	}
	ref.Permalink, err = s.api.MessagePermalink(ctx, token, ch, ref.Root)
	if err != nil {
		return "", err
	}
	canonical, _ := url.Parse(ref.Permalink)
	if ref.Permalink == "" || canonical == nil || opts.host != "" && !strings.EqualFold(opts.host, canonical.Hostname()) {
		return "", threadInputError("Check the Slack workspace and message link.")
	}
	if opts.host != "" {
		ref.IncludeTaskTitle, err = s.checkPastedThread(ctx, token, ch, ref.Root, &detail.Task, opts)
		if err != nil {
			return "", err
		}
	}
	var earlier []model.PMComment
	if opts.history {
		earlier, err = s.taskThreadHistory(ctx, a, token, ch, &ref, detail)
		if err != nil {
			return "", err
		}
	}
	err = s.repo.SaveTaskThread(ctx, ref, detail.Task.ID, authorization.GetActor(ctx).UserID, c.Name, mode, opts.link, earlier)
	return mode, err
}

type slackTaskReplyPage struct {
	Messages []slack.Message
	More     bool `json:"has_more"`
	Metadata struct {
		Next string `json:"next_cursor"`
	} `json:"response_metadata"`
}

// Verify the pasted message and decide if the first confirmation needs a title.
func (s *SlackService) checkPastedThread(ctx context.Context, token, ch, root string, task *model.PMTask, opts threadSettings) (bool, error) {
	var parent struct {
		Messages []struct {
			slack.Message
			ReplyCount int `json:"reply_count"`
		}
	}
	params := url.Values{"channel": {ch}, "latest": {root}, "inclusive": {"true"}, "limit": {"1"}}
	err := s.api.Get(ctx, token, "conversations.history", params, &parent)
	if err != nil || len(parent.Messages) != 1 || parent.Messages[0].TS != root || parent.Messages[0].Root() != root {
		return false, threadInputError("Copy the link to the original message in Slack.")
	}
	msg := parent.Messages[0]
	if opts.mode != model.SlackTwoWay || s.slackMessageNamesTask(msg.Text, task) {
		return false, nil
	}
	if msg.ReplyCount == 0 || opts.history {
		// Explicit imports check each page as they read it.
		return true, nil
	}
	// Without an import, limit the optional title check to one short lookup.
	// Prefer the compact confirmation when the history is incomplete.
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	var page slackTaskReplyPage
	params = url.Values{"channel": {ch}, "ts": {root}, "limit": {"50"}}
	if err := s.api.Get(ctx, token, "conversations.replies", params, &page); err != nil {
		slog.DebugContext(ctx, "Slack thread title check unavailable", "task_id", task.ID, "error", err)
		return false, nil
	}
	if page.More || page.Metadata.Next != "" || len(page.Messages) < msg.ReplyCount+1 {
		return false, nil
	}
	for _, reply := range page.Messages {
		if s.slackMessageNamesTask(reply.Text, task) {
			return false, nil
		}
	}
	return true, nil
}

func (s *SlackService) slackMessageNamesTask(text string, task *model.PMTask) bool {
	title := strings.ToLower(feedOneLine(task.Name))
	if title == "" || strings.Contains(strings.ToLower(feedOneLine(html.UnescapeString(text))), title) {
		return true
	}
	shared := s.sharedTask(text)
	if shared.ID != "" {
		return shared.ID == task.ID
	}
	return shared.Task != "" && (strings.EqualFold(shared.Task, task.TaskKey) || shared.Task == strconv.Itoa(task.DisplayID))
}

// Explicit imports use the same member and author rules as live replies.
// Do not silently import a partial thread or make a second copy of a live reply.
func (s *SlackService) taskThreadHistory(ctx context.Context, a *model.SupportChannelAccount, token, ch string, ref *model.SlackThread, task *model.TaskDetail) ([]model.PMComment, error) {
	var comments []model.PMComment
	params := url.Values{"channel": {ch}, "ts": {ref.Root}, "limit": {"50"}}
	for range 4 {
		var page slackTaskReplyPage
		if err := s.api.Get(ctx, token, "conversations.replies", params, &page); err != nil {
			return nil, threadInputError("Slack could not provide the thread history. Try again without earlier replies.")
		}
		var timestamps []string
		for _, m := range page.Messages {
			timestamps = append(timestamps, m.TS)
			if ref.IncludeTaskTitle && s.slackMessageNamesTask(m.Text, &task.Task) {
				ref.IncludeTaskTitle = false
			}
		}
		posted, err := s.repo.TaskReplyReceipts(ctx, a.ID, ref.Channel, timestamps)
		if err != nil {
			return nil, err
		}
		for _, m := range page.Messages {
			// conversations.replies omits the enclosing channel on each message.
			m.Channel = ch
			if posted[m.TS] || !m.HumanMessage() || m.ThreadTS != ref.Root || m.TS == ref.Root || strings.TrimSpace(m.Text) == "" || s.mentionsBot(m.Text, a.Handle) {
				continue
			}
			actor, err := s.linkedActor(ctx, a, m.User)
			if err != nil {
				return nil, err
			}
			if actor == nil || !s.authz.Can(actor, authorization.PermPMEdit) || !canAccessTeam(authorization.WithActor(ctx, actor), task.Task.TeamID) {
				continue
			}
			ok, err := s.authz.CanAccessModule(ctx, actor, model.ModulePM)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
			key := a.ID + ":" + ref.Channel + ":" + m.TS
			u, _ := url.Parse(ref.Permalink)
			u.Path = "/archives/" + ch + "/p" + strings.ReplaceAll(m.TS, ".", "")
			u.RawQuery = url.Values{"thread_ts": {ref.Root}, "cid": {ch}}.Encode()
			comments = append(comments, model.PMComment{EntityType: "task", EntityID: task.Task.ID, Body: m.Text, AuthorID: actor.UserID, SlackSourceKey: &key, SlackPermalink: strPtr(u.String())})
		}
		if !page.More && page.Metadata.Next == "" {
			return comments, nil
		}
		if page.Metadata.Next == "" {
			break
		}
		params.Set("cursor", page.Metadata.Next)
	}
	return nil, threadInputError("The thread is too long to import in full. Try again without earlier replies.")
}
