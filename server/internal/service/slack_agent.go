package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/channels/slack"
	"github.com/helpin-ai/helpin/server/internal/model"
)

type slackAskAgent interface {
	SendMessage(context.Context, string, string, string, model.SendDockChatMessageRequest) (*model.DockChatDetail, error)
}

const SlackAgentReplyJob = "slack_agent_reply"

var errSlackAgentPending = errors.New("waiting for Slack agent answer")

func slackDirect(m slack.Message) bool {
	return m.Type == "message" && m.ChannelType == "im" && strings.HasPrefix(m.Channel, "D")
}

var slackDraftObject = regexp.MustCompile(`(?i)\b(tasks?|bugs?|docs?|documents?|articles?|runbooks?|guides?)\b`)
var slackDocURL = regexp.MustCompile(`(?:helpin://documents/|/docs/documents/)[a-fA-F0-9-]{36}\b`)
var slackDocDeepLink = regexp.MustCompile(`helpin://documents/([a-fA-F0-9-]{36})\b`)

func slackDraftRequest(text, handle string) bool {
	q := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(text, "<@"+handle+">", "")))
	object := slackDraftObject.FindString(q)
	if object != "" && !strings.HasPrefix(object, "task") && !strings.HasPrefix(object, "bug") {
		return false
	}
	return (strings.HasPrefix(q, "create ") || strings.HasPrefix(q, "draft ") || strings.HasPrefix(q, "make ") || strings.HasPrefix(q, "file ")) && (strings.Contains(q, "task") || strings.Contains(q, "bug"))
}

func slackHelp(text, handle string) bool {
	q := strings.ToLower(strings.Trim(strings.TrimSpace(strings.ReplaceAll(text, "<@"+handle+">", "")), " ?!."))
	return q == "" || q == "help" || q == "what can you do" || q == "how can you help"
}

type slackAccess struct {
	PM, PMEdit                  bool
	Support, SupportEdit        bool
	Docs, DocsEdit, DocsPublish bool
}

func slackMemberAccess(ctx context.Context, authz *authorization.AuthzService, actor *authorization.Actor) (slackAccess, error) {
	modules, err := authz.AccessibleModules(ctx, actor)
	if err != nil {
		return slackAccess{}, err
	}
	pm := slices.Contains(modules, model.ModulePM) && authz.Can(actor, authorization.PermPMRead)
	support := slices.Contains(modules, model.ModuleSupport) && authz.Can(actor, authorization.PermSupportRead)
	docs := slices.Contains(modules, model.ModuleDocs) && authz.Can(actor, authorization.PermDocsRead)
	return slackAccess{
		PM:          pm,
		PMEdit:      pm && authz.Can(actor, authorization.PermPMEdit),
		Support:     support,
		SupportEdit: support && authz.Can(actor, authorization.PermSupportEdit),
		Docs:        docs,
		DocsEdit:    docs && authz.Can(actor, authorization.PermDocsEdit),
		DocsPublish: docs && authz.Can(actor, authorization.PermDocsPublish),
	}, nil
}

func (access slackAccess) chatID(account string, m slack.Message, actor *authorization.Actor) string {
	teams := actor.TeamIDs()
	sort.Strings(teams)
	// The role already captures edit and publish permissions. Keep existing
	// Slack threads when Docs is available and isolate history if it is disabled.
	key := fmt.Sprintf("slack-chat:%s:%s:%s:%s:%s:%s:%s:%t:%t", account, m.Channel, m.Root(), actor.UserID, actor.WorkspaceMemberID, actor.Role, strings.Join(teams, ","), access.PM, access.Support)
	if !access.Docs {
		key += ":without-docs"
	}
	return inboundStableID(key)
}

func (access slackAccess) help(ai bool) string {
	if access == (slackAccess{}) {
		return "Ask your Helpin admin for access to tasks, support or docs."
	}
	if !ai && !access.PM && !access.Support {
		return "To use docs in Slack, ask your Helpin admin to turn on AI replies."
	}

	var lines []string
	if access.PM {
		tasks := "Send a task key like ENG-123 or a task link to check its status, owner and due date."
		if ai {
			tasks = "“Which tasks are blocked on my team?”"
			if access.PMEdit {
				tasks += " or “Assign ENG-123 to me.”"
			}
		}
		lines = append(lines, "• *Tasks* · "+tasks)
	}
	if access.PMEdit {
		sources := "a thread"
		switch {
		case ai && access.SupportEdit:
			sources = "a thread, support ticket, screenshot or screen recording"
		case ai:
			sources = "a thread, screenshot or screen recording"
		case access.SupportEdit:
			sources = "a thread or support ticket"
		}
		lines = append(lines,
			"• *Create* · Turn "+sources+" into a task or bug.",
			"• *Threads* · Share a task link in a channel. Link only, import new replies or sync both ways.",
		)
	}
	switch {
	case ai && access.PMEdit:
		lines = append(lines, "• *Files* · “Summarize this PDF” or “Attach these files to ENG-123.”")
	case ai:
		lines = append(lines, "• *Files* · Ask me to summarize a PDF or explain a screenshot or screen recording.")
	case access.PMEdit:
		lines = append(lines, "• *Files* · “Attach these files to ENG-123.”")
	}
	if access.Support {
		tickets := "Send a ticket link to check its status."
		switch {
		case access.SupportEdit && ai:
			tickets = "Create, summarize, assign, prioritize or resolve tickets."
		case access.SupportEdit:
			tickets = "Create, assign or resolve tickets in connected channels."
		case ai:
			tickets = "Send a ticket link and ask “What did the customer report?”"
		}
		lines = append(lines, "• *Support* · "+tickets)
		if access.SupportEdit {
			lines = append(lines, "• *Inbox channels* · Thread replies are internal notes. Use *Reply* to message customers.")
		}
	}
	if access.Docs && ai {
		action := "Find"
		switch {
		case access.DocsEdit && access.DocsPublish:
			action = "Find, draft, edit or publish"
		case access.DocsEdit:
			action = "Find, draft or edit"
		case access.DocsPublish:
			action = "Find or publish"
		}
		lines = append(lines, "• *Docs* · "+action+" docs and Help Center articles.")
	}
	return "DM me or mention @Helpin in a channel. Tag me again for follow-ups in the thread.\n\n" + strings.Join(lines, "\n")
}

const slackWelcomeTitle = "👋 *Welcome to Helpin!*\n"

func slackUnlinkedWelcome(ai bool) string {
	preview := slackAccess{
		PM: true, PMEdit: true,
		Support: true, SupportEdit: true,
		Docs: true, DocsEdit: true, DocsPublish: true,
	}
	return slackWelcomeTitle + preview.help(ai) + "\n\nSend your first request here to link your account. Features depend on your Helpin access."
}

func (s *SlackService) welcome(ctx context.Context, a *model.SupportChannelAccount, token string, m slack.Message) error {
	actor, err := s.requestingActor(ctx, a, token, m.User)
	if err != nil {
		return err
	}
	if actor == nil {
		return s.sendPrivate(ctx, token, m, slackUnlinkedWelcome(!a.AIRepliesDisabled), true)
	}
	access, err := slackMemberAccess(ctx, s.authz, actor)
	if err != nil {
		return err
	}
	message := slackWelcomeTitle + access.help(!a.AIRepliesDisabled)
	message += "\n\nChoose Slack alerts in Helpin under *Notifications → Workspace*."
	if access.PMEdit {
		message += s.personalReplyHint(ctx, a, actor.UserID)
	}
	return s.sendPrivate(ctx, token, m, message, true)
}

func isSlackDockRun(run *model.AgentRun) bool {
	if run == nil || run.DockChatID == nil || run.TargetType != "workspace" || run.TargetID != run.WorkspaceID {
		return false
	}
	var input model.AgentRunInputPayload
	if json.Unmarshal(run.Input, &input) != nil || input.ExecutionEnabled || len(input.AllowedTools) == 0 {
		return false
	}
	return isSlackDockTrigger(input.Trigger, run.DockChatID)
}

func isSlackDockTrigger(trigger *model.AgentRunTriggerContext, chatID *string) bool {
	if chatID == nil || *chatID == "" || trigger == nil || trigger.TriggerType != dockChatTriggerType {
		return false
	}
	var c struct {
		SlackThread bool   `json:"slack_thread"`
		ChatID      string `json:"dock_chat_id"`
	}
	return json.Unmarshal(trigger.Context, &c) == nil && c.SlackThread && c.ChatID == *chatID
}

var slackPMReadTools = []string{"list_workspace_members", "list_tasks", "get_task", "get_task_context", "list_task_attachments", "read_task_attachment", "analyze_task_attachment", "list_task_checklist", "list_epics", "get_epic", "list_epic_tasks", "list_sprints", "list_sprint_tasks", "list_workspace_teams", "list_team_workflows_with_stages"}

var slackPMWriteTools = []string{"update_task", "update_task_state"}
var slackSupportWriteTools = []string{"assign_support_conversation", "set_support_conversation_status", "set_support_conversation_priority"}

var slackDocsReadTools = []string{"list_spaces", "list_collections", "search_documents", "read_document", "get_document_blocks"}

const slackPublishDocumentTool = "publish_document_from_slack"

var slackDocsWriteTools = []string{"create_document", "edit_document", slackPublishDocumentTool}

func (access slackAccess) allowsDocsTool(tool string) bool {
	if tool == "publish_document" || tool == slackPublishDocumentTool {
		return access.DocsPublish
	}
	return (access.Docs && slices.Contains(slackDocsReadTools, tool)) || (access.DocsEdit && slices.Contains(slackDocsWriteTools, tool))
}

func slackRuntimeTools() []string {
	return appendPresetTools(slackPMReadTools, slackPMWriteTools, safeSupportDiscoveryToolAliases, slackSupportWriteTools, slackDocsReadTools, slackDocsWriteTools)
}

func (s *DockChatService) slackAgentTools(ctx context.Context, chat *model.DockChat, userID string, agent *model.Agent) ([]string, error) {
	actor, err := s.authz.ResolveActor(ctx, chat.WorkspaceID, userID)
	if err != nil {
		return nil, err
	}
	access, err := slackMemberAccess(ctx, s.authz, actor)
	if err != nil {
		return nil, err
	}
	projection := *agent
	projection.AllowedTools = mustJSONStringSlice(appendPresetTools(parseJSONStringSlice(agent.AllowedTools), slackSupportWriteTools, slackDocsReadTools, slackDocsWriteTools))
	scoped, err := s.scopedChatTools(ctx, chat.WorkspaceID, userID, &projection)
	if err != nil {
		return nil, err
	}
	var allowed []string
	for _, tool := range scoped {
		pm := access.PM && (slices.Contains(slackPMReadTools, tool) || (s.authz.Can(actor, authorization.PermPMEdit) && slices.Contains(slackPMWriteTools, tool)))
		support := access.Support && (slices.Contains(safeSupportDiscoveryToolAliases, tool) || (s.authz.Can(actor, authorization.PermSupportEdit) && slices.Contains(slackSupportWriteTools, tool)))
		if pm || support || access.allowsDocsTool(tool) {
			allowed = append(allowed, tool)
		}
	}
	if len(allowed) == 0 {
		return nil, errors.New("no permitted Slack agent tools")
	}
	return allowed, nil
}

func (s *SlackService) directAgent(ctx context.Context, a *model.SupportChannelAccount, token string, m slack.Message) error {
	actor, err := s.requestingActor(ctx, a, token, m.User)
	if err != nil {
		return err
	}
	if actor == nil {
		if slackHelp(m.Text, a.Handle) {
			return s.sendPrivate(ctx, token, m, slackUnlinkedWelcome(!a.AIRepliesDisabled), true)
		}
		return s.promptLink(ctx, a, token, m)
	}
	if strings.EqualFold(strings.TrimSpace(m.Text), "link account") {
		return s.sendPrivate(ctx, token, m, "Your account is linked. Open Notifications → Workspace in Helpin to choose your Slack direct messages."+s.personalReplyHint(ctx, a, actor.UserID), true)
	}
	ctx = authorization.WithActor(ctx, actor)
	route := &model.SlackRoute{Purpose: "pm", ChannelID: m.Channel, CurrentChannelID: m.Channel}

	if len(m.Files) > 0 || !slackHelp(m.Text, a.Handle) && (m.ThreadTS != "" || slackSupportLink.MatchString(m.Text) || slackTaskLink.MatchString(m.Text) || slackTaskKey.MatchString(m.Text)) {
		return s.processPM(ctx, a, token, route, m)
	}
	if slackDraftRequest(m.Text, a.Handle) {
		return s.offerDraft(ctx, a, token, route, m, actor, nil)
	}
	return s.agentQuestion(ctx, a, token, route, m, actor)
}

type slackAgentResult struct {
	Message                slack.Message
	ChatID, UserID, TurnID string
	NativeProgress         bool
	Files                  bool `json:",omitempty"`
	ProgressTS             string
	LastPhase              string
	Records                []slackRecord `json:",omitempty"`
}

type slackRecord struct{ Kind, ID, Label, URL string }

// Keep source metadata on this turn. The registered Slack agent is shared by
// many workspaces, and the same user may be in several channels at once.
func slackTurnContext(m slack.Message, label string) map[string]any {
	source := map[string]any{
		"source":                  "slack",
		"slack_conversation_type": "channel",
		"slack_thread_reply":      m.ThreadTS != "" && m.ThreadTS != m.TS,
	}
	if slackDirect(m) {
		source["slack_conversation_type"] = "dm"
	} else if name := strings.TrimPrefix(strings.TrimSpace(label), "#"); name != "" {
		source["slack_channel_label"] = "#" + name
	}
	return source
}

func (s *SlackService) agentQuestion(ctx context.Context, a *model.SupportChannelAccount, token string, route *model.SlackRoute, m slack.Message, actor *authorization.Actor, records ...slackRecord) error {
	access, err := slackMemberAccess(ctx, s.authz, actor)
	if err != nil {
		return err
	}
	if slackHelp(m.Text, a.Handle) || access == (slackAccess{}) {
		return s.reply(ctx, token, m, access.help(!a.AIRepliesDisabled), true)
	}
	if a.AIRepliesDisabled {
		return s.private(ctx, token, m, "AI replies are turned off for Slack. Ask a workspace admin to turn on “AI questions, drafts, and summaries” in Helpin’s Slack settings.")
	}
	if s.dock == nil {
		return s.private(ctx, token, m, "Helpin’s AI service is unavailable. Try again later. If it keeps happening, share this thread with Helpin support.")
	}
	chatID := access.chatID(a.ID, m, actor)
	content := strings.TrimSpace(strings.ReplaceAll(m.Text, "<@"+a.Handle+">", ""))
	ctx, progress := s.startProgress(ctx, token, m, "")
	queued := false
	defer func() {
		if !queued {
			s.finishProgress(ctx, token, m, progress)
		}
	}()
	chat := &model.DockChat{ID: chatID, WorkspaceID: a.WorkspaceID, UserID: actor.UserID, Title: "Slack · " + truncate(content, 80)}
	s.populateAgentChatSource(ctx, token, route, m, chat)
	if err = s.repo.EnsureAgentChat(ctx, chat); err != nil {
		return err
	}
	clientID := inboundStableID("slack-turn:" + chatID + ":" + m.TS)
	req := model.SendDockChatMessageRequest{ClientMessageID: clientID, Content: content, PageContext: slackTurnContext(m, chat.SlackChannelLabel)}
	if len(m.Files) > 0 {
		req.AttachmentAnalysis, err = s.analyzeSlackFiles(ctx, a, token, route, m)
		if err != nil {
			return s.private(ctx, token, m, err.Error())
		}
	}
	if chat.SlackParentExcerpt != "" {
		req.PageContext["slack_parent_excerpt"] = chat.SlackParentExcerpt
	}
	if len(records) > 0 {
		req.PageContext["referenced_records"] = records
	}
	if access.Docs && m.ThreadTS != "" && strings.Contains(strings.ToLower(content), "thread") {
		history, notice := s.draftThreadHistory(ctx, token, m)
		var thread strings.Builder
		for _, message := range history {
			thread.WriteString(message.Content)
			thread.WriteByte('\n')
			if thread.Len() >= 16000 {
				break
			}
		}
		req.PageContext["slack_thread_messages"] = truncate(thread.String(), 16000)
		if notice != "" {
			req.PageContext["slack_history_notice"] = notice
		}
	}
	ctx = model.WithSlackSource(ctx, chat.SlackPermalink)
	detail, err := s.dock.SendMessage(ctx, a.WorkspaceID, actor.UserID, chatID, req)
	if err != nil {
		s.channels.logger.WarnContext(ctx, "Slack Ask Agent turn could not start", "workspace_id", a.WorkspaceID, "error", err)
		msg := slackFailureReason(err, "I couldn’t confirm that your request started. Try your question again. If you requested a change, check it in Helpin first.")
		return s.private(ctx, token, m, msg)
	}
	if detail.AcceptedMessage == nil {
		return errors.New("missing accepted Slack chat turn")
	}
	m.Text = ""
	m.Files = nil
	p, err := json.Marshal(slackAgentResult{Message: m, ChatID: chatID, UserID: actor.UserID, TurnID: detail.AcceptedMessage.ID, ProgressTS: progress.TS, NativeProgress: progress.Native, Records: records, Files: req.AttachmentAnalysis != ""})
	if err != nil {
		return err
	}
	subject := model.SupportChannelSubjectKey(a.ID, m.User)
	err = s.channels.enqueueJob(ctx, &model.SupportInboundJob{ID: slackReplyJobID(clientID), WorkspaceID: &a.WorkspaceID, ChannelAccountID: &a.ID, Kind: SlackAgentReplyJob, SubjectKey: &subject, Payload: string(p), Status: "pending", AvailableAt: s.channels.now()})
	queued = err == nil
	return err
}

func slackReplyJobID(clientID string) string {
	return inboundStableID("slack-result:" + clientID)
}

// WakeAgentReply is a best-effort hint. The normal worker still claims the job
// and checks the linked member, current access and exact turn before sending.
func (s *SlackService) WakeAgentReply(ctx context.Context, answer *model.AgentRunMessage) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	clientID, err := s.repo.AnswerClientID(ctx, answer)
	if err == nil && clientID != "" {
		err = s.channels.jobs.MakeResultDue(ctx, answer.WorkspaceID, SlackAgentReplyJob, slackReplyJobID(clientID), s.channels.now())
		if err == nil {
			s.channels.wakeWorker(SlackAgentReplyJob)
		}
	}
	if err != nil {
		s.channels.logger.WarnContext(ctx, "Slack answer will use scheduled delivery", "workspace_id", answer.WorkspaceID, "run_id", answer.RunID, "error", err)
	}
}

func (s *SlackService) populateAgentChatSource(ctx context.Context, token string, route *model.SlackRoute, m slack.Message, chat *model.DockChat) {
	chat.SlackPermalink = s.sourceURL(ctx, token, m.Destination(), m.Root())
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	chat.SlackChannelLabel = s.agentChannelLabel(ctx, token, route, m)
	parent, err := s.slackParentText(ctx, token, &m)
	if err != nil {
		s.channels.logger.DebugContext(ctx, "Slack agent parent excerpt unavailable", "error", err)
		return
	}
	chat.SlackParentExcerpt = truncate(strings.TrimSpace(parent), 360)
	if chat.SlackParentExcerpt != "" && m.Parent.User != "" {
		person, err := s.slackPerson(ctx, token, m.Parent.User)
		if err == nil && person.ID == m.Parent.User {
			chat.SlackParentAuthor = truncate(person.displayName(), 120)
		}
	}
}

func (s *SlackService) agentChannelLabel(ctx context.Context, token string, route *model.SlackRoute, m slack.Message) string {
	if slackDirect(m) {
		return "DM"
	}
	name := route.ChannelName
	if name == "" {
		var info struct{ Channel SlackChannel }
		if err := s.api.Get(ctx, token, "conversations.info", url.Values{"channel": {m.Destination()}}, &info); err != nil {
			s.channels.logger.DebugContext(ctx, "Slack agent channel name unavailable", "error", err)
			return ""
		}
		name = info.Channel.Name
	}
	if name == "" {
		return ""
	}
	return "#" + strings.TrimPrefix(name, "#")
}

func (s *SlackService) deliverAgentAnswer(ctx context.Context, job *model.SupportInboundJob) error {
	var p slackAgentResult
	if err := json.Unmarshal([]byte(job.Payload), &p); err != nil {
		return err
	}
	a, err := s.channels.accounts.GetForWebhook(ctx, "slack", *job.ChannelAccountID)
	if err != nil || a == nil {
		return err
	}
	finish := func(answer string, blocks ...any) error {
		token, err := s.channels.decryptToken(a)
		if err != nil {
			return err
		}
		progressCtx := context.WithValue(ctx, slackProgressKey{}, &slackProgress{TS: p.ProgressTS})
		deliver := s.reply
		if p.Files {
			deliver = s.sendPrivate
		}
		for _, record := range p.Records {
			if record.Kind == "task" || record.Kind == "task_created_or_linked_in_thread" {
				deliver = s.sendPrivate
				break
			}
		}
		if err = deliver(progressCtx, token, p.Message, truncate(answer, 3900), false, blocks...); err != nil {
			return err
		}
		s.sessionStatus(ctx, token, p.Message, "active")
		return nil
	}
	if a.AIRepliesDisabled {
		return finish("AI replies were disabled while I was working. A workspace admin can enable them in Helpin’s Slack settings.")
	}
	actor, err := s.linkedActor(ctx, a, p.Message.User)
	if errors.Is(err, authorization.ErrNotAMember) || errors.Is(err, authorization.ErrMembershipInactive) || errors.Is(err, authorization.ErrMembershipRevoked) || errors.Is(err, authorization.ErrMembershipPending) {
		return finish("Your Helpin access changed while I was working. Check your workspace access before asking again.")
	}
	if err != nil {
		return err
	}
	if actor == nil || actor.UserID != p.UserID {
		return finish("Your Helpin access changed while I was working. Check your workspace access before asking again.")
	}
	access, err := slackMemberAccess(ctx, s.authz, actor)
	if err != nil {
		return err
	}
	if access.chatID(a.ID, p.Message, actor) != p.ChatID {
		return finish("Your Helpin access changed while I was working. Check your workspace access before asking again.")
	}
	if !slackDirect(p.Message) {
		route, err := s.repo.EffectiveRoute(ctx, a.ID, p.Message.Channel)
		if err != nil {
			return err
		}
		if route == nil {
			return finish("This channel’s Helpin settings changed. Ask me again in a direct message.")
		}
		p.Message.CurrentChannelID = route.CurrentChannelID
	}
	answer, err := s.repo.AgentAnswer(ctx, a.WorkspaceID, p.ChatID, p.TurnID)
	if err != nil {
		return err
	}
	if strings.TrimSpace(answer) != "" {
		if slackDocDeepLink.MatchString(answer) && s.appURL != "" && s.channels.inbox != nil && s.channels.inbox.workspaceRepo != nil {
			ws, err := s.channels.inbox.workspaceRepo.GetByID(ctx, a.WorkspaceID)
			if err != nil {
				return err
			}
			if ws != nil {
				answer = slackDocDeepLink.ReplaceAllStringFunc(answer, func(link string) string {
					return buildEntityURL(s.appURL, ws.Slug, "doc", strings.TrimPrefix(link, "helpin://documents/"), nil)
				})
			}
		}
		blocks := []any{slackMarkdown(answer)}
		recordCtx := authorization.WithActor(ctx, actor)
		var buttons []any
		for _, record := range p.Records {
			switch record.Kind {
			case "support_conversation":
				conv, err := s.channels.inbox.loadConversationAccessible(recordCtx, a.WorkspaceID, record.ID)
				if err != nil || conv == nil || conv.AnonymizedAt != nil {
					return finish("This conversation is no longer available to you in Helpin.")
				}
			case "task", "task_created_or_linked_in_thread":
				task, err := s.tasks.GetByID(recordCtx, record.ID)
				if err != nil || task == nil || task.Task.WorkspaceID != a.WorkspaceID {
					return finish("This task is no longer available to you in Helpin.")
				}
			default:
				continue
			}
			buttons = append(buttons, map[string]any{"type": "button", "text": slackText("Open " + record.Label), "url": record.URL, "action_id": "open_" + record.Kind})
		}
		if len(buttons) > 0 {
			blocks = append(blocks, slackButtons(buttons...))
		}
		return finish(answer, blocks...)
	}
	run, err := s.repo.AgentTurnStatus(ctx, a.WorkspaceID, p.ChatID, p.TurnID)
	if err != nil {
		return err
	}
	switch {
	case run.Status == model.AgentRunStatusFailed:
		answer = slackFailureReason(errors.New(derefString(run.ErrorMessage)), "I couldn’t finish your request. If you asked for a change, check it in Helpin before retrying. If it happens again, share this thread with Helpin support.")
	case run.Status == model.AgentRunStatusPaused:
		answer = "I’m waiting for your input. Reply in this Slack thread to continue."
		if pending, ok := s.dock.(slackPendingRequestReader); ok {
			answer, err = pending.PendingSlackRequest(ctx, a.WorkspaceID, p.UserID, p.ChatID, p.TurnID)
			if errors.Is(err, errSlackAgentSuperseded) {
				return nil
			}
			if errors.Is(err, errSlackAgentPending) && s.channels.now().Sub(job.CreatedAt) >= 5*time.Minute {
				answer = "I couldn’t load the pending request. Ask me to retry in this Slack thread."
			} else if err != nil {
				return err
			}
		}
	case run.Status == model.AgentRunStatusCancelled:
		answer = "This request was cancelled. Send it again to start a new run."
	case s.channels.now().Sub(job.CreatedAt) < 5*time.Minute:
		if err := s.updateReadProgress(ctx, a, &p, job); err != nil {
			s.channels.logger.WarnContext(ctx, "Slack activity update unavailable", "error", err)
		}
		return errSlackAgentPending
	default:
		answer = "I didn’t receive a final answer within five minutes. If you requested a change, check the record in Helpin before retrying."
	}
	return finish(answer)
}

// Report recognized causes without copying runtime diagnostics or customer data into Slack.
func slackFailureReason(err error, fallback string) string {
	var apiErr *slack.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.Code {
		case "missing_scope", "token_revoked", "invalid_auth", "account_inactive":
			return "Helpin needs permission from Slack. Ask a workspace admin to reauthorize Slack in Helpin’s External tools settings."
		case "not_in_channel":
			return "Helpin hasn’t joined this channel. Invite @Helpin here, then ask again."
		case "ratelimited":
			return "Slack is limiting requests from Helpin. Wait a moment and try again."
		}
		return fallback
	}
	detail := strings.ToLower(err.Error())
	// Launch errors retain their type. Completed runs store only the message.
	matches := func(reason error) bool {
		return errors.Is(err, reason) || strings.Contains(detail, strings.ToLower(reason.Error()))
	}
	switch {
	case strings.Contains(detail, "tool ") && strings.Contains(detail, "is not allowed for agent"),
		strings.Contains(detail, "requires tool") && strings.Contains(detail, "skill"),
		strings.Contains(detail, "run allowed_tools do not overlap"):
		return "Helpin’s Slack agent is missing a tool it needs. Share this thread with Helpin support so they can fix the setup."
	case strings.Contains(detail, "no permitted slack agent tools"):
		return "Your linked Helpin account needs access to Docs, PM, or Support. Ask a workspace admin to check your access."
	case strings.Contains(detail, "actor does not have permission to run command"), strings.Contains(detail, "slack action unavailable for this member"):
		return "Your linked Helpin account doesn’t have permission for this action. Ask a workspace admin to check your access."
	case matches(ErrExternalMCPReauthorize):
		return "An external tool needs to be reconnected. Ask a workspace admin to check External tools in Helpin settings."
	case strings.Contains(detail, "configure a workspace ai default or select a profile"):
		return "Helpin needs a default AI model for this request. Ask a workspace admin to select one in Helpin settings."
	case matches(ErrAIConnection), matches(ErrAIConnectionPolicyUnavailable), matches(ErrWorkspaceAIUnavailable):
		return "Helpin couldn’t use the selected AI model. Ask a workspace admin to check the model and its connection in Helpin settings."
	case matches(model.ErrBillingWorkspaceLocked):
		return "This Helpin workspace is locked. Ask a workspace admin to review its billing plan."
	case matches(model.ErrAIAllowanceExhausted), matches(model.ErrExtraAIUsageDisabled), matches(model.ErrExecutionStoppedBeforeAllowance):
		return "Your workspace has reached its AI usage limit. Ask a workspace admin to review AI usage in Helpin."
	case strings.Contains(detail, "still working on the previous message"):
		return "I’m still answering your previous question. Wait for my reply, then send your follow-up."
	case strings.Contains(detail, "resume the agent before sending another message"):
		return "This chat is paused. Resume it in Helpin, then send your message again."
	case strings.Contains(detail, "rate limit") || strings.Contains(detail, "rate_limit"):
		return "The AI service is receiving too many requests. Wait a moment and try again."
	case strings.Contains(detail, "deadline exceeded") || strings.Contains(detail, "timed out"):
		return "Helpin ran out of time waiting for a response. If you asked for a change, check it in Helpin before trying again."
	default:
		return fallback
	}
}
