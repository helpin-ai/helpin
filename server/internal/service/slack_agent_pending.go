package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/model"
)

var errSlackAgentSuperseded = errors.New("Slack turn has been superseded")

type slackPendingRequestReader interface {
	PendingSlackRequest(context.Context, string, string, string, string) (string, error)
}

// PendingSlackRequest exposes only the current request for this member's Slack
// turn. Replies use SendMessage's existing authenticated, metered resume path.
func (s *DockChatService) PendingSlackRequest(ctx context.Context, workspaceID, userID, chatID, turnID string) (string, error) {
	chat, err := s.accessibleChat(ctx, workspaceID, userID, chatID)
	if err != nil {
		return "", err
	}
	if !chat.SlackThread || chat.UserID != userID || s.runMessageRepo == nil || s.agentService == nil {
		return "", ErrDockChatNotFound
	}
	turn, err := s.runMessageRepo.GetSlackTurn(ctx, workspaceID, chatID, turnID, userID)
	if err != nil {
		return "", err
	}
	if turn == nil {
		return "", ErrDockChatNotFound
	}
	if chat.ActiveRunID == nil || *chat.ActiveRunID != turn.RunID {
		return "", errSlackAgentSuperseded
	}
	messages, err := s.runMessageRepo.ListByRun(ctx, workspaceID, turn.RunID)
	if err != nil {
		return "", err
	}
	for _, message := range messages {
		if message.Role == "user" && message.SequenceNo > turn.SequenceNo && message.DeliveryStatus != "failed" {
			return "", errSlackAgentSuperseded
		}
	}
	run, err := s.runRepo.GetByID(ctx, workspaceID, turn.RunID)
	if err != nil {
		return "", err
	}
	if !isSlackDockRun(run) {
		return "", ErrDockChatNotFound
	}
	if run.Status != model.AgentRunStatusPaused {
		return "", errSlackAgentPending
	}
	interactions, err := s.agentService.ListRunInteractions(ctx, workspaceID, run.ID)
	if err != nil {
		return "", err
	}
	for i := len(interactions) - 1; i >= 0; i-- {
		if interactions[i].Status == model.AgentRunInteractionStatusPending {
			return slackPendingRequestText(run, &interactions[i]), nil
		}
	}
	// Projection of the pause and interaction can arrive separately. Let the
	// durable delivery job retry rather than lose the actual approval details.
	return "", errSlackAgentPending
}

func slackPendingRequestText(run *model.AgentRun, interaction *model.AgentRunInteraction) string {
	var payload struct {
		Title    string `json:"title"`
		Summary  string `json:"summary"`
		ToolName string `json:"tool_name"`
		Input    struct {
			DocumentID string `json:"document_id"`
		} `json:"input"`
		Questions []struct {
			Question string `json:"question"`
			Text     string `json:"text"`
			Options  []struct {
				Label string `json:"label"`
			} `json:"options"`
		} `json:"questions"`
	}
	// Malformed payloads still have the persisted title and summary.
	if err := json.Unmarshal(interaction.RequestPayload, &payload); err != nil {
		payload.Title = ""
	}
	title := firstNonEmptyString(derefString(interaction.Title), payload.Title)
	summary := firstNonEmptyString(derefString(interaction.Summary), payload.Summary)
	if payload.ToolName == "publish_document" && payload.Input.DocumentID != "" {
		title = "Publish document"
		summary = fmt.Sprintf("Publish helpin://documents/%s to its configured audience.", payload.Input.DocumentID)
	}
	parts := []string{}
	if title != "" {
		parts = append(parts, title)
	}
	if summary != "" && summary != title {
		parts = append(parts, summary)
	}
	for _, question := range payload.Questions {
		text := firstNonEmptyString(question.Question, question.Text)
		if text != "" {
			parts = append(parts, text)
		}
		for _, option := range question.Options {
			if option.Label != "" {
				parts = append(parts, "• "+option.Label)
			}
		}
	}
	parts = []string{truncate(strings.Join(parts, "\n\n"), 3000)}
	if run.PauseReason == model.AgentRunPauseReasonHumanApproval {
		parts = append(parts, "Reply “approve” in this Slack thread to approve this action, or describe the changes you want. I’ll wait for your reply.")
	} else {
		parts = append(parts, "Reply with your answer in this Slack thread to continue.")
	}
	return strings.Join(parts, "\n\n")
}

func (s *DockChatService) sendDockRunMessage(ctx context.Context, chat *model.DockChat, run *model.AgentRun, userID, content, clientID string) (*model.AgentRunMessage, error) {
	if !chat.SlackThread || run.PauseReason != model.AgentRunPauseReasonHumanApproval {
		return s.agentService.SendRunMessage(ctx, chat.WorkspaceID, run.ID, userID, model.SendAgentRunMessageRequest{Content: content, ClientMessageID: clientID, TrustedUserMessages: s.trustedDockUserHistory(ctx, chat)})
	}
	intent := slackApprovalReplyIntent(content)
	_, message, err := s.agentService.resumeRunWithIntent(ctx, chat.WorkspaceID, run.ID, userID, model.ResumeAgentRunRequest{
		Intent: intent, Content: content, SendMessage: true, ClientMessageID: clientID,
	})
	return message, err
}

func slackApprovalReplyIntent(content string) string {
	for _, pattern := range dockChatUntrustedContextPatterns {
		content = pattern.ReplaceAllString(content, "")
	}
	switch strings.ToLower(strings.Trim(strings.TrimSpace(content), ".!")) {
	case "approve", "approved", "go ahead", "looks good", "lgtm", "ship it":
		return model.AgentRunResumeIntentApprove
	default:
		return model.AgentRunResumeIntentRequestChanges
	}
}
