package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/channels/slack"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/tiptap"
)

// Look at the exact parent only. A nearby channel message may refer to a different customer.
func (s *SlackService) slackReferenceText(ctx context.Context, token string, m *slack.Message) (string, error) {
	if m.ThreadTS == "" || m.ThreadTS == m.TS || slackSupportLink.MatchString(m.Text) || slackTaskLink.MatchString(m.Text) || slackTaskKey.MatchString(m.Text) {
		return m.Text, nil
	}
	parent, err := s.slackParentText(ctx, token, m)
	if err != nil {
		slog.WarnContext(ctx, "Slack parent message lookup failed", "error", err)
		return "", errors.New("I couldn’t read the parent message. Paste the Helpin link in your reply.")
	}
	if parent != "" {
		return parent, nil
	}
	return m.Text, nil
}

func (s *SlackService) slackParentText(ctx context.Context, token string, m *slack.Message) (string, error) {
	if m.ThreadTS == "" || m.ThreadTS == m.TS {
		return "", nil
	}
	if m.Parent != nil {
		return m.Parent.Text, nil
	}
	var page struct{ Messages []slack.Message }
	params := url.Values{"channel": {m.Destination()}, "latest": {m.ThreadTS}, "inclusive": {"true"}, "limit": {"1"}}
	if err := s.api.Get(ctx, token, "conversations.history", params, &page); err != nil {
		return "", err
	}
	m.Parent = &slack.Message{}
	if len(page.Messages) == 1 && page.Messages[0].TS == m.ThreadTS {
		m.Parent = &page.Messages[0]
	}
	return m.Parent.Text, nil
}

func (s *SlackService) referencedConversation(ctx context.Context, token string, m slack.Message) (string, error) {
	text, err := s.slackReferenceText(ctx, token, &m)
	if err != nil {
		return "", err
	}
	return slackConversationInText(text)
}

func slackConversationInText(text string) (string, error) {
	matches := slackSupportLink.FindAllStringSubmatch(text, -1)
	var id string
	for _, match := range matches {
		if id != "" && !strings.EqualFold(id, match[1]) {
			return "", errors.New("Which conversation do you mean? Paste one Helpin conversation link in your reply.")
		}
		id = match[1]
	}
	return id, nil
}

func slackCreateSupportRequest(text, handle string) bool {
	command := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), "<@"+handle+">")))
	return strings.HasPrefix(command, "create support request") || strings.HasPrefix(command, "create a support request")
}

// supportCommand returns true when a request was handled privately or as a factual customer update.
func (s *SlackService) supportCommand(ctx context.Context, a *model.SupportChannelAccount, token string, route *model.SlackRoute, m slack.Message, teammate bool) (bool, error) {
	q := strings.ToLower(m.Text)
	link := slackCommand(m.Text) == "link"
	draft := slackDraftRequest(m.Text, a.Handle) || (strings.Contains(q, "creat") && strings.HasPrefix(slackDraftObject.FindString(q), "task"))
	summary := strings.Contains(q, "summar") || strings.Contains(q, "recap")
	update := strings.Contains(q, "update") || strings.Contains(q, "status") || strings.Contains(q, "latest")
	if slackCreateSupportRequest(m.Text, a.Handle) {
		return false, nil
	}
	if !draft && !summary && !update && !link && !(teammate && (m.ThreadTS != "" || slackSupportLink.MatchString(m.Text))) {
		return false, nil
	}
	var actor *authorization.Actor
	var id string
	var err error
	if teammate {
		actor, err = s.requestingActor(ctx, a, token, m.User)
		if err != nil {
			return true, err
		}
		if actor == nil {
			return true, s.promptLink(ctx, a, token, m)
		}
		id, err = slackConversationInText(m.Text)
		if err != nil {
			return true, s.private(ctx, token, m, err.Error())
		}
		if id != "" && !link {
			return true, s.internalSupportAnswer(ctx, a, token, route, m, actor, id, draft)
		}
	}
	lookup := s.repo.SupportThread
	if !teammate && update {
		lookup = s.repo.SupportThreadOrigin
	}
	var conv *model.SupportConversation
	if id == "" {
		conv, err = lookup(ctx, a, m.Channel+":"+m.Root())
	} else {
		conv, err = s.channels.inbox.loadConversationAccessible(authorization.WithActor(ctx, actor), a.WorkspaceID, id)
	}
	if err != nil {
		return true, err
	}
	if conv == nil || conv.AnonymizedAt != nil {
		if teammate && (summary || update || link || draft || id != "" || strings.Contains(q, "?")) {
			return true, s.private(ctx, token, m, "I couldn’t find an accessible support conversation for this thread. Paste its Helpin link in your reply.")
		}
		return false, nil
	}
	if !teammate {
		if !update {
			return true, s.private(ctx, token, m, "You can ask for an update in this support thread.")
		}
		reply, err := s.repo.PublishedReply(ctx, a, conv.ID)
		if err != nil {
			return true, err
		}
		text := "There’s no published update yet."
		if reply.ID != "" {
			text = "Latest published update: " + truncate(tiptap.RichTextToMarkdown(reply.Content), 2600)
		}
		ownerConversation := conv
		if conv.MergedIntoID != nil {
			inbox := s.channels.inbox
			root, err := inbox.mergeRepository().Root(ctx, a.WorkspaceID, conv.ID)
			if err != nil {
				return true, err
			}
			ownerConversation, err = inbox.conversationRepo.GetByID(ctx, a.WorkspaceID, root, "", model.RoleOwner)
			if err != nil {
				return true, err
			}
			if ownerConversation == nil || ownerConversation.AnonymizedAt != nil {
				return true, nil
			}
		}
		first, err := s.repo.RecordUpdateRequest(ctx, conv.ID, reply.ID)
		if err != nil {
			return true, err
		}
		if first && s.channels.inbox.notificationService != nil && ownerConversation.AssignedUserID != nil {
			err = s.channels.inbox.notificationService.Emit(ctx, model.NotificationEventInput{WorkspaceID: a.WorkspaceID, EventType: "support_conversation.customer_reply", EntityType: "support_conversation", EntityID: ownerConversation.ID, Title: "Customer requested a Slack update", Body: ownerConversation.Subject, Category: model.NotifCategorySupportReplies, ExplicitRecipients: []string{*ownerConversation.AssignedUserID}, SkipFollowers: true})
			if err != nil {
				return true, err
			}
		}
		return true, s.api.Call(ctx, token, "chat.postMessage", map[string]any{"channel": m.Destination(), "thread_ts": m.Root(), "text": text, "mrkdwn": false, "unfurl_links": false, "unfurl_media": false, "client_msg_id": inboundStableID(a.ID + ":" + m.Channel + ":" + m.TS + ":status")}, nil)
	}
	if link {
		ctx = authorization.WithActor(ctx, actor)
		pm, err := s.authz.CanAccessModule(ctx, actor, model.ModulePM)
		if err != nil {
			return true, err
		}
		support, err := s.authz.CanAccessModule(ctx, actor, model.ModuleSupport)
		if err != nil {
			return true, err
		}
		if !pm || !support || !s.authz.Can(actor, authorization.PermPMEdit) || !s.authz.Can(actor, authorization.PermSupportEdit) {
			return true, s.private(ctx, token, m, "You need access to both Support and PM.")
		}
		key := slackTaskKey.FindStringSubmatch(m.Text)
		if len(key) < 3 || !strings.EqualFold(key[1], s.tasks.GetWorkspaceKey(ctx, a.WorkspaceID)) {
			return true, s.private(ctx, token, m, "Include a task key from this workspace.")
		}
		n, err := strconv.Atoi(key[2])
		if err != nil {
			return true, err
		}
		task, err := s.tasks.GetByDisplayID(ctx, a.WorkspaceID, n)
		if err != nil || task == nil {
			return true, s.private(ctx, token, m, "This task is unavailable.")
		}
		ctx = model.WithSlackSource(ctx, s.sourceURL(ctx, token, m.Destination(), m.Root()))
		if err = s.channels.inbox.LinkConversationTask(ctx, a.WorkspaceID, conv.ID, task.Task.ID, actor.UserID); err != nil {
			return true, err
		}
		return true, s.reply(ctx, token, m, "Linked "+task.Task.TaskKey+" to this support conversation.", false)
	}
	return true, s.internalSupportAnswer(ctx, a, token, route, m, actor, conv.ID, draft)
}

func (s *SlackService) internalSupportAnswer(ctx context.Context, a *model.SupportChannelAccount, token string, route *model.SlackRoute, m slack.Message, actor *authorization.Actor, id string, draft bool) error {
	ok, err := s.authz.CanAccessModule(ctx, actor, model.ModuleSupport)
	if err != nil {
		return err
	}
	if !ok || !s.authz.Can(actor, authorization.PermSupportRead) {
		return s.private(ctx, token, m, "This conversation is unavailable.")
	}
	ctx = authorization.WithActor(ctx, actor)
	inbox := s.channels.inbox
	conv, err := inbox.loadConversationAccessible(ctx, a.WorkspaceID, id)
	if err != nil || conv == nil || conv.AnonymizedAt != nil {
		return s.private(ctx, token, m, "This conversation is unavailable.")
	}
	if draft {
		if !s.authz.Can(actor, authorization.PermSupportEdit) {
			return s.private(ctx, token, m, "You need Support edit permission to link a task.")
		}
		return s.offerDraft(ctx, a, token, route, m, actor, conv)
	}
	ws, err := s.tasks.workspaceRepo.GetByID(ctx, a.WorkspaceID)
	if err != nil {
		return err
	}
	if !a.AIRepliesDisabled && s.dock != nil {
		refs := []slackRecord{{Kind: "support_conversation", ID: conv.ID, Label: fmt.Sprintf("conversation #%d", conv.DisplayID), URL: s.appURL + "/w/" + ws.Slug + "/support/" + conv.ID}}
		taskID, err := s.repo.ThreadTask(ctx, a.ID, m.Channel, m.Root())
		if err != nil {
			return err
		}
		if taskID == "" {
			taskID = derefString(conv.LinkedTaskID)
		}
		if taskID != "" {
			pm, err := s.authz.CanAccessModule(ctx, actor, model.ModulePM)
			if err != nil {
				return err
			}
			if pm && s.authz.Can(actor, authorization.PermPMRead) {
				task, err := s.tasks.GetByID(ctx, taskID)
				if err == nil && task != nil && task.Task.WorkspaceID == a.WorkspaceID {
					refs = append(refs, slackRecord{Kind: "task_created_or_linked_in_thread", ID: taskID, Label: task.Task.TaskKey, URL: s.appURL + "/w/" + ws.Slug + "/pm/tasks/" + taskID})
				}
			}
		}
		return s.agentQuestion(ctx, a, token, route, m, actor, refs...)
	}
	ctx, progress := s.startProgress(ctx, token, m, "Reading the support conversation…")
	defer s.finishProgress(ctx, token, m, progress)
	messages, err := inbox.ListConversationMessages(ctx, a.WorkspaceID, conv.ID, true)
	if err != nil {
		return err
	}
	header := fmt.Sprintf("#%d · %s · %s", conv.DisplayID, conv.Subject, conv.Status)
	info := header
	var lines []string
	for _, msg := range messages {
		if msg.DeletedAt.Valid || msg.MessageType == "system" {
			continue
		}
		content := strings.TrimSpace(tiptap.RichTextToMarkdown(msg.Content))
		if content != "" {
			lines = append(lines, msg.SenderType+": "+truncate(content, 900))
		}
	}
	if len(lines) > 12 {
		lines = lines[len(lines)-12:]
	}
	if len(lines) > 0 {
		info += "\n" + lines[len(lines)-1]
	}
	blocks := []any{map[string]any{"type": "section", "text": slackText(truncate(info, 2800))}}
	if ai := inbox.supportAIService; !a.AIRepliesDisabled && ai != nil && ai.llmProvider != nil {
		evidence, err := json.Marshal(map[string]any{
			"question": m.Text, "subject": conv.Subject, "status": conv.Status, "messages": lines,
			"page_context": slackTurnContext(m, route.ChannelName),
		})
		if err != nil {
			return err
		}
		result, err := s.ask(ctx, a, m, evidence, "Answer the teammate's question about this support conversation. For a summary, include the report, progress, and next action if recorded.")

		if err == nil && result != nil && strings.TrimSpace(result.Content) != "" {
			info = truncate(header+"\n"+result.Content, 3900)
			blocks = []any{map[string]any{"type": "section", "text": slackText(truncate(header, 2800))}, slackMarkdown(result.Content)}
		} else {
			if err != nil {
				slog.WarnContext(ctx, "Slack conversation answer unavailable", "conversation_id", conv.ID, "error", err)
			}
			info = header + "\nI couldn’t generate an answer this time. Open the conversation for its latest activity."
			blocks = []any{map[string]any{"type": "section", "text": slackText(truncate(info, 2800))}}
		}
	}
	blocks = append(blocks, slackButtons(map[string]any{"type": "button", "text": slackText(fmt.Sprintf("Open conversation #%d", conv.DisplayID)), "url": s.appURL + "/w/" + ws.Slug + "/support/" + conv.ID, "action_id": "open_support"}))
	return s.reply(ctx, token, m, info, false, blocks...)
}

// SetAI updates the explicit Slack assistance setting on the installation.
func (s *SlackService) SetAI(ctx context.Context, ws string, enabled bool) error {
	a, err := s.repo.Installation(ctx, ws)
	if err != nil {
		return err
	}
	if a == nil {
		return ErrChannelInvalid
	}
	return s.channels.accounts.Update(ctx, ws, a.ID, map[string]any{"ai_replies_disabled": !enabled})
}

// MessageSource resolves the original inbound message, including when displayed in a merged inbox thread.
func (s *SlackService) MessageSource(ctx context.Context, workspaceID, messageID string) (string, error) {
	actor := supportActorFromContext(ctx, workspaceID)
	if actor == nil || actor.WorkspaceMemberID == "" {
		return "", nil
	}
	inbox := s.channels.inbox
	msg, err := inbox.messageRepo.GetByID(ctx, messageID)
	if err != nil || msg == nil || msg.WorkspaceID != workspaceID {
		return "", err
	}
	if msg.SenderType != "customer" || msg.IsInternal || msg.MessageType != "reply" || derefString(msg.ViaChannel) != "slack" || msg.ChannelAccountID == nil {
		return "", nil
	}
	channel, ts, ok := strings.Cut(derefString(msg.ExternalMessageKey), ":")
	if !ok || channel == "" || ts == "" {
		return "", nil
	}
	conv, err := inbox.loadConversationAccessible(ctx, workspaceID, msg.ConversationID)
	if err != nil || conv == nil || conv.AnonymizedAt != nil {
		return "", err
	}
	if origin := derefString(msg.OriginConversationID); origin != "" && origin != conv.ID {
		original, err := inbox.loadConversationUnscoped(ctx, workspaceID, origin)
		if err != nil || original == nil || original.AnonymizedAt != nil {
			return "", err
		}
	}
	account, err := s.repo.Installation(ctx, workspaceID)
	if err != nil || account == nil || account.ID != *msg.ChannelAccountID || account.Status != model.SupportChannelAccountActive {
		return "", err
	}
	token, err := s.channels.decryptToken(account)
	if err != nil {
		return "", err
	}
	channel, err = s.repo.CurrentChannelID(ctx, account.ID, channel)
	if err != nil {
		return "", err
	}
	return s.api.MessagePermalink(ctx, token, channel, ts)
}
