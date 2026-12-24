package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/commandtools"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/websocket"
)

var supportCommandTargetTypes = []string{"conversation", "support_conversation"}
var supportReadCommandTargetTypes = []string{"workspace", "conversation", "support_conversation", "support_coverage_gap"}

// registerSupportCommands registers command-backed variants of the native
// support tools so delegated runtime runs can use them through the internal
// command executor.
func (s *InternalCommandService) registerSupportCommands() {
	s.register(InternalCommandDefinition{
		Name:                 "support.list_conversation_messages",
		Module:               "support",
		Mutating:             false,
		SupportedTargetTypes: supportReadCommandTargetTypes,
		Tool:                 mustCommandToolMetadata("support.list_conversation_messages"),
		Execute:              s.executeListConversationMessages,
	})
	s.register(InternalCommandDefinition{
		Name:                 "support.draft_reply",
		Module:               "support",
		Mutating:             true,
		SupportedTargetTypes: supportCommandTargetTypes,
		Tool: &commandtools.RuntimeToolMetadata{
			CommandName: "support.draft_reply",
			Alias:       "draft_support_reply",
			Category:    "Support",
			Description: "Draft a support reply for later human approval.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"content": map[string]any{
						"type":        "string",
						"description": "The reply content to send after approval",
					},
					"is_internal": map[string]any{
						"type":        "boolean",
						"description": "Whether this should be saved as an internal-only note",
					},
					"sender_display_name": map[string]any{
						"type":        "string",
						"description": "Optional display name for the drafted response",
					},
				},
				"required": []string{"content"},
			},
		},
		Execute: s.executeDraftSupportReply,
	})
	s.register(InternalCommandDefinition{
		Name:                 "support.update_conversation_status",
		Module:               "support",
		Mutating:             true,
		SupportedTargetTypes: supportCommandTargetTypes,
		Tool: &commandtools.RuntimeToolMetadata{
			CommandName: "support.update_conversation_status",
			Alias:       "update_conversation_status",
			Category:    "Support",
			Description: "Transition the current support conversation to a different status.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"status": map[string]any{
						"type":        "string",
						"description": "The target conversation status",
					},
					"conversation_id": map[string]any{
						"type":        "string",
						"description": "Optional conversation ID. Defaults to the current conversation target.",
					},
				},
				"required": []string{"status"},
			},
		},
		Execute: s.executeUpdateConversationStatus,
	})
}

func (s *InternalCommandService) executeListConversationMessages(ctx context.Context, meta model.InternalCommandContext, input json.RawMessage) (json.RawMessage, error) {
	if _, err := commandAgentTeamFilter(meta); err != nil {
		return nil, err
	}
	if s.supportMessageRepo == nil {
		return nil, fmt.Errorf("support message repository is not configured")
	}
	var req struct {
		ConversationID            string `json:"conversation_id"`
		Limit                     int    `json:"limit"`
		Offset                    int    `json:"offset"`
		IncludeAttachmentAnalysis *bool  `json:"include_attachment_analysis"`
	}
	if len(input) > 0 {
		if err := json.Unmarshal(input, &req); err != nil {
			return nil, fmt.Errorf("parse list conversation messages input: %w", err)
		}
	}
	conversationID := firstNonEmptyCommand(req.ConversationID, commandConversationTargetID(meta))
	if conversationID == "" {
		var err error
		conversationID, err = s.attachedEntityID(ctx, meta, "support_conversation")
		if err != nil {
			return nil, fmt.Errorf("resolve attached support conversation: %w", err)
		}
	}
	if conversationID == "" {
		return nil, fmt.Errorf("no support conversation associated with this run")
	}
	if target := commandConversationTargetID(meta); target != "" && target != conversationID {
		current, err := s.supportConversationRepo.GetByID(ctx, meta.WorkspaceID, target, "", model.RoleOwner)
		if err != nil {
			return nil, err
		}
		if current != nil && current.MergeRevision > 0 {
			return nil, errCommandInput("use the active conversation history for this reply")
		}
	}
	if req.Limit == 0 {
		req.Limit = 20
	}
	if req.Limit < 1 || req.Limit > 100 {
		return nil, errCommandInput("limit must be between 1 and 100")
	}
	if req.Offset < 0 {
		return nil, errCommandInput("offset must be zero or greater")
	}
	ctx = s.supportOperationalContext(ctx, meta)
	if s.supportInboxService != nil && s.supportInboxService.conversationRepo != nil {
		if _, err := s.supportInboxService.GetConversation(ctx, meta.WorkspaceID, conversationID); err != nil {
			return nil, err
		}
	}
	// Only a teammate (including their own Ask session) may read team notes.
	// Autonomous support, its research children and scheduled follow-ups must
	// have the same audience as the public transcript, before counting or
	// hydrating attachments. A signed visitor still cannot read team notes.
	includeInternal := !meta.LiveSupportChat && (meta.ActorID != "" || meta.AgentID == "")
	history, err := s.supportMessageRepo.ListForSupportAI(ctx, meta.WorkspaceID, conversationID, includeInternal)
	if err != nil {
		return nil, fmt.Errorf("list ticket messages: %w", err)
	}
	total := int64(len(history))
	end := max(0, len(history)-req.Offset)
	start := max(0, end-req.Limit)
	messages := history[start:end]
	fileService := s.supportAttachmentService
	if fileService == nil && s.supportInboxService != nil {
		fileService = s.supportInboxService.attachmentService
	}
	if fileService != nil && len(messages) > 0 {
		if err := fileService.HydrateMessages(ctx, messages); err != nil {
			return nil, fmt.Errorf("load ticket attachments: %w", err)
		}
	}

	type safeAttachment struct {
		ID       string `json:"id"`
		FileName string `json:"file_name"`
		FileType string `json:"file_type"`
		FileSize int64  `json:"file_size"`
		URL      string `json:"url,omitempty"`
	}
	type ticketMessageWithAttachments struct {
		SenderType  string           `json:"sender_type"`
		Content     string           `json:"content"`
		IsInternal  bool             `json:"is_internal"`
		CreatedAt   string           `json:"created_at"`
		Attachments []safeAttachment `json:"attachments,omitempty"`
	}
	resultWithAttachments := make([]ticketMessageWithAttachments, 0, len(messages))
	for _, message := range messages {
		attachments := make([]safeAttachment, 0, len(message.Attachments))
		for _, attachment := range message.Attachments {
			if !model.SharedSupportAttachmentVisible(&message, attachment) {
				continue
			}
			attachments = append(attachments, safeAttachment{
				ID: attachment.ID, FileName: attachment.FileName, FileType: attachment.FileType,
				FileSize: attachment.FileSize, URL: attachment.URL,
			})
		}
		resultWithAttachments = append(resultWithAttachments, ticketMessageWithAttachments{
			SenderType: message.SenderType, Content: message.Content, IsInternal: message.IsInternal,
			CreatedAt: message.CreatedAt.Format(time.RFC3339), Attachments: attachments,
		})
	}
	response := commandPaginationOutput(total, req.Offset, req.Limit, len(resultWithAttachments))
	response["messages"] = resultWithAttachments
	// Live turns get attachment hints up front. A plain history read should
	// never start a second model call. Keep the existing default for other runs.
	explicitAnalysis := req.IncludeAttachmentAnalysis != nil && *req.IncludeAttachmentAnalysis
	legacyMedia := !meta.LiveSupportChat && req.IncludeAttachmentAnalysis == nil
	if !explicitAnalysis && !legacyMedia {
		return mustJSON(response), nil
	}
	// Legacy automatic media reads must never opt a conversation into document analysis.
	analysis, notices, err := s.analyzeSupportMessageMedia(ctx, meta, messages, fileService, explicitAnalysis)
	if len(notices) > 0 {
		response["attachment_analysis_notices"] = notices
	}
	if err != nil {
		// Provider errors can echo document text and temporary URLs.
		slog.WarnContext(ctx, "support attachment analysis unavailable", "workspace_id", meta.WorkspaceID, "conversation_id", conversationID, "failure_class", aiActionFailureClass(err))
		response["attachment_analysis_error"] = "Attachment analysis is unavailable. The conversation text is available below; do not claim the attachments were read or that earlier messages were never received."
	}
	if analysis != "" {
		response["attachment_analysis"] = analysis
	}

	return mustJSON(response), nil
}

// executeDraftSupportReply stages a support draft on the run's output summary
// under the "draft_reply" key. This is the same product-safe staging contract
// the native executors use: the support finalizer reads the run output summary
// after approval and creates the outbound support message from it.
func (s *InternalCommandService) executeDraftSupportReply(ctx context.Context, meta model.InternalCommandContext, input json.RawMessage) (json.RawMessage, error) {
	var req struct {
		Content           string  `json:"content"`
		IsInternal        bool    `json:"is_internal"`
		SenderDisplayName *string `json:"sender_display_name"`
	}
	if err := json.Unmarshal(input, &req); err != nil {
		return nil, fmt.Errorf("parse draft support reply input: %w", err)
	}
	content := strings.TrimSpace(req.Content)
	if content == "" {
		return nil, errCommandInput("content is required")
	}
	run, err := s.resolveCommandRun(ctx, meta)
	if err != nil {
		return nil, err
	}
	if supportRunUsesReplyTools(run) {
		return nil, errCommandInput("live support cannot stage drafts. Use the checked reply or handoff tool, or add_support_conversation_note for the team")
	}

	draft := map[string]any{
		"content":           content,
		"is_internal":       req.IsInternal,
		"approval_required": true,
	}
	if name := strings.TrimSpace(commandDerefString(req.SenderDisplayName)); name != "" {
		draft["sender_display_name"] = name
	}

	if err := s.agentRunRepo.UpdateRuntimeSummaryMarker(ctx, run.WorkspaceID, run.ID, "draft_reply", mustJSON(draft)); err != nil {
		return nil, fmt.Errorf("stage support draft on run: %w", err)
	}

	return mustJSON(map[string]any{
		"status":      "drafted",
		"run_id":      run.ID,
		"draft_reply": draft,
		"next_action": "Finish. The drafted reply is queued for human approval; do not send it yourself.",
	}), nil
}

func (s *InternalCommandService) executeUpdateConversationStatus(ctx context.Context, meta model.InternalCommandContext, input json.RawMessage) (json.RawMessage, error) {
	if s.supportConversationRepo == nil {
		return nil, fmt.Errorf("support conversation repository is not configured")
	}
	var req struct {
		Status         string `json:"status"`
		ConversationID string `json:"conversation_id"`
	}
	if err := json.Unmarshal(input, &req); err != nil {
		return nil, fmt.Errorf("parse update conversation status input: %w", err)
	}
	status := strings.TrimSpace(req.Status)
	if status == "" {
		return nil, errCommandInput("status is required")
	}
	conversationID := firstNonEmptyCommand(req.ConversationID, commandConversationTargetID(meta))
	if conversationID == "" {
		return nil, fmt.Errorf("no support conversation associated with this run")
	}
	conversation, err := s.supportConversationRepo.GetByID(ctx, meta.WorkspaceID, conversationID, "", model.RoleOwner)
	if err != nil {
		return nil, err
	}
	if conversation == nil {
		return nil, errCommandNotFound("conversation")
	}
	conversation.Status = status
	if err := s.supportConversationRepo.Update(ctx, conversation); err != nil {
		return nil, err
	}
	if s.supportEventPublisher != nil {
		s.supportEventPublisher.Publish(websocket.Event{
			Action:      "updated",
			Entity:      "support_conversation",
			EntityID:    conversationID,
			WorkspaceID: meta.WorkspaceID,
		})
	}
	return mustJSON(map[string]any{
		"conversation_id": conversationID,
		"status":          status,
	}), nil
}

func commandConversationTargetID(meta model.InternalCommandContext) string {
	switch strings.TrimSpace(meta.TargetType) {
	case "conversation", "support_conversation":
		return strings.TrimSpace(meta.TargetID)
	default:
		return ""
	}
}
