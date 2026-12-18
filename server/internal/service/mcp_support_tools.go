package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

const (
	_mcpSupportBatchMaxConversations = 50
	_mcpSupportBatchMaxTags          = 20
	_mcpSupportMergeMaxSources       = 49
)

// SetSupportExtras wires optional Support services used by advanced Support MCP tools.
func (s *MCPService) SetSupportExtras(
	tags *SupportTagService,
	reports *SupportReportService,
	coverage *SupportCoverageService,
) {
	if tags != nil {
		s.supportTags = tags
	}
	if reports != nil {
		s.supportReports = reports
	}
	if coverage != nil {
		s.supportCoverage = coverage
	}
}

func supportMCPToolDefinitions() []MCPToolDefinition {
	object := func(properties map[string]any, required ...string) map[string]any {
		schema := map[string]any{
			"type":                 "object",
			"properties":           properties,
			"additionalProperties": false,
		}
		if len(required) > 0 {
			schema["required"] = required
		}
		return schema
	}
	supportRead := func(name, title, description string, schema map[string]any) MCPToolDefinition {
		return MCPToolDefinition{
			Name:        name,
			Title:       title,
			Description: description,
			InputSchema: schema,
			Toolset:     MCPToolsetSupport,
			Scope:       MCPScopeSupportRead,
			Permission:  authorization.PermSupportRead,
			Module:      model.ModuleSupport,
		}
	}
	supportWrite := func(name, title, description string, schema map[string]any) MCPToolDefinition {
		return MCPToolDefinition{
			Name:           name,
			Title:          title,
			Description:    description,
			InputSchema:    withMCPIdempotencyKey(schema),
			Toolset:        MCPToolsetSupport,
			Scope:          MCPScopeSupportWrite,
			Permission:     authorization.PermSupportEdit,
			Module:         model.ModuleSupport,
			Mutating:       true,
			IdempotentHint: true,
		}
	}
	pageLimit := map[string]any{"type": "integer", "minimum": 1, "maximum": 100}
	offsetField := map[string]any{"type": "integer", "minimum": 0, "default": 0}
	uuidArray := func(minItems, maxItems int) map[string]any {
		schema := map[string]any{
			"type":        "array",
			"items":       map[string]any{"type": "string", "minLength": 1},
			"uniqueItems": true,
			"maxItems":    maxItems,
		}
		if minItems > 0 {
			schema["minItems"] = minItems
		}
		return schema
	}

	mergeTool := supportWrite(
		"merge_support_conversations",
		"Merge support conversations",
		"Merge duplicate support conversations from the same customer into one primary target conversation. Cross-customer merges are blocked through MCP and must be reviewed in the web app.",
		object(map[string]any{
			"target_conversation_id":  map[string]any{"type": "string", "minLength": 1},
			"source_conversation_ids": uuidArray(1, _mcpSupportMergeMaxSources),
		}, "target_conversation_id", "source_conversation_ids"),
	)
	mergeTool.Permission = authorization.PermSupportMerge
	mergeTool.Destructive = true

	return []MCPToolDefinition{
		supportWrite(
			"save_support_reply_draft",
			"Save support reply draft",
			"Save a private teammate reply draft on a support conversation for human review without sending anything to the customer. Teammates can load the saved draft into the reply composer with one click.",
			object(map[string]any{
				"conversation_id": map[string]any{"type": "string", "minLength": 1},
				"content":         map[string]any{"type": "string", "minLength": 1, "maxLength": 50000, "description": "Suggested reply text for the teammate to review and send."},
				"note":            map[string]any{"type": "string", "maxLength": 4000, "description": "Optional private context or rationale shown above the reply draft."},
			}, "conversation_id", "content"),
		),
		supportRead(
			"list_support_attachments",
			"List support attachments",
			"List uploaded file attachments on an accessible support conversation. Internal-note attachments are only returned when the connection also holds helpin.support.write.",
			object(map[string]any{
				"conversation_id": map[string]any{"type": "string", "minLength": 1},
				"limit":           pageLimit,
				"offset":          offsetField,
			}, "conversation_id"),
		),
		supportRead(
			"read_support_attachment",
			"Read support attachment",
			"Read chunked content of an attachment on an accessible support conversation. Extracts text from PDF and DOCX files by default; set raw=true for raw bytes. Internal-note attachments require helpin.support.write.",
			object(map[string]any{
				"conversation_id": map[string]any{"type": "string", "minLength": 1},
				"attachment_id":   map[string]any{"type": "string", "minLength": 1},
				"offset":          offsetField,
				"raw":             map[string]any{"type": "boolean", "default": false},
			}, "conversation_id", "attachment_id"),
		),
		{
			Name:        "list_support_conversation_notes",
			Title:       "List support conversation notes",
			Description: "List internal teammate notes on an accessible support conversation. Requires helpin.support.write so default read-only support connections never see private notes.",
			InputSchema: object(map[string]any{
				"conversation_id": map[string]any{"type": "string", "minLength": 1},
				"limit":           pageLimit,
				"offset":          offsetField,
			}, "conversation_id"),
			Toolset:    MCPToolsetSupport,
			Scope:      MCPScopeSupportWrite,
			Permission: authorization.PermSupportRead,
			Module:     model.ModuleSupport,
		},
		supportWrite(
			"set_support_conversation_ai_paused",
			"Set support conversation AI paused",
			"Pause Helpin AI auto-responses on a support conversation or return human-handled ownership back to AI.",
			object(map[string]any{
				"conversation_id":       map[string]any{"type": "string", "minLength": 1},
				"paused":                map[string]any{"type": "boolean", "description": "true to pause AI on this conversation; false to return it to AI handling."},
				"confirm_human_request": map[string]any{"type": "boolean", "default": false, "description": "Set true when resuming AI after a customer explicitly requested a human."},
			}, "conversation_id", "paused"),
		),
		supportWrite(
			"batch_update_support_conversations",
			"Batch update support conversations",
			"Apply bounded triage updates (status, priority, inbox, assignee, tags) to up to 50 support conversations in one call. Never sends customer replies.",
			object(map[string]any{
				"conversation_ids": uuidArray(1, _mcpSupportBatchMaxConversations),
				"status":           map[string]any{"type": "string", "enum": []string{model.SupportConversationStatusOpen, model.SupportConversationStatusWaitingOnCustomer, model.SupportConversationStatusWaitingOnTeam, model.SupportConversationStatusResolved, model.SupportConversationStatusSpam}},
				"priority":         map[string]any{"type": "string", "enum": []string{"low", "normal", "high", "urgent"}},
				"inbox_id":         map[string]any{"type": "string", "minLength": 1, "description": "Destination inbox UUID or 'shared' for the shared inbox."},
				"assigned_to":      map[string]any{"type": "string", "minLength": 1, "description": "Member user_id, 'me' (user connections), or 'unassigned'."},
				"clear_assignee":   map[string]any{"type": "boolean"},
				"add_tag_ids":      uuidArray(1, _mcpSupportBatchMaxTags),
				"remove_tag_ids":   uuidArray(1, _mcpSupportBatchMaxTags),
			}, "conversation_ids"),
		),
		mergeTool,
		supportRead(
			"get_support_report",
			"Get support report",
			"Get support volume, response time, resolution, AI deflection, SLA, CSAT, and topic metrics for a date range (up to 366 days) across accessible inboxes.",
			object(map[string]any{
				"from":              map[string]any{"type": "string", "minLength": 1, "description": "Inclusive start time (RFC 3339 or YYYY-MM-DD). Defaults to 30 days ago."},
				"to":                map[string]any{"type": "string", "minLength": 1, "description": "Exclusive end time (RFC 3339 or YYYY-MM-DD). Defaults to now."},
				"timezone":          map[string]any{"type": "string", "minLength": 1, "default": "UTC", "description": "IANA timezone name for daily buckets, e.g. UTC or America/New_York."},
				"inbox_ids":         uuidArray(1, 50),
				"channels":          map[string]any{"type": "array", "items": map[string]any{"type": "string", "minLength": 1}, "uniqueItems": true, "maxItems": 20},
				"include_daily":     map[string]any{"type": "boolean", "description": "Include per-day time series. Defaults to true for ranges of 31 days or fewer."},
				"include_teammates": map[string]any{"type": "boolean", "default": true},
				"include_topics":    map[string]any{"type": "boolean", "default": true},
			}),
		),
		supportRead(
			"list_support_coverage_gaps",
			"List support coverage gaps",
			"List detected support knowledge and documentation coverage gaps for the workspace.",
			object(map[string]any{
				"status":          map[string]any{"type": "string", "enum": []string{model.SupportCoverageGapStatusOpen, model.SupportCoverageGapStatusDone, model.SupportCoverageGapStatusRejected}},
				"gap_category":    map[string]any{"type": "string", "minLength": 1},
				"v1_gap_type":     map[string]any{"type": "string", "enum": []string{model.SupportCoverageV1GapMissingArticle, model.SupportCoverageV1GapWeakArticle, model.SupportCoverageV1GapOutdatedOrConflictingArticle, model.SupportCoverageV1GapNeedsReview}},
				"conversation_id": map[string]any{"type": "string", "minLength": 1},
				"search":          map[string]any{"type": "string", "maxLength": 200},
				"review_only":     map[string]any{"type": "boolean"},
				"page":            map[string]any{"type": "integer", "minimum": 1, "default": 1},
				"per_page":        map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "default": 25},
			}),
		),
		supportWrite(
			"unlink_support_conversation_task",
			"Unlink support conversation task",
			"Unlink a task (primary or related) from a support conversation. Pass task_id (UUID or task key like HEL-12) to remove a specific link, or omit task_id to clear the primary linked task.",
			object(map[string]any{
				"conversation_id": map[string]any{"type": "string", "minLength": 1},
				"task_id":         map[string]any{"type": "string", "minLength": 1, "description": "Optional task UUID or key (e.g. HEL-12). Omit to unlink the primary linked task."},
			}, "conversation_id"),
		),
		supportWrite(
			"unlink_support_conversation_contact",
			"Unlink support conversation contact",
			"Clear the linked CRM contact from a support conversation.",
			object(map[string]any{
				"conversation_id": map[string]any{"type": "string", "minLength": 1},
			}, "conversation_id"),
		),
		supportWrite(
			"ensure_support_tag",
			"Ensure support tag",
			"Return an existing workspace support tag matching the given name (case-insensitive) or create it if it does not exist.",
			object(map[string]any{
				"name":  map[string]any{"type": "string", "minLength": 1, "maxLength": 100},
				"color": map[string]any{"type": "string", "minLength": 1, "maxLength": 32, "description": "Optional hex color used only when creating a new tag, e.g. #3b82f6."},
			}, "name"),
		),
	}
}

func (s *MCPService) executeSupportMCPTool(
	ctx context.Context,
	principal *model.MCPPrincipal,
	name string,
	arguments json.RawMessage,
) (*MCPToolResult, bool, error) {
	switch name {
	case "save_support_reply_draft":
		res, err := s.executeMCPSaveSupportReplyDraft(ctx, principal, arguments)
		return res, true, err
	case "list_support_attachments":
		res, err := s.executeMCPListSupportAttachments(ctx, principal, arguments)
		return res, true, err
	case "read_support_attachment":
		res, err := s.executeMCPReadSupportAttachment(ctx, principal, arguments)
		return res, true, err
	case "list_support_conversation_notes":
		res, err := s.executeMCPListSupportConversationNotes(ctx, principal, arguments)
		return res, true, err
	case "set_support_conversation_ai_paused":
		res, err := s.executeMCPSetSupportConversationAIPaused(ctx, principal, arguments)
		return res, true, err
	case "batch_update_support_conversations":
		res, err := s.executeMCPBatchUpdateSupportConversations(ctx, principal, arguments)
		return res, true, err
	case "merge_support_conversations":
		res, err := s.executeMCPMergeSupportConversations(ctx, principal, arguments)
		return res, true, err
	case "get_support_report":
		res, err := s.executeMCPGetSupportReport(ctx, principal, arguments)
		return res, true, err
	case "list_support_coverage_gaps":
		res, err := s.executeMCPListSupportCoverageGaps(ctx, principal, arguments)
		return res, true, err
	case "unlink_support_conversation_task":
		res, err := s.executeMCPUnlinkSupportConversationTask(ctx, principal, arguments)
		return res, true, err
	case "unlink_support_conversation_contact":
		res, err := s.executeMCPUnlinkSupportConversationContact(ctx, principal, arguments)
		return res, true, err
	case "ensure_support_tag":
		res, err := s.executeMCPEnsureSupportTag(ctx, principal, arguments)
		return res, true, err
	default:
		return nil, false, nil
	}
}

func mapMCPSupportError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, ErrSupportAttachmentNotFound),
		errors.Is(err, repository.ErrSupportMergeNotFound),
		err.Error() == "conversation not found",
		err.Error() == "ticket not found":
		return ErrMCPNotFound
	case errors.Is(err, ErrSupportMergeDenied):
		return ErrMCPForbidden
	case errors.Is(err, repository.ErrSupportMerged):
		return fmt.Errorf("%w: the conversation was merged into another; act on the target conversation instead", ErrMCPInvalidArguments)
	case errors.Is(err, repository.ErrSupportMergeChanged),
		errors.Is(err, repository.ErrSupportAIControlConflict):
		return fmt.Errorf("%w: %v", ErrMCPConflict, err)
	case errors.Is(err, ErrSupportInvalidPriority),
		errors.Is(err, ErrSupportInvalidSnooze),
		errors.Is(err, ErrSupportSnoozeClosed),
		errors.Is(err, ErrPortalRequestsHumanOwned),
		errors.Is(err, ErrSupportReportInvalidRange),
		strings.Contains(err.Error(), "different customer"),
		strings.Contains(err.Error(), "move spam conversations back to the inbox before merging"),
		strings.Contains(err.Error(), "deleted customers cannot be merged"),
		strings.Contains(err.Error(), "select up to 50 conversations including merged history"):
		return fmt.Errorf("%w: %v", ErrMCPInvalidArguments, err)
	default:
		return err
	}
}

func (s *MCPService) executeMCPSaveSupportReplyDraft(
	ctx context.Context,
	principal *model.MCPPrincipal,
	arguments json.RawMessage,
) (*MCPToolResult, error) {
	if s.support == nil {
		return nil, ErrMCPForbidden
	}
	var input struct {
		ConversationID string `json:"conversation_id"`
		Content        string `json:"content"`
		Note           string `json:"note"`
	}
	if err := decodeMCPArguments(arguments, &input); err != nil {
		return nil, err
	}
	conversationID := strings.TrimSpace(input.ConversationID)
	content := strings.TrimSpace(input.Content)
	note := strings.TrimSpace(input.Note)
	if conversationID == "" || content == "" {
		return nil, fmt.Errorf("%w: conversation_id and content are required", ErrMCPInvalidArguments)
	}
	if err := s.support.RequireWritableSupportConversation(ctx, principal.WorkspaceID, conversationID); err != nil {
		return nil, mapMCPSupportError(err)
	}
	body := content
	if note != "" {
		body = note + "\n\n---\n\n**Suggested reply draft:**\n\n" + content
	}
	actorID := principal.UserID
	msg, err := s.support.CreateConversationMessage(
		ctx,
		principal.WorkspaceID,
		conversationID,
		model.CreateMessageRequest{
			Content:     body,
			IsInternal:  true,
			MessageType: "reply",
			AIAssisted:  true,
			InternalMetadata: map[string]any{
				"reply_draft":     true,
				"suggested_reply": content,
			},
		},
		"user",
		&actorID,
		nil,
		nil,
	)
	if err != nil {
		return nil, mapMCPSupportError(err)
	}
	return &MCPToolResult{
		Summary: "Saved private reply draft for teammate review (not sent to customer).",
		Data: map[string]any{
			"status":            "draft_saved",
			"conversation_id":   conversationID,
			"message_id":        msg.ID,
			"is_internal":       true,
			"customer_notified": false,
			"suggested_reply":   content,
			"created_at":        msg.CreatedAt,
		},
	}, nil
}

type mcpSupportAttachmentItem struct {
	ID                string    `json:"id"`
	MessageID         string    `json:"message_id"`
	ConversationID    string    `json:"conversation_id"`
	FileName          string    `json:"file_name"`
	FileSize          int64     `json:"file_size"`
	ContentType       string    `json:"content_type"`
	SenderType        string    `json:"sender_type"`
	IsInternalMessage bool      `json:"is_internal_message"`
	CreatedAt         time.Time `json:"created_at"`
}

func (s *MCPService) executeMCPListSupportAttachments(
	ctx context.Context,
	principal *model.MCPPrincipal,
	arguments json.RawMessage,
) (*MCPToolResult, error) {
	if s.support == nil {
		return nil, ErrMCPForbidden
	}
	var input struct {
		ConversationID string `json:"conversation_id"`
		Limit          int    `json:"limit"`
		Offset         int    `json:"offset"`
	}
	if err := decodeMCPArguments(arguments, &input); err != nil {
		return nil, err
	}
	conversationID := strings.TrimSpace(input.ConversationID)
	if conversationID == "" {
		return nil, fmt.Errorf("%w: conversation_id is required", ErrMCPInvalidArguments)
	}
	if input.Offset < 0 {
		return nil, fmt.Errorf("%w: offset must be zero or greater", ErrMCPInvalidArguments)
	}
	limit := input.Limit
	if limit <= 0 {
		limit = 50
	} else if limit > 100 {
		limit = 100
	}
	allowInternal := containsMCPValue(principal.Scopes, MCPScopeSupportWrite)
	messages, err := s.support.ListConversationMessages(ctx, principal.WorkspaceID, conversationID, allowInternal)
	if err != nil {
		return nil, mapMCPSupportError(err)
	}
	seen := make(map[string]struct{})
	all := make([]mcpSupportAttachmentItem, 0)
	for _, msg := range messages {
		if msg.IsInternal && !allowInternal {
			continue
		}
		for _, att := range msg.Attachments {
			if att.ID == "" {
				continue
			}
			if _, dup := seen[att.ID]; dup {
				continue
			}
			seen[att.ID] = struct{}{}
			all = append(all, mcpSupportAttachmentItem{
				ID:                att.ID,
				MessageID:         msg.ID,
				ConversationID:    conversationID,
				FileName:          att.FileName,
				FileSize:          att.FileSize,
				ContentType:       att.FileType,
				SenderType:        msg.SenderType,
				IsInternalMessage: msg.IsInternal,
				CreatedAt:         msg.CreatedAt,
			})
		}
	}
	total := int64(len(all))
	start := min(input.Offset, len(all))
	end := min(start+limit, len(all))
	page := all[start:end]
	result := commandPaginationOutput(total, input.Offset, limit, len(page))
	result["conversation_id"] = conversationID
	result["items"] = page
	return &MCPToolResult{
		Summary: fmt.Sprintf("Returned %d of %d support attachments.", len(page), total),
		Data:    result,
	}, nil
}

type mcpSupportAttachmentReadResult struct {
	ID                string `json:"id"`
	MessageID         string `json:"message_id"`
	ConversationID    string `json:"conversation_id"`
	FileName          string `json:"file_name"`
	FileSize          int64  `json:"file_size"`
	ContentType       string `json:"content_type"`
	IsInternalMessage bool   `json:"is_internal_message"`
	Content           string `json:"content"`
	Encoding          string `json:"encoding,omitempty"`
	Representation    string `json:"representation,omitempty"`
	Notice            string `json:"notice,omitempty"`
	Offset            int    `json:"offset"`
	NextOffset        int    `json:"next_offset,omitempty"`
}

func (r *mcpSupportAttachmentReadResult) setChunk(data []byte) {
	more := len(data) > taskAttachmentChunkSize
	if more {
		data = data[:taskAttachmentChunkSize]
	}
	end := len(data)
	if more && end > 0 {
		i := end - 1
		for i > 0 && end-i < utf8.UTFMax && !utf8.RuneStart(data[i]) {
			i--
		}
		if !utf8.FullRune(data[i:]) {
			end = i
		}
	}
	if utf8.Valid(data[:end]) && bytes.IndexByte(data[:end], 0) < 0 {
		data = data[:end]
		r.Encoding = "utf-8"
		r.Content = string(data)
	} else {
		r.Encoding = "base64"
		r.Content = base64.StdEncoding.EncodeToString(data)
	}
	if more {
		r.NextOffset = r.Offset + len(data)
	}
}

func (s *MCPService) executeMCPReadSupportAttachment(
	ctx context.Context,
	principal *model.MCPPrincipal,
	arguments json.RawMessage,
) (*MCPToolResult, error) {
	if s.support == nil {
		return nil, ErrMCPForbidden
	}
	var input struct {
		ConversationID string `json:"conversation_id"`
		AttachmentID   string `json:"attachment_id"`
		Offset         int    `json:"offset"`
		Raw            bool   `json:"raw"`
	}
	if err := decodeMCPArguments(arguments, &input); err != nil {
		return nil, err
	}
	conversationID := strings.TrimSpace(input.ConversationID)
	attachmentID := strings.TrimSpace(input.AttachmentID)
	if conversationID == "" || attachmentID == "" {
		return nil, fmt.Errorf("%w: conversation_id and attachment_id are required", ErrMCPInvalidArguments)
	}
	if input.Offset < 0 {
		return nil, fmt.Errorf("%w: offset must be zero or greater", ErrMCPInvalidArguments)
	}
	allowInternal := containsMCPValue(principal.Scopes, MCPScopeSupportWrite)
	content, err := s.support.OpenAttachmentContentForCaller(ctx, principal.WorkspaceID, conversationID, attachmentID, allowInternal)
	if err != nil {
		return nil, mapMCPSupportError(err)
	}
	defer func() { _ = content.Body.Close() }()

	result := mcpSupportAttachmentReadResult{
		ID:                attachmentID,
		MessageID:         content.MessageID,
		ConversationID:    conversationID,
		FileName:          content.FileName,
		FileSize:          content.FileSize,
		ContentType:       content.ContentType,
		IsInternalMessage: content.IsInternal,
		Offset:            input.Offset,
	}

	docType, _ := normalizeKnowledgeFileContentType(content.ContentType, content.FileName)
	if !input.Raw && (docType == "application/pdf" || docType == taskDOCXType) {
		result.Representation = "extracted_text"
		const oversized = "Document exceeds the 8 MiB extraction limit. Pass raw=true to read raw bytes in chunks."
		if content.FileSize > maxTaskDocumentBytes {
			result.Notice = oversized
			return &MCPToolResult{Summary: "Support attachment metadata loaded (exceeds extraction limit).", Data: result}, nil
		}
		data, err := io.ReadAll(io.LimitReader(content.Body, maxTaskDocumentBytes+1))
		if err != nil {
			return nil, fmt.Errorf("read support attachment: %w", err)
		}
		if len(data) > maxTaskDocumentBytes {
			result.Notice = oversized
			return &MCPToolResult{Summary: "Support attachment metadata loaded (exceeds extraction limit).", Data: result}, nil
		}
		var text string
		if docType == "application/pdf" {
			text, err = extractPDFPages(ctx, data, 500, maxTaskDocumentBytes)
		} else {
			text, err = extractDOCXText(data)
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			result.Notice = "Text extraction was unsuccessful. Pass raw=true to read raw bytes."
			if docType == "application/pdf" {
				result.Notice += " PDF extraction supports up to 500 pages and 8 MiB of text."
			}
			return &MCPToolResult{Summary: "Support attachment could not be text-extracted.", Data: result}, nil
		}
		text = strings.TrimSpace(strings.ReplaceAll(strings.ToValidUTF8(text, ""), "\x00", ""))
		if text == "" {
			result.Notice = "The document contains no extractable text."
			return &MCPToolResult{Summary: "Support attachment contains no extractable text.", Data: result}, nil
		}
		if result.Offset > len(text) || (result.Offset < len(text) && !utf8.RuneStart(text[result.Offset])) {
			return nil, fmt.Errorf("%w: offset must be a valid byte boundary in the extracted text", ErrMCPInvalidArguments)
		}
		start := result.Offset
		result.setChunk([]byte(text[start : start+min(taskAttachmentChunkSize+1, len(text)-start)]))
		return &MCPToolResult{Summary: fmt.Sprintf("Read extracted text from %s.", content.FileName), Data: result}, nil
	}

	result.Representation = "raw"
	if input.Offset > 0 {
		skipped, err := io.CopyN(io.Discard, content.Body, int64(input.Offset))
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("seek support attachment: %w", err)
		}
		if skipped < int64(input.Offset) {
			result.Encoding = "utf-8"
			return &MCPToolResult{Summary: fmt.Sprintf("Reached end of %s.", content.FileName), Data: result}, nil
		}
	}
	chunk, err := io.ReadAll(io.LimitReader(content.Body, taskAttachmentChunkSize+1))
	if err != nil {
		return nil, fmt.Errorf("read support attachment: %w", err)
	}
	result.setChunk(chunk)
	return &MCPToolResult{Summary: fmt.Sprintf("Read chunk of %s (%s).", content.FileName, result.Encoding), Data: result}, nil
}

func (s *MCPService) executeMCPListSupportConversationNotes(
	ctx context.Context,
	principal *model.MCPPrincipal,
	arguments json.RawMessage,
) (*MCPToolResult, error) {
	if s.support == nil {
		return nil, ErrMCPForbidden
	}
	var input struct {
		ConversationID string `json:"conversation_id"`
		Limit          int    `json:"limit"`
		Offset         int    `json:"offset"`
	}
	if err := decodeMCPArguments(arguments, &input); err != nil {
		return nil, err
	}
	conversationID := strings.TrimSpace(input.ConversationID)
	if conversationID == "" {
		return nil, fmt.Errorf("%w: conversation_id is required", ErrMCPInvalidArguments)
	}
	if input.Offset < 0 {
		return nil, fmt.Errorf("%w: offset must be zero or greater", ErrMCPInvalidArguments)
	}
	limit := normalizeMCPLimit(input.Limit)
	messages, err := s.support.ListConversationMessages(ctx, principal.WorkspaceID, conversationID, true)
	if err != nil {
		return nil, mapMCPSupportError(err)
	}
	notes := make([]model.SupportMessage, 0)
	for _, msg := range messages {
		if msg.IsInternal {
			notes = append(notes, msg)
		}
	}
	total := int64(len(notes))
	start := min(input.Offset, len(notes))
	end := min(start+limit, len(notes))
	page := notes[start:end]
	result := commandPaginationOutput(total, input.Offset, limit, len(page))
	result["conversation_id"] = conversationID
	result["items"] = page
	return &MCPToolResult{
		Summary: fmt.Sprintf("Returned %d of %d internal conversation notes.", len(page), total),
		Data:    result,
	}, nil
}

func (s *MCPService) executeMCPSetSupportConversationAIPaused(
	ctx context.Context,
	principal *model.MCPPrincipal,
	arguments json.RawMessage,
) (*MCPToolResult, error) {
	if s.support == nil {
		return nil, ErrMCPForbidden
	}
	var input struct {
		ConversationID      string `json:"conversation_id"`
		Paused              *bool  `json:"paused"`
		ConfirmHumanRequest bool   `json:"confirm_human_request"`
	}
	if err := decodeMCPArguments(arguments, &input); err != nil {
		return nil, err
	}
	conversationID := strings.TrimSpace(input.ConversationID)
	if conversationID == "" || input.Paused == nil {
		return nil, fmt.Errorf("%w: conversation_id and paused are required", ErrMCPInvalidArguments)
	}
	if err := s.support.RequireWritableSupportConversation(ctx, principal.WorkspaceID, conversationID); err != nil {
		return nil, mapMCPSupportError(err)
	}
	current, err := s.support.GetConversation(ctx, principal.WorkspaceID, conversationID)
	if err != nil {
		return nil, mapMCPSupportError(err)
	}
	action := "return"
	if *input.Paused {
		action = "pause"
	}
	if err := s.support.ChangeConversationAIControl(ctx, principal.WorkspaceID, conversationID, principal.UserID, model.SupportAIControlRequest{
		Action:              action,
		ExpectedVersion:     current.AIControlVersion,
		ConfirmHumanRequest: input.ConfirmHumanRequest,
	}); err != nil {
		return nil, mapMCPSupportError(err)
	}
	updated, err := s.support.GetConversation(ctx, principal.WorkspaceID, conversationID)
	if err != nil {
		return nil, mapMCPSupportError(err)
	}
	summary := "Returned support conversation to AI handling."
	if *input.Paused {
		summary = "Paused Helpin AI on support conversation."
	}
	return &MCPToolResult{
		Summary: summary,
		Data: map[string]any{
			"conversation_id":    updated.ID,
			"paused":             *input.Paused,
			"human_takeover":     updated.HumanTakeover,
			"assigned_agent_id":  updated.AssignedAgentID,
			"ai_state":           updated.AIState,
			"flow_state":         updated.FlowState,
			"ai_control_version": updated.AIControlVersion,
		},
	}, nil
}

func (s *MCPService) executeMCPBatchUpdateSupportConversations(
	ctx context.Context,
	principal *model.MCPPrincipal,
	arguments json.RawMessage,
) (*MCPToolResult, error) {
	if s.support == nil {
		return nil, ErrMCPForbidden
	}
	var input struct {
		ConversationIDs []string `json:"conversation_ids"`
		Status          string   `json:"status"`
		Priority        string   `json:"priority"`
		InboxID         string   `json:"inbox_id"`
		AssignedTo      string   `json:"assigned_to"`
		ClearAssignee   bool     `json:"clear_assignee"`
		AddTagIDs       []string `json:"add_tag_ids"`
		RemoveTagIDs    []string `json:"remove_tag_ids"`
	}
	if err := decodeMCPArguments(arguments, &input); err != nil {
		return nil, err
	}
	if len(input.ConversationIDs) == 0 || len(input.ConversationIDs) > _mcpSupportBatchMaxConversations {
		return nil, fmt.Errorf("%w: conversation_ids must contain between 1 and %d ids", ErrMCPInvalidArguments, _mcpSupportBatchMaxConversations)
	}
	seenIDs := make(map[string]struct{}, len(input.ConversationIDs))
	ids := make([]string, 0, len(input.ConversationIDs))
	for _, rawID := range input.ConversationIDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			return nil, fmt.Errorf("%w: conversation_ids cannot contain empty values", ErrMCPInvalidArguments)
		}
		if _, dup := seenIDs[id]; dup {
			return nil, fmt.Errorf("%w: conversation_ids must not contain duplicates", ErrMCPInvalidArguments)
		}
		seenIDs[id] = struct{}{}
		ids = append(ids, id)
	}

	status := ""
	if strings.TrimSpace(input.Status) != "" {
		status = model.NormalizeSupportConversationStatus(input.Status)
		switch status {
		case model.SupportConversationStatusOpen,
			model.SupportConversationStatusWaitingOnCustomer, model.SupportConversationStatusWaitingOnTeam,
			model.SupportConversationStatusResolved,
			model.SupportConversationStatusSpam:
		default:
			return nil, fmt.Errorf("%w: status must be open, waiting_on_customer, waiting_on_team, resolved, or spam", ErrMCPInvalidArguments)
		}
	}
	priority := strings.ToLower(strings.TrimSpace(input.Priority))
	if priority != "" {
		switch priority {
		case "low", "normal", "high", "urgent":
		default:
			return nil, fmt.Errorf("%w: priority must be low, normal, high, or urgent", ErrMCPInvalidArguments)
		}
	}
	inboxIDRaw := strings.TrimSpace(input.InboxID)
	assignedToRaw := strings.TrimSpace(input.AssignedTo)
	if input.ClearAssignee && assignedToRaw != "" {
		return nil, fmt.Errorf("%w: clear_assignee and assigned_to cannot both be set", ErrMCPInvalidArguments)
	}
	updateAssignee := input.ClearAssignee || assignedToRaw != ""
	var assigneeUserID *string
	if assignedToRaw != "" {
		switch assignedToRaw {
		case "unassigned":
			assigneeUserID = nil
		case "me":
			if principal.Kind != model.MCPPrincipalKindUser || principal.UserID == "" {
				return nil, fmt.Errorf("%w: assigned_to=me requires a user connection", ErrMCPInvalidArguments)
			}
			me := principal.UserID
			assigneeUserID = &me
		default:
			uid, err := uuid.Parse(assignedToRaw)
			if err != nil {
				return nil, fmt.Errorf("%w: assigned_to must be me, unassigned, or a member user_id", ErrMCPInvalidArguments)
			}
			s := uid.String()
			assigneeUserID = &s
		}
	}
	addTags := make([]string, 0, len(input.AddTagIDs))
	for _, id := range input.AddTagIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			addTags = append(addTags, trimmed)
		}
	}
	removeTags := make([]string, 0, len(input.RemoveTagIDs))
	for _, id := range input.RemoveTagIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			removeTags = append(removeTags, trimmed)
		}
	}
	if status == "" && priority == "" && inboxIDRaw == "" && !updateAssignee && len(addTags) == 0 && len(removeTags) == 0 {
		return nil, fmt.Errorf("%w: specify at least one update field (status, priority, inbox_id, assigned_to, clear_assignee, add_tag_ids, or remove_tag_ids)", ErrMCPInvalidArguments)
	}
	if (len(addTags) > 0 || len(removeTags) > 0) && s.supportTags == nil {
		return nil, ErrMCPForbidden
	}

	var targetMailboxID *string
	if inboxIDRaw != "" {
		targetMailboxID = normalizeSupportInboxID(&inboxIDRaw)
	}

	type batchItemResult struct {
		ConversationID string `json:"conversation_id"`
		Status         string `json:"status"`
		Error          string `json:"error,omitempty"`
	}
	results := make([]batchItemResult, 0, len(ids))
	updatedCount, failedCount := 0, 0
	for _, convID := range ids {
		if err := s.applyMCPBatchSupportUpdate(
			ctx, principal.WorkspaceID, convID, principal.UserID,
			inboxIDRaw != "", targetMailboxID, status, priority, updateAssignee, assigneeUserID, addTags, removeTags,
		); err != nil {
			failedCount++
			results = append(results, batchItemResult{
				ConversationID: convID,
				Status:         "failed",
				Error:          err.Error(),
			})
			continue
		}
		updatedCount++
		results = append(results, batchItemResult{
			ConversationID: convID,
			Status:         "updated",
		})
	}
	return &MCPToolResult{
		Summary: fmt.Sprintf("Batch updated %d of %d support conversations (%d failed).", updatedCount, len(ids), failedCount),
		Data: map[string]any{
			"total":         len(ids),
			"updated_count": updatedCount,
			"failed_count":  failedCount,
			"results":       results,
		},
	}, nil
}

func (s *MCPService) applyMCPBatchSupportUpdate(
	ctx context.Context,
	workspaceID, conversationID, actorID string,
	moveInbox bool,
	targetMailboxID *string,
	status, priority string,
	updateAssignee bool,
	assigneeUserID *string,
	addTags, removeTags []string,
) error {
	if err := s.support.RequireWritableSupportConversation(ctx, workspaceID, conversationID); err != nil {
		return mapMCPSupportError(err)
	}
	if moveInbox {
		if _, err := s.support.MoveConversation(ctx, workspaceID, conversationID, targetMailboxID, actorID); err != nil {
			return mapMCPSupportError(err)
		}
	}
	if status != "" {
		if _, err := s.support.UpdateConversationStatus(ctx, workspaceID, conversationID, status, actorID); err != nil {
			return mapMCPSupportError(err)
		}
	}
	if priority != "" {
		if _, err := s.support.UpdateConversationPriority(ctx, workspaceID, conversationID, priority, actorID); err != nil {
			return mapMCPSupportError(err)
		}
	}
	if updateAssignee {
		if err := s.support.AssignConversationUser(ctx, workspaceID, conversationID, assigneeUserID, actorID); err != nil {
			return mapMCPSupportError(err)
		}
	}
	for _, tagID := range addTags {
		if err := s.supportTags.AddConversationTag(ctx, workspaceID, conversationID, tagID, actorID); err != nil {
			return mapMCPSupportError(err)
		}
	}
	for _, tagID := range removeTags {
		if err := s.supportTags.RemoveConversationTag(ctx, workspaceID, conversationID, tagID, actorID); err != nil {
			return mapMCPSupportError(err)
		}
	}
	return nil
}

func (s *MCPService) executeMCPMergeSupportConversations(
	ctx context.Context,
	principal *model.MCPPrincipal,
	arguments json.RawMessage,
) (*MCPToolResult, error) {
	if s.support == nil {
		return nil, ErrMCPForbidden
	}
	var input struct {
		TargetConversationID  string   `json:"target_conversation_id"`
		SourceConversationIDs []string `json:"source_conversation_ids"`
	}
	if err := decodeMCPArguments(arguments, &input); err != nil {
		return nil, err
	}
	targetID := strings.TrimSpace(input.TargetConversationID)
	if targetID == "" || len(input.SourceConversationIDs) == 0 || len(input.SourceConversationIDs) > _mcpSupportMergeMaxSources {
		return nil, fmt.Errorf("%w: target_conversation_id and 1 to %d source_conversation_ids are required", ErrMCPInvalidArguments, _mcpSupportMergeMaxSources)
	}
	sources := make([]string, 0, len(input.SourceConversationIDs))
	seen := map[string]struct{}{targetID: {}}
	for _, raw := range input.SourceConversationIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			return nil, fmt.Errorf("%w: source_conversation_ids cannot contain empty values", ErrMCPInvalidArguments)
		}
		if _, exists := seen[id]; exists {
			return nil, fmt.Errorf("%w: source_conversation_ids must be unique and not include target_conversation_id", ErrMCPInvalidArguments)
		}
		seen[id] = struct{}{}
		sources = append(sources, id)
	}
	preview, err := s.support.PreviewConversationMerge(ctx, principal.WorkspaceID, targetID, model.SupportMergeRequest{
		SourceIDs: sources,
	})
	if err != nil {
		return nil, mapMCPSupportError(err)
	}
	if preview.CrossCustomer {
		return nil, fmt.Errorf("%w: cross-customer merges are not allowed through MCP; review and merge them in the Helpin web app", ErrMCPInvalidArguments)
	}
	merged, err := s.support.MergeConversations(ctx, principal.WorkspaceID, targetID, model.SupportMergeRequest{
		SourceIDs:    sources,
		OperationID:  uuid.NewString(),
		PreviewToken: preview.PreviewToken,
	})
	if err != nil {
		return nil, mapMCPSupportError(err)
	}
	return &MCPToolResult{
		Summary: fmt.Sprintf("Merged %d support conversation(s) into %s.", len(sources), targetID),
		Data: map[string]any{
			"conversation_id":  merged.ConversationID,
			"affected_ids":     merged.AffectedIDs,
			"merges_count":     len(merged.Merges),
			"reopens":          preview.Reopens,
			"transfers_access": preview.TransfersAccess,
		},
	}, nil
}

func parseMCPSupportReportTime(raw string, endOfDate bool) (time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if t, err := time.Parse(time.RFC3339, trimmed); err == nil {
		return t.UTC(), nil
	}
	if d, err := time.Parse("2006-01-02", trimmed); err == nil {
		if endOfDate {
			return d.UTC().Add(24 * time.Hour), nil
		}
		return d.UTC(), nil
	}
	return time.Time{}, fmt.Errorf("time %q must be RFC 3339 or YYYY-MM-DD", raw)
}

func (s *MCPService) executeMCPGetSupportReport(
	ctx context.Context,
	principal *model.MCPPrincipal,
	arguments json.RawMessage,
) (*MCPToolResult, error) {
	if s.supportReports == nil {
		return nil, ErrMCPForbidden
	}
	var input struct {
		From             string   `json:"from"`
		To               string   `json:"to"`
		Timezone         string   `json:"timezone"`
		InboxIDs         []string `json:"inbox_ids"`
		Channels         []string `json:"channels"`
		IncludeDaily     *bool    `json:"include_daily"`
		IncludeTeammates *bool    `json:"include_teammates"`
		IncludeTopics    *bool    `json:"include_topics"`
	}
	if err := decodeMCPArguments(arguments, &input); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	toTime := now
	if strings.TrimSpace(input.To) != "" {
		parsed, err := parseMCPSupportReportTime(input.To, true)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrMCPInvalidArguments, err)
		}
		toTime = parsed
	}
	fromTime := toTime.Add(-30 * 24 * time.Hour)
	if strings.TrimSpace(input.From) != "" {
		parsed, err := parseMCPSupportReportTime(input.From, false)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrMCPInvalidArguments, err)
		}
		fromTime = parsed
	}
	tz := strings.TrimSpace(input.Timezone)
	if tz == "" {
		tz = "UTC"
	}
	overview, err := s.supportReports.Overview(ctx, model.SupportReportRequest{
		WorkspaceID: principal.WorkspaceID,
		From:        fromTime,
		To:          toTime,
		Timezone:    tz,
		MailboxIDs:  input.InboxIDs,
		Channels:    input.Channels,
	})
	if err != nil {
		return nil, mapMCPSupportError(err)
	}
	includeDaily := toTime.Sub(fromTime) <= 31*24*time.Hour
	if input.IncludeDaily != nil {
		includeDaily = *input.IncludeDaily
	}
	if !includeDaily {
		overview.Daily = nil
	}
	if input.IncludeTeammates != nil && !*input.IncludeTeammates {
		overview.Teammates = nil
	}
	if input.IncludeTopics != nil && !*input.IncludeTopics {
		overview.Topics = nil
	}
	return &MCPToolResult{
		Summary: fmt.Sprintf("Support report loaded (%d created, %d resolved).", overview.Summary.ConversationsCreated, overview.Summary.ConversationsResolved),
		Data:    overview,
	}, nil
}

func (s *MCPService) executeMCPListSupportCoverageGaps(
	ctx context.Context,
	principal *model.MCPPrincipal,
	arguments json.RawMessage,
) (*MCPToolResult, error) {
	if s.supportCoverage == nil {
		return nil, ErrMCPForbidden
	}
	var input struct {
		Status         string `json:"status"`
		GapCategory    string `json:"gap_category"`
		V1GapType      string `json:"v1_gap_type"`
		ConversationID string `json:"conversation_id"`
		Search         string `json:"search"`
		ReviewOnly     bool   `json:"review_only"`
		Page           int    `json:"page"`
		PerPage        int    `json:"per_page"`
	}
	if err := decodeMCPArguments(arguments, &input); err != nil {
		return nil, err
	}
	conversationID := strings.TrimSpace(input.ConversationID)
	if conversationID != "" {
		if s.support == nil {
			return nil, ErrMCPForbidden
		}
		conv, err := s.support.loadConversationAccessible(ctx, principal.WorkspaceID, conversationID)
		if err != nil {
			return nil, mapMCPSupportError(err)
		}
		if conv == nil {
			return nil, ErrMCPNotFound
		}
	}
	page := input.Page
	if page <= 0 {
		page = 1
	}
	perPage := input.PerPage
	if perPage <= 0 {
		perPage = 25
	} else if perPage > 100 {
		perPage = 100
	}
	gaps, total, err := s.supportCoverage.ListGaps(ctx, principal.WorkspaceID, model.SupportCoverageGapFilter{
		Status:         strings.TrimSpace(input.Status),
		GapCategory:    strings.TrimSpace(input.GapCategory),
		V1GapType:      strings.TrimSpace(input.V1GapType),
		ConversationID: conversationID,
		Search:         strings.TrimSpace(input.Search),
		ReviewOnly:     input.ReviewOnly,
		Page:           page,
		PerPage:        perPage,
	})
	if err != nil {
		return nil, mapMCPSupportError(err)
	}
	items := make([]map[string]any, 0, len(gaps))
	for _, gap := range gaps {
		items = append(items, map[string]any{
			"id":                     gap.ID,
			"title":                  gap.Title,
			"topic_title":            gap.TopicTitle,
			"canonical_title":        gap.CanonicalTitle,
			"status":                 gap.Status,
			"gap_category":           gap.GapCategory,
			"v1_gap_type":            gap.V1GapType,
			"failure_mode":           gap.FailureMode,
			"impact_tier":            gap.ImpactTier,
			"conversations_30d":      gap.Conversations30d,
			"conversations_all":      gap.ConversationsAll,
			"distinct_customers_30d": gap.DistinctCustomers30d,
			"suggestion_count":       gap.SuggestionCount,
			"related_article_id":     gap.RelatedArticleID,
			"customer_need_text":     gap.CustomerNeedText,
			"created_at":             gap.CreatedAt,
			"updated_at":             gap.UpdatedAt,
		})
	}
	hasMore := int64(page*perPage) < total
	return &MCPToolResult{
		Summary: fmt.Sprintf("Returned %d of %d support coverage gaps.", len(items), total),
		Data: map[string]any{
			"items":    items,
			"total":    total,
			"page":     page,
			"per_page": perPage,
			"has_more": hasMore,
		},
	}, nil
}

func (s *MCPService) executeMCPUnlinkSupportConversationTask(
	ctx context.Context,
	principal *model.MCPPrincipal,
	arguments json.RawMessage,
) (*MCPToolResult, error) {
	if s.support == nil {
		return nil, ErrMCPForbidden
	}
	var input struct {
		ConversationID string `json:"conversation_id"`
		TaskID         string `json:"task_id"`
	}
	if err := decodeMCPArguments(arguments, &input); err != nil {
		return nil, err
	}
	conversationID := strings.TrimSpace(input.ConversationID)
	if conversationID == "" {
		return nil, fmt.Errorf("%w: conversation_id is required", ErrMCPInvalidArguments)
	}
	if err := s.support.RequireWritableSupportConversation(ctx, principal.WorkspaceID, conversationID); err != nil {
		return nil, mapMCPSupportError(err)
	}
	unlinkedTaskID, unlinked, err := s.support.UnlinkConversationTask(ctx, principal.WorkspaceID, conversationID, strings.TrimSpace(input.TaskID), principal.UserID)
	if err != nil {
		return nil, mapMCPSupportError(err)
	}
	summary := "No linked task was removed from the support conversation."
	if unlinked {
		summary = "Unlinked task from support conversation."
	}
	return &MCPToolResult{
		Summary: summary,
		Data: map[string]any{
			"conversation_id": conversationID,
			"task_id":         unlinkedTaskID,
			"unlinked":        unlinked,
		},
	}, nil
}

func (s *MCPService) executeMCPUnlinkSupportConversationContact(
	ctx context.Context,
	principal *model.MCPPrincipal,
	arguments json.RawMessage,
) (*MCPToolResult, error) {
	if s.support == nil {
		return nil, ErrMCPForbidden
	}
	var input struct {
		ConversationID string `json:"conversation_id"`
	}
	if err := decodeMCPArguments(arguments, &input); err != nil {
		return nil, err
	}
	conversationID := strings.TrimSpace(input.ConversationID)
	if conversationID == "" {
		return nil, fmt.Errorf("%w: conversation_id is required", ErrMCPInvalidArguments)
	}
	if err := s.support.RequireWritableSupportConversation(ctx, principal.WorkspaceID, conversationID); err != nil {
		return nil, mapMCPSupportError(err)
	}
	if _, err := s.support.UpdateConversationCRMContact(ctx, principal.WorkspaceID, conversationID, nil, principal.UserID); err != nil {
		return nil, mapMCPSupportError(err)
	}
	return &MCPToolResult{
		Summary: "Unlinked CRM contact from support conversation.",
		Data: map[string]any{
			"conversation_id": conversationID,
			"crm_contact_id":  nil,
			"unlinked":        true,
		},
	}, nil
}

func (s *MCPService) executeMCPEnsureSupportTag(
	ctx context.Context,
	principal *model.MCPPrincipal,
	arguments json.RawMessage,
) (*MCPToolResult, error) {
	if s.supportTags == nil {
		return nil, ErrMCPForbidden
	}
	var input struct {
		Name  string  `json:"name"`
		Color *string `json:"color"`
	}
	if err := decodeMCPArguments(arguments, &input); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return nil, fmt.Errorf("%w: name is required", ErrMCPInvalidArguments)
	}
	tag, created, err := s.supportTags.EnsureTag(ctx, principal.WorkspaceID, name, input.Color)
	if err != nil {
		return nil, mapMCPSupportError(err)
	}
	summary := "Found existing support tag " + tag.Name + "."
	if created {
		summary = "Created support tag " + tag.Name + "."
	}
	return &MCPToolResult{
		Summary: summary,
		Data: map[string]any{
			"tag":     tag,
			"created": created,
		},
	}, nil
}
