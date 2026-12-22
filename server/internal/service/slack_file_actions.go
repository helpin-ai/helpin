package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/channels/slack"
	"github.com/helpin-ai/helpin/server/internal/model"
)

// The button contains only an expiring draft ID. File IDs and the destination
// come from the original Slack event and the task resolved for the requester.
type slackFileCopy struct {
	Task    string
	Message slack.Message
}

func (s *SlackService) offerFileAttachment(ctx context.Context, a *model.SupportChannelAccount, token string, route *model.SlackRoute, m slack.Message, task *model.TaskDetail, actor *authorization.Actor) error {
	if !s.authz.Can(actor, authorization.PermPMEdit) || requireTeamAccess(ctx, task.Task.TeamID) != nil {
		return s.private(ctx, token, m, "You need permission to edit this task.")
	}
	if s.attachments == nil {
		return s.private(ctx, token, m, "Task file storage is unavailable.")
	}
	if err := s.canUseSlackFiles(ctx, a, token, route, m); err != nil {
		return s.private(ctx, token, m, err.Error())
	}
	var names []string
	for _, f := range m.Files {
		if f.ID == "" || f.Size > maxFileSize {
			return s.private(ctx, token, m, "Use Slack uploads up to 50 MB each.")
		}
		names = append(names, truncate(firstNonEmptyString(sanitizeImportedFileName(f.Name), "File"), 120))
	}
	m.Text = ""
	id := uuid.NewString()
	raw, err := json.Marshal(slackFileCopy{Task: task.Task.ID, Message: m})
	if err != nil {
		return err
	}
	if err = s.repo.SaveDraft(ctx, id, a.ID, actor.UserID, nil, raw); err != nil {
		return err
	}
	notice := fmt.Sprintf("Attach %s to %s · %s? Everyone who can view the task will be able to open these files.", strings.Join(names, ", "), task.Task.TaskKey, truncate(task.Task.Name, 150))
	button := map[string]any{"type": "button", "action_id": "attach_task_files", "value": id, "text": slackText("Attach files")}
	send := s.taskPrompt
	if slackDirect(m) {
		send = s.private
	}
	return send(ctx, token, m, notice, map[string]any{"type": "section", "text": slackText(notice)}, slackButtons(button))
}

func (s *SlackService) queueFileAttachment(ctx context.Context, v SlackAction) (any, error) {
	id := v.Actions[0].Value
	if !isUUIDString(id) || v.User.ID == "" || v.Channel.ID == "" || v.Trigger == "" {
		return nil, ErrChannelInvalid
	}
	a, err := s.channels.accounts.FindLive(ctx, "slack", v.Team.ID)
	if err != nil || a == nil {
		return nil, err
	}
	m := slack.Message{Channel: v.Channel.ID, User: v.User.ID, Type: "message"}
	raw, err := json.Marshal(slackShortcutJob{Command: "attach_task_files", Requester: m.User, Message: m, FileDraft: id})
	if err != nil {
		return nil, err
	}
	subject := model.SupportChannelSubjectKey(a.ID, m.User)
	job := model.SupportInboundJob{ID: inboundStableID("slack-attach:" + a.ID + ":" + m.Channel + ":" + m.User + ":" + id), Kind: "slack_shortcut", WorkspaceID: &a.WorkspaceID, ChannelAccountID: &a.ID, SubjectKey: &subject, Payload: string(raw), Status: "pending", AvailableAt: s.channels.now()}
	return map[string]any{}, s.channels.enqueueJob(ctx, &job)
}

func (s *SlackService) applyFileAttachment(ctx context.Context, a *model.SupportChannelAccount, token string, route *model.SlackRoute, request slack.Message, id string) error {
	actor, err := s.linkedActor(ctx, a, request.User)
	if err != nil || actor == nil {
		return err
	}
	raw, err := s.repo.Draft(ctx, id, a.ID, actor.UserID)
	if err != nil {
		return err
	}
	var draft slackFileCopy
	if json.Unmarshal(raw, &draft) != nil || draft.Message.User != request.User || draft.Message.Channel != route.ChannelID || draft.Task == "" {
		if strings.HasPrefix(request.Channel, "D") {
			request.ChannelType = "im"
		}
		return s.private(ctx, token, request, "This file request is unavailable or expired. Ask me to attach the files again.")
	}
	m := draft.Message
	m.CurrentChannelID = route.CurrentChannelID
	ctx = authorization.WithActor(ctx, actor)
	task, err := s.threadTask(ctx, a.WorkspaceID, draft.Task, true)
	if err != nil || task == nil {
		return s.private(ctx, token, m, "You need permission to edit this task.")
	}
	if err := s.canUseSlackFiles(ctx, a, token, route, m); err != nil {
		return s.private(ctx, token, m, err.Error())
	}
	if s.attachments == nil {
		return s.private(ctx, token, m, "Task file storage is unavailable.")
	}
	var failed []string
	for _, ref := range m.Files {
		if err := s.copySlackFile(ctx, a, token, task.Task.ID, actor.UserID, ref); err != nil {
			failed = append(failed, truncate(firstNonEmptyString(sanitizeImportedFileName(ref.Name), "File"), 120))
		}
	}
	count := len(m.Files) - len(failed)
	receipt := fmt.Sprintf("Attached %d of %d files to %s.", count, len(m.Files), task.Task.TaskKey)
	if len(failed) != 0 {
		receipt += " Couldn’t attach " + strings.Join(failed, ", ") + ". Check file access, size and type, then try again."
	}
	// A DM receipt must have a different message ID from the review prompt.
	m.TS, m.ThreadTS = id, m.Root()
	return s.private(ctx, token, m, receipt)
}

func (s *SlackService) copySlackFile(ctx context.Context, a *model.SupportChannelAccount, token, task, user string, ref slack.File) error {
	id := inboundStableID("slack-task-file:" + a.ID + ":" + task + ":" + ref.ID)
	existing, err := s.attachments.Get(ctx, id)
	if err != nil {
		return err
	}
	if existing != nil && existing.WorkspaceID == a.WorkspaceID && existing.EntityType == "task" && existing.EntityID == task && existing.IsUploaded {
		return nil
	}
	file, body, err := s.slackFileBytes(ctx, token, ref, maxFileSize)
	if err != nil {
		return err
	}
	_, err = s.attachments.CreateAgentTaskAttachment(ctx, AgentAttachmentUpload{
		attachmentID: id, WorkspaceID: a.WorkspaceID, TaskID: task, UserID: user,
		ContentType: file.Mime, FileName: file.Name, Size: file.Size, Body: bytes.NewReader(body),
	})
	return err
}
