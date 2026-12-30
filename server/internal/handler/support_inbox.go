package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/service"
)

type markConversationReadRequest struct {
	ThroughMessageID string `json:"through_message_id"`
}

func decodeMarkConversationReadRequest(reader io.Reader) (markConversationReadRequest, error) {
	var request markConversationReadRequest
	err := json.NewDecoder(reader).Decode(&request)
	if errors.Is(err, io.EOF) {
		return request, nil
	}
	if err != nil {
		return request, err
	}
	request.ThroughMessageID = strings.TrimSpace(request.ThroughMessageID)
	return request, nil
}

// SupportInboxHandler handles internal support HTTP endpoints.
type SupportInboxHandler struct {
	supportService        *service.SupportInboxService
	agentService          *service.AgentService
	messageActionsService *service.SupportMessageActionsService
}

// NewSupportInboxHandler creates a new SupportInboxHandler.
func NewSupportInboxHandler(supportService *service.SupportInboxService, agentService *service.AgentService, messageActionsService *service.SupportMessageActionsService) *SupportInboxHandler {
	return &SupportInboxHandler{supportService: supportService, agentService: agentService, messageActionsService: messageActionsService}
}

func splitQueryCSV(value string) []string {
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

func parseSupportSearchTimeParam(r *http.Request, key string) (*time.Time, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return nil, nil
	}
	if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
		return &parsed, nil
	}
	parsed, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

// ListConversations handles GET /api/support/tickets.
func (h *SupportInboxHandler) ListConversations(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	userID := middleware.GetUserID(r.Context())
	search := strings.TrimSpace(r.URL.Query().Get("search"))

	status := r.URL.Query().Get("status")
	statuses := splitQueryCSV(r.URL.Query().Get("statuses"))
	priority := r.URL.Query().Get("priority")
	aiState := r.URL.Query().Get("ai_state")
	flowState := r.URL.Query().Get("flow_state")
	filter := strings.TrimSpace(r.URL.Query().Get("filter"))
	assignedTo := strings.TrimSpace(r.URL.Query().Get("assigned_to"))
	sortOrder := strings.TrimSpace(r.URL.Query().Get("sort"))
	tagIDs := splitQueryCSV(r.URL.Query().Get("tag_ids"))
	systemTags := splitQueryCSV(r.URL.Query().Get("system_tags"))
	aiFilters := splitQueryCSV(r.URL.Query().Get("ai"))
	slaFilter := strings.TrimSpace(r.URL.Query().Get("sla"))
	mailboxIDs := splitQueryCSV(r.URL.Query().Get("mailbox_ids"))
	var mailboxID *string
	if values, ok := r.URL.Query()["mailbox_id"]; ok {
		mailboxParam := strings.TrimSpace(values[0])
		if mailboxParam == "shared" || mailboxParam == "" {
			empty := ""
			mailboxID = &empty
		} else {
			mailboxID = &mailboxParam
		}
	}
	pagination := queryPagination(r)

	screening := r.URL.Query().Get("screening")
	switch screening {
	case "", model.ScreeningReview, model.ScreeningSuppress, "reviewed":
	default:
		writeError(w, http.StatusBadRequest, "Invalid screening filter")
		return
	}
	resp, err := h.supportService.ListConversationsWithMeta(r.Context(), service.SupportConversationListParams{
		Screening:   screening,
		WorkspaceID: workspaceID,
		UserID:      userID,
		Status:      status,
		Statuses:    statuses,
		Priority:    priority,
		Pagination:  pagination,
		MailboxID:   mailboxID,
		MailboxIDs:  mailboxIDs,
		FlowState:   flowState,
		Search:      search,
		Filter:      filter,
		AssignedTo:  assignedTo,
		Sort:        sortOrder,
		AIState:     []string{aiState},
		TagIDs:      tagIDs,
		SystemTags:  systemTags,
		AIFilters:   aiFilters,
		SLA:         slaFilter,
		// Request types: ids, or "none" for conversations without one.
		RequestTypeIDs: splitQueryCSV(r.URL.Query().Get("request_type_ids")),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// SearchConversations handles GET /api/support/inbox/search.
func (h *SupportInboxHandler) SearchConversations(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	createdFrom, err := parseSupportSearchTimeParam(r, "created_from")
	if err != nil {
		writeError(w, http.StatusBadRequest, "created_from must be RFC3339 or YYYY-MM-DD")
		return
	}
	createdTo, err := parseSupportSearchTimeParam(r, "created_to")
	if err != nil {
		writeError(w, http.StatusBadRequest, "created_to must be RFC3339 or YYYY-MM-DD")
		return
	}

	resp, err := h.supportService.SearchConversations(r.Context(), service.SupportConversationSearchParams{
		WorkspaceID:   workspaceID,
		UserID:        middleware.GetUserID(r.Context()),
		Query:         strings.TrimSpace(r.URL.Query().Get("q")),
		Sort:          strings.TrimSpace(r.URL.Query().Get("sort")),
		Pagination:    queryPagination(r),
		AssignedTo:    queryStringValues(r, "assigned_to"),
		MailboxIDs:    queryStringValues(r, "mailbox_ids"),
		TagIDs:        queryStringValues(r, "tag_ids"),
		CustomerEmail: strings.TrimSpace(r.URL.Query().Get("customer_email")),
		CreatedFrom:   createdFrom,
		CreatedTo:     createdTo,
		Statuses:      queryStringValues(r, "statuses"),
		Priorities:    queryStringValues(r, "priorities"),
		Title:         strings.TrimSpace(r.URL.Query().Get("title")),
		AI:            queryStringValues(r, "ai"),
	})
	if err != nil {
		if errors.Is(err, service.ErrInvalidSupportSearch) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// GetConversation handles GET /api/support/tickets/{id}.
func (h *SupportInboxHandler) GetConversation(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	id := chi.URLParam(r, "id")

	conversation, err := h.supportService.GetConversation(r.Context(), workspaceID, id)
	if err != nil {
		writeSupportConversationLookupError(r.Context(), w, workspaceID, id, err)
		return
	}
	writeJSON(w, http.StatusOK, conversation)
}

// writeSupportConversationLookupError answers missing and access-filtered
// conversations with the same 404 and keeps unexpected failures generic.
func writeSupportConversationLookupError(ctx context.Context, w http.ResponseWriter, workspaceID, id string, err error) {
	if errors.Is(err, service.ErrSupportConversationUnavailable) || uuid.Validate(id) != nil {
		writeError(w, http.StatusNotFound, "conversation not found")
		return
	}
	slog.ErrorContext(ctx, "load support conversation", "error", err, "workspace_id", workspaceID, "conversation_id", id)
	writeError(w, http.StatusInternalServerError, "could not load conversation")
}

// SendConversationTranscript handles POST /api/support/inbox/conversations/{id}/transcript.
func (h *SupportInboxHandler) SendConversationTranscript(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	conversationID := chi.URLParam(r, "id")
	var req model.SendSupportConversationTranscriptRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	resp, err := h.supportService.SendSupportConversationTranscript(r.Context(), workspaceID, conversationID, req.Email, middleware.GetUserID(r.Context()))
	if err != nil {
		if writeDeliveryConflict(w, err) {
			return
		}
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "required") || strings.Contains(err.Error(), "invalid email") {
			status = http.StatusBadRequest
		}
		if strings.Contains(err.Error(), "not found") {
			status = http.StatusNotFound
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *SupportInboxHandler) GetRoutingUsageStatus(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	status, err := h.supportService.GetRoutingUsageStatus(r.Context(), workspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// GetMessageEmailDetail handles GET /api/support/inbox/messages/{id}/email.
func (h *SupportInboxHandler) GetMessageEmailDetail(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "message id is required")
		return
	}

	detail, err := h.supportService.GetMessageEmailDetail(r.Context(), workspaceID, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if detail == nil {
		writeError(w, http.StatusNotFound, "email details not found")
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// CreateConversation handles POST /api/support/tickets.
func (h *SupportInboxHandler) CreateConversation(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	actorID := middleware.GetUserID(r.Context())

	var req model.CreateConversationRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.WorkspaceID = workspaceID

	conversation, err := h.supportService.CreateConversation(r.Context(), req, actorID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, conversation)
}

// CreateConversationWithMessage handles production outbound conversation creation.
func (h *SupportInboxHandler) CreateConversationWithMessage(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	actorID := middleware.GetUserID(r.Context())

	var req model.CreateConversationWithMessageRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.WorkspaceID = workspaceID

	result, err := h.supportService.CreateConversationWithMessage(r.Context(), req, actorID)
	if writeDeliveryConflict(w, err) {
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

// UpdateConversationStatus handles PUT /api/support/tickets/{id}/status.
func (h *SupportInboxHandler) UpdateConversationStatus(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	ticketID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	var req model.UpdateConversationStatusRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	conversation, err := h.supportService.UpdateConversationStatus(r.Context(), workspaceID, ticketID, req.Status, actorID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, conversation)
}

// ListConversationMessages handles GET /api/support/tickets/{id}/messages.
func (h *SupportInboxHandler) ListConversationMessages(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	ticketID := chi.URLParam(r, "id")

	messages, err := h.supportService.ListConversationMessages(r.Context(), workspaceID, ticketID, true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if messages == nil {
		messages = []model.SupportMessage{}
	}
	writeJSON(w, http.StatusOK, messages)
}

// ListConversationMessagePage handles GET
// /api/support/inbox/conversations/{id}/message-pages.
func (h *SupportInboxHandler) ListConversationMessagePage(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	conversationID := chi.URLParam(r, "id")
	limit, err := parseSupportMessagePageLimit(r.URL.Query().Get("limit"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "limit must be between 1 and 100")
		return
	}

	page, err := h.supportService.ListConversationMessagePage(
		r.Context(),
		workspaceID,
		conversationID,
		true,
		limit,
		r.URL.Query().Get("cursor"),
	)
	if err != nil {
		if errors.Is(err, service.ErrInvalidSupportMessageCursor) {
			writeError(w, http.StatusBadRequest, "invalid message cursor")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func parseSupportMessagePageLimit(raw string) (int, error) {
	if raw == "" {
		return 20, nil
	}
	limit, err := strconv.Atoi(raw)
	if err != nil || limit < 1 || limit > 100 {
		return 0, errors.New("invalid message page limit")
	}
	return limit, nil
}

// CreateConversationMessage handles POST /api/support/tickets/{id}/messages.
func (h *SupportInboxHandler) CreateConversationMessage(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	ticketID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	var req model.CreateMessageRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	msg, err := h.supportService.CreateConversationMessage(r.Context(), workspaceID, ticketID, req, "user", &actorID, nil, nil)
	if writeDeliveryConflict(w, err) {
		return
	}
	if err != nil {
		if errors.Is(err, service.ErrSupportTranslation) {
			writeError(w, http.StatusUnprocessableEntity, service.ErrSupportTranslation.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, msg)
}

// UpdateNote handles PATCH on an existing internal conversation message.
func (h *SupportInboxHandler) UpdateNote(w http.ResponseWriter, r *http.Request) {
	if h.messageActionsService == nil {
		writeError(w, 500, "message actions are not configured")
		return
	}
	var req model.UpdateSupportNoteRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, 400, "invalid request body")
		return
	}
	msg, err := h.messageActionsService.UpdateNote(r.Context(), getWorkspaceID(r), chi.URLParam(r, "id"), middleware.GetUserID(r.Context()), chi.URLParam(r, "msg_id"), req)
	if err != nil {
		switch {
		case errors.Is(err, repository.ErrSupportNoteConflict), errors.Is(err, repository.ErrSupportMerged):
			writeError(w, 409, err.Error())
		case errors.Is(err, repository.ErrSupportNoteInvalid):
			writeError(w, 400, err.Error())
		case errors.Is(err, service.ErrSupportMessageActionForbidden):
			writeError(w, 403, "You can only edit your own notes")
		case errors.Is(err, service.ErrSupportMessageActionNotFound), errors.Is(err, repository.ErrSupportMergeNotFound):
			writeError(w, 404, "Note not found")
		default:
			slog.ErrorContext(r.Context(), "update support note", "error", err, "workspace_id", getWorkspaceID(r), "message_id", chi.URLParam(r, "msg_id"))
			writeError(w, 500, "Could not update this note")
		}
		return
	}
	writeJSON(w, http.StatusOK, msg)
}

// DeleteMessage handles DELETE /api/support/inbox/conversations/{id}/messages/{msg_id}.
func (h *SupportInboxHandler) DeleteMessage(w http.ResponseWriter, r *http.Request) {
	if h.messageActionsService == nil {
		writeError(w, http.StatusInternalServerError, "message actions are not configured")
		return
	}
	workspaceID := getWorkspaceID(r)
	conversationID := chi.URLParam(r, "id")
	messageID := chi.URLParam(r, "msg_id")
	actorID := middleware.GetUserID(r.Context())
	undo := r.URL.Query().Get("undo") == "1" || strings.EqualFold(r.URL.Query().Get("undo"), "true")

	result, err := h.messageActionsService.Delete(r.Context(), workspaceID, conversationID, actorID, messageID, undo)
	if err != nil {
		h.writeMessageActionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// GetMessageInfo handles GET /api/support/inbox/conversations/{id}/messages/{msg_id}.
func (h *SupportInboxHandler) GetMessageInfo(w http.ResponseWriter, r *http.Request) {
	if h.messageActionsService == nil {
		writeError(w, http.StatusInternalServerError, "message actions are not configured")
		return
	}
	workspaceID := getWorkspaceID(r)
	conversationID := chi.URLParam(r, "id")
	messageID := chi.URLParam(r, "msg_id")
	actorID := middleware.GetUserID(r.Context())

	info, err := h.messageActionsService.Info(r.Context(), workspaceID, conversationID, actorID, messageID)
	if err != nil {
		h.writeMessageActionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (h *SupportInboxHandler) writeMessageActionError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrCancellableExpired):
		writeError(w, http.StatusGone, err.Error())
	case errors.Is(err, service.ErrSupportMessageActionForbidden):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, service.ErrSupportMessageActionNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

// LinkConversationTask handles POST /api/support/tickets/{id}/link-task.
func (h *SupportInboxHandler) LinkConversationTask(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	ticketID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	var req model.LinkTaskRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	taskID := strings.TrimSpace(req.TaskID)
	if err := h.supportService.LinkConversationTask(r.Context(), workspaceID, ticketID, taskID, actorID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"linked": true})
}

// CreateTaskFromConversation handles POST /api/support/inbox/conversations/{id}/create-task.
func (h *SupportInboxHandler) CreateTaskFromConversation(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	conversationID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	var req model.CreateTaskFromConversationRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	response, err := h.supportService.CreateTaskFromConversation(r.Context(), workspaceID, conversationID, actorID, req)
	if err != nil {
		if errors.Is(err, service.ErrPMTriageStale) {
			writeError(w, http.StatusConflict, "The conversation changed. Refresh the draft before creating a task.")
			return
		}
		if errors.Is(err, service.ErrSupportTaskInsufficientContext) {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		writeBillingAwareError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, response)
}

// AssignConversationAgent handles POST /api/support/tickets/{id}/assign-agent.
func (h *SupportInboxHandler) AssignConversationAgent(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	ticketID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	var req model.AssignConversationAgentRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if err := h.supportService.AssignConversationAgent(r.Context(), workspaceID, ticketID, req.AgentID, actorID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"assigned": true})
}

// AssignConversationUser handles POST /api/support/tickets/{id}/assign-user.
func (h *SupportInboxHandler) AssignConversationUser(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	ticketID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	var req model.AssignConversationUserRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if err := h.supportService.AssignConversationUser(r.Context(), workspaceID, ticketID, req.UserID, actorID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"assigned": true})
}

// UpdateConversationCRMContact handles PUT /api/support/inbox/conversations/{id}/crm-contact.
func (h *SupportInboxHandler) UpdateConversationCRMContact(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	conversationID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	var req model.UpdateConversationCRMContactRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	conversation, err := h.supportService.UpdateConversationCRMContact(r.Context(), workspaceID, conversationID, req.CRMContactID, actorID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, conversation)
}

// UpdateConversationCRMCompany handles PUT /api/support/inbox/conversations/{id}/crm-company.
func (h *SupportInboxHandler) UpdateConversationCRMCompany(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	conversationID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())
	var req model.UpdateConversationCRMCompanyRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	conversation, err := h.supportService.UpdateConversationCRMCompany(r.Context(), workspaceID, conversationID, req.CRMCompanyID, actorID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, conversation)
}

// UpdateConversationCustomerName handles PUT /api/support/inbox/conversations/{id}/customer-name.
func (h *SupportInboxHandler) UpdateConversationCustomerName(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	conversationID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	var req model.UpdateConversationCustomerNameRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	conversation, err := h.supportService.UpdateConversationCustomerName(r.Context(), workspaceID, conversationID, req.CustomerName, actorID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, conversation)
}

// UpdateConversationEmailRecipients handles PUT /api/support/inbox/conversations/{id}/email-recipients.
func (h *SupportInboxHandler) UpdateConversationEmailRecipients(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	conversationID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	var req model.UpdateConversationEmailRecipientsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	conversation, err := h.supportService.UpdateConversationEmailRecipients(r.Context(), workspaceID, conversationID, req, actorID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, conversation)
}

// ListConversationAssignableUsers handles GET /api/support/inbox/conversations/{id}/assignees.
func (h *SupportInboxHandler) ListConversationAssignableUsers(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	conversationID := chi.URLParam(r, "id")

	members, err := h.supportService.ListConversationAssignableUsers(r.Context(), workspaceID, conversationID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if members == nil {
		members = []model.AssignableMember{}
	}
	writeJSON(w, http.StatusOK, members)
}

// MarkConversationRead handles POST /api/support/inbox/conversations/{id}/read.
func (h *SupportInboxHandler) MarkConversationRead(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	conversationID := chi.URLParam(r, "id")
	userID := middleware.GetUserID(r.Context())

	request, err := decodeMarkConversationReadRequest(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	state, err := h.supportService.MarkConversationReadThrough(r.Context(), workspaceID, conversationID, userID, request.ThroughMessageID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, state)
}

// MarkConversationUnread handles POST /api/support/inbox/conversations/{id}/unread.
func (h *SupportInboxHandler) MarkConversationUnread(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	conversationID := chi.URLParam(r, "id")
	userID := middleware.GetUserID(r.Context())

	state, err := h.supportService.MarkConversationUnreadForUser(r.Context(), workspaceID, conversationID, userID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, state)
}

// UpdateConversationSubject handles PUT /api/support/inbox/conversations/{id}/subject.
func (h *SupportInboxHandler) UpdateConversationSubject(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	conversationID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	var req struct {
		Subject string `json:"subject"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	conv, err := h.supportService.UpdateConversationSubject(r.Context(), workspaceID, conversationID, req.Subject, actorID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, conv)
}

// DeleteConversation handles DELETE /api/support/inbox/conversations/{id}.
func (h *SupportInboxHandler) DeleteConversation(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	conversationID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	if err := h.supportService.DeleteConversation(r.Context(), workspaceID, conversationID, actorID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GetUnreadStats handles GET /api/support/inbox/unread-stats.
func (h *SupportInboxHandler) GetUnreadStats(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	userID := middleware.GetUserID(r.Context())
	var mailboxID *string
	if values, ok := r.URL.Query()["mailbox_id"]; ok {
		mailboxParam := strings.TrimSpace(values[0])
		if mailboxParam == "shared" || mailboxParam == "" {
			empty := ""
			mailboxID = &empty
		} else {
			mailboxID = &mailboxParam
		}
	}

	stats, err := h.supportService.GetUnreadStats(r.Context(), workspaceID, userID, mailboxID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (h *SupportInboxHandler) ListInboxScopes(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	resp, err := h.supportService.ListInboxScopes(r.Context(), workspaceID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// ListWorkspaceUnread handles GET /api/support/workspace-unread.
// Returns per-workspace unread counts across all workspaces the caller is a member of.
// Used to render badges in the workspace switcher.
func (h *SupportInboxHandler) ListWorkspaceUnread(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthenticated")
		return
	}
	counts, err := h.supportService.ListUnreadByWorkspace(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, counts)
}

func (h *SupportInboxHandler) ListMailboxes(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	mailboxes, err := h.supportService.ListMailboxesAdmin(r.Context(), workspaceID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, mailboxes)
}

func (h *SupportInboxHandler) CreateMailbox(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	actorID := middleware.GetUserID(r.Context())

	var req model.CreateSupportMailboxRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	mailbox, err := h.supportService.CreateMailbox(r.Context(), workspaceID, req, actorID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, mailbox)
}

func (h *SupportInboxHandler) UpdateMailbox(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	mailboxID := chi.URLParam(r, "mailboxId")

	var req model.UpdateSupportMailboxRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	mailbox, err := h.supportService.UpdateMailbox(r.Context(), workspaceID, mailboxID, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, mailbox)
}

func (h *SupportInboxHandler) ArchiveMailbox(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	mailboxID := chi.URLParam(r, "mailboxId")

	mailbox, err := h.supportService.ArchiveMailbox(r.Context(), workspaceID, mailboxID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, mailbox)
}

func (h *SupportInboxHandler) ReorderMailboxes(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	var req model.ReorderSupportMailboxesRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := h.supportService.ReorderMailboxes(r.Context(), workspaceID, req.MailboxIDs); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *SupportInboxHandler) ListMailboxMembers(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	mailboxID := chi.URLParam(r, "mailboxId")
	members, err := h.supportService.ListMailboxMembers(r.Context(), workspaceID, mailboxID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, members)
}

func (h *SupportInboxHandler) ListEmailRoutes(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	routes, err := h.supportService.ListEmailRoutes(r.Context(), workspaceID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, routes)
}

func (h *SupportInboxHandler) CreateEmailRoute(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	actorID := middleware.GetUserID(r.Context())

	var req model.CreateSupportEmailRouteRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	route, err := h.supportService.CreateEmailRoute(r.Context(), workspaceID, req, actorID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, route)
}

func (h *SupportInboxHandler) DisableEmailRoute(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	routeID := chi.URLParam(r, "routeId")

	if err := h.supportService.DisableEmailRoute(r.Context(), workspaceID, routeID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SendEmailRouteTest starts end-to-end verification for an email forwarding route.
func (h *SupportInboxHandler) SendEmailRouteTest(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	routeID := chi.URLParam(r, "routeId")
	var req model.SendSupportEmailRouteTestRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	route, err := h.supportService.SendEmailRouteTest(r.Context(), workspaceID, routeID, req.SourceAddress)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, route)
}

func (h *SupportInboxHandler) ListEmailSenders(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	senders, err := h.supportService.ListEmailSenders(r.Context(), workspaceID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, senders)
}

func (h *SupportInboxHandler) CreateEmailSender(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	actorID := middleware.GetUserID(r.Context())

	var req model.CreateSupportEmailSenderRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	sender, err := h.supportService.CreateEmailSender(r.Context(), workspaceID, req, actorID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, sender)
}

func (h *SupportInboxHandler) VerifyEmailSender(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	senderID := chi.URLParam(r, "senderId")

	sender, err := h.supportService.VerifyEmailSender(r.Context(), workspaceID, senderID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sender)
}

func (h *SupportInboxHandler) SetDefaultEmailSender(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	senderID := chi.URLParam(r, "senderId")

	var req model.SetSupportEmailSenderDefaultRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	sender, err := h.supportService.SetDefaultEmailSender(r.Context(), workspaceID, senderID, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sender)
}

func (h *SupportInboxHandler) UpdateEmailSender(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	senderID := chi.URLParam(r, "senderId")

	var req model.UpdateSupportEmailSenderRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	sender, err := h.supportService.UpdateEmailSender(r.Context(), workspaceID, senderID, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sender)
}

func (h *SupportInboxHandler) DisableEmailSender(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	senderID := chi.URLParam(r, "senderId")

	if err := h.supportService.DisableEmailSender(r.Context(), workspaceID, senderID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *SupportInboxHandler) ListEmailSenderDomains(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	domains, err := h.supportService.ListEmailSenderDomains(r.Context(), workspaceID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, domains)
}

func (h *SupportInboxHandler) CreateEmailSenderDomain(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	actorID := middleware.GetUserID(r.Context())

	var req model.CreateSupportEmailSenderDomainRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	domain, err := h.supportService.CreateEmailSenderDomain(r.Context(), workspaceID, req, actorID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, domain)
}

func (h *SupportInboxHandler) VerifyEmailSenderDomain(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	domainID := chi.URLParam(r, "domainId")

	domain, err := h.supportService.VerifyEmailSenderDomain(r.Context(), workspaceID, domainID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, domain)
}

func (h *SupportInboxHandler) ActivateEmailSenderDomain(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	domainID := chi.URLParam(r, "domainId")

	domain, err := h.supportService.ActivateEmailSenderDomain(r.Context(), workspaceID, domainID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, domain)
}

func (h *SupportInboxHandler) DeactivateEmailSenderDomain(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	domainID := chi.URLParam(r, "domainId")

	if err := h.supportService.DeactivateEmailSenderDomain(r.Context(), workspaceID, domainID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *SupportInboxHandler) ListTriageRules(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	rules, err := h.supportService.ListTriageRules(r.Context(), workspaceID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rules)
}

func (h *SupportInboxHandler) CreateTriageRule(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	actorID := middleware.GetUserID(r.Context())

	var req model.CreateSupportTriageRuleRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	rule, err := h.supportService.CreateTriageRule(r.Context(), workspaceID, actorID, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, rule)
}

func (h *SupportInboxHandler) UpdateTriageRule(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	ruleID := chi.URLParam(r, "ruleId")

	var req model.UpdateSupportTriageRuleRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	rule, err := h.supportService.UpdateTriageRule(r.Context(), workspaceID, ruleID, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rule)
}

func (h *SupportInboxHandler) DeleteTriageRule(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	ruleID := chi.URLParam(r, "ruleId")

	if err := h.supportService.DeleteTriageRule(r.Context(), workspaceID, ruleID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *SupportInboxHandler) MoveConversation(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	conversationID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	var req model.MoveSupportConversationRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	conversation, err := h.supportService.MoveConversation(r.Context(), workspaceID, conversationID, req.MailboxID, actorID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, conversation)
}

func (h *SupportInboxHandler) DismissConversationTriage(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	conversationID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	triage, err := h.supportService.DismissConversationTriage(r.Context(), workspaceID, conversationID, actorID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, triage)
}

// ListTeammatePresence handles GET /api/support/inbox/teammates/presence.
func (h *SupportInboxHandler) ListTeammatePresence(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}

	statuses, err := h.supportService.ListTeammatePresence(r.Context(), workspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, statuses)
}

// UpdateMyTeammatePresence handles PUT /api/support/inbox/me/presence.
func (h *SupportInboxHandler) UpdateMyTeammatePresence(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	userID := middleware.GetUserID(r.Context())

	var req model.UpdateSupportTeammatePresenceRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	status, err := h.supportService.UpdateMyTeammatePresence(r.Context(), workspaceID, userID, req.ManualStatus)
	if err != nil {
		if err == service.ErrInvalidTeammateStatus {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// ListContactConversations handles GET /api/crm/contacts/{id}/support-tickets.
func (h *SupportInboxHandler) ListContactConversations(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	contactID := chi.URLParam(r, "id")
	pagination := queryPagination(r)

	conversations, total, err := h.supportService.ListContactConversations(
		r.Context(), workspaceID, contactID, r.URL.Query().Get("status"), r.URL.Query().Get("search"), pagination,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if conversations == nil {
		conversations = []model.SupportConversation{}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"data":  conversations,
		"total": total,
		"page":  pagination.Page,
	})
}

// ListCompanyConversations handles GET /api/crm/companies/{id}/support-conversations.
func (h *SupportInboxHandler) ListCompanyConversations(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	companyID := chi.URLParam(r, "id")
	pagination := queryPagination(r)
	conversations, total, err := h.supportService.ListCompanyConversations(
		r.Context(), workspaceID, companyID, r.URL.Query().Get("status"), r.URL.Query().Get("search"), pagination,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if conversations == nil {
		conversations = []model.SupportConversation{}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": conversations, "total": total, "page": pagination.Page})
}

// RunAgent handles POST /api/support/tickets/{id}/run-agent.
func (h *SupportInboxHandler) RunAgent(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	ticketID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	run, err := h.agentService.RunConversationAgent(r.Context(), workspaceID, ticketID, actorID)
	if err != nil {
		writeBillingAwareError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, run)
}

// ListCannedResponses handles GET /api/support/inbox/canned-responses.
func (h *SupportInboxHandler) ListCannedResponses(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}

	responses, err := h.supportService.ListCannedResponses(r.Context(), workspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if responses == nil {
		responses = []model.SupportCannedResponse{}
	}
	writeJSON(w, http.StatusOK, responses)
}

// SearchCannedResponses handles GET /api/support/inbox/canned-responses/search.
func (h *SupportInboxHandler) SearchCannedResponses(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	query := r.URL.Query().Get("q")
	if query == "" {
		writeError(w, http.StatusBadRequest, "query is required")
		return
	}

	responses, err := h.supportService.SearchCannedResponses(r.Context(), workspaceID, query)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if responses == nil {
		responses = []model.SupportCannedResponse{}
	}
	writeJSON(w, http.StatusOK, responses)
}

// CreateCannedResponse handles POST /api/support/inbox/canned-responses.
func (h *SupportInboxHandler) CreateCannedResponse(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	actorID := middleware.GetUserID(r.Context())

	var req model.CannedResponseRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	response, err := h.supportService.CreateCannedResponse(r.Context(), workspaceID, req, actorID)
	if err != nil {
		if errors.Is(err, service.ErrCannedResponseDuplicate) {
			writeError(w, http.StatusConflict, "shortcut already exists")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, response)
}

// UpdateCannedResponse handles PUT /api/support/inbox/canned-responses/{id}.
func (h *SupportInboxHandler) UpdateCannedResponse(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	id := chi.URLParam(r, "id")

	var req model.CannedResponseRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	response, err := h.supportService.UpdateCannedResponse(r.Context(), workspaceID, id, req)
	if err != nil {
		if errors.Is(err, service.ErrCannedResponseDuplicate) {
			writeError(w, http.StatusConflict, "shortcut already exists")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, response)
}

// DeleteCannedResponse handles DELETE /api/support/inbox/canned-responses/{id}.
func (h *SupportInboxHandler) DeleteCannedResponse(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	id := chi.URLParam(r, "id")

	if err := h.supportService.DeleteCannedResponse(r.Context(), workspaceID, id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

// GetInstallation handles GET /api/support/inbox/installations.
func (h *SupportInboxHandler) GetInstallation(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}

	inst, settings, err := h.supportService.GetInstallation(r.Context(), workspaceID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, installationSettingsResponse(inst, settings, h.supportService.SuggestedAllowedOrigins(r.Context(), inst)))
}

// UpdateInstallationSettings handles PATCH /api/support/inbox/installations.
func (h *SupportInboxHandler) UpdateInstallationSettings(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}

	var req model.UpdateInstallationSettingsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	inst, settings, err := h.supportService.UpdateInstallationSettings(r.Context(), workspaceID, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, installationSettingsResponse(inst, settings, h.supportService.SuggestedAllowedOrigins(r.Context(), inst)))
}

// RegenerateWidgetKey handles POST /api/support/inbox/installations/regenerate-key.
func (h *SupportInboxHandler) RegenerateWidgetKey(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}

	inst, settings, err := h.supportService.RegenerateWidgetKey(r.Context(), workspaceID, middleware.GetUserID(r.Context()))
	if err != nil {
		writeError(w, http.StatusBadRequest, "could not regenerate widget key")
		return
	}

	writeJSON(w, http.StatusOK, installationSettingsResponse(inst, settings, h.supportService.SuggestedAllowedOrigins(r.Context(), inst)))
}

func installationSettingsResponse(inst *model.SupportWidgetInstallation, settings *model.SupportInboxSettings, suggestedOrigins []string) model.InstallationSettingsResponse {
	return model.InstallationSettingsResponse{
		ID:                       inst.ID,
		WorkspaceID:              inst.WorkspaceID,
		WidgetKey:                inst.WidgetKey,
		AllowedOrigins:           []string(inst.AllowedOrigins),
		SuggestedAllowedOrigins:  suggestedOrigins,
		IdentityVerificationMode: inst.IdentityVerificationMode,
		SigningSecretConfigured:  inst.Credentials.Issued,
		EventKeyConfigured:       inst.Credentials.EventHash != "",
		LegacyShared:             inst.Credentials.LegacyShared && (inst.Credentials.EventUntil == 0 || inst.Credentials.EventUntil > time.Now().Unix()),
		SigningOverlapUntil:      inst.Credentials.SigningUntil,
		EventOverlapUntil:        inst.Credentials.EventUntil,
		Settings:                 *settings,
		Active:                   inst.Active,
		CreatedAt:                inst.CreatedAt.Format(time.RFC3339),
		UpdatedAt:                inst.UpdatedAt.Format(time.RFC3339),
	}
}

// RotateWidgetSecret retains immediate signing replacement for legacy callers.
// Never interpret an event or overlap request as an immediate signing change.
func (h *SupportInboxHandler) RotateWidgetSecret(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.ContentLength != 0 {
		var payload map[string]json.RawMessage
		if !decodeCredentialRequest(w, r, &payload) || payload == nil || len(payload) != 0 {
			writeError(w, http.StatusBadRequest, "use rotate-credential for typed rotation")
			return
		}
	}
	h.issueWidgetCredential(w, r, "signing", false)
}

// RotateWidgetCredential deliberately has a different URL from older APIs
// which ignore the request body and immediately replace the signing key.
func (h *SupportInboxHandler) RotateWidgetCredential(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req struct {
		Kind    string `json:"kind"`
		Overlap *bool  `json:"overlap"`
	}
	if !decodeCredentialRequest(w, r, &req) || req.Overlap == nil || (req.Kind != "signing" && req.Kind != "events") {
		writeError(w, http.StatusBadRequest, "specify the credential kind and overlap policy")
		return
	}
	h.issueWidgetCredential(w, r, req.Kind, *req.Overlap)
}

func decodeCredentialRequest(w http.ResponseWriter, r *http.Request, dst any) bool {
	body := http.MaxBytesReader(w, r.Body, 1024)
	defer body.Close()
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	return decoder.Decode(dst) == nil && decoder.Decode(new(any)) == io.EOF
}

func (h *SupportInboxHandler) issueWidgetCredential(w http.ResponseWriter, r *http.Request, kind string, overlap bool) {
	workspace := getWorkspaceID(r)
	if workspace == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	result, err := h.supportService.RotateWidgetCredential(r.Context(), workspace, middleware.GetUserID(r.Context()), kind, overlap)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "Could not issue the credential. Check the installation and try again.")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// GetVisitorContext handles GET /api/support/inbox/conversations/{id}/visitor-context.
func (h *SupportInboxHandler) GetVisitorContext(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	conversationID := chi.URLParam(r, "id")

	resp, err := h.supportService.GetVisitorContext(r.Context(), workspaceID, conversationID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// TypingIndicator handles POST /api/support/inbox/conversations/{id}/typing.
func (h *SupportInboxHandler) TypingIndicator(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	conversationID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	var req model.TypingIndicatorRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	h.supportService.PublishTypingIndicator(r.Context(), workspaceID, conversationID, actorID, req.IsTyping, req.Content)
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// ViewingPresence handles POST /api/support/inbox/conversations/{id}/viewing.
func (h *SupportInboxHandler) ViewingPresence(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	conversationID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	var req model.ViewingPresenceRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	h.supportService.PublishViewingPresence(r.Context(), workspaceID, conversationID, actorID, req.Viewing)
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// PreviewTaskFromConversation handles a reviewed support task draft without creating a task.
func (h *SupportInboxHandler) PreviewTaskFromConversation(w http.ResponseWriter, r *http.Request) {
	result, err := h.supportService.PreviewTaskFromConversation(r.Context(), getWorkspaceID(r), chi.URLParam(r, "id"), r.URL.Query().Get("team_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Unable to prepare a task draft from this conversation.")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// RetryInboundAttachment requeues only a failed attachment the actor can access.
// RetryChannelDelivery handles POST /api/support/inbox/messages/{id}/channel-retry.
func (h *SupportInboxHandler) RetryChannelDelivery(w http.ResponseWriter, r *http.Request) {
	err := h.supportService.RetryChannelDelivery(r.Context(), getWorkspaceID(r), chi.URLParam(r, "id"))
	switch {
	case errors.Is(err, service.ErrChannelNothingToRetry):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		slog.ErrorContext(r.Context(), "retry channel delivery", "error", err)
		writeError(w, http.StatusInternalServerError, "unable to retry delivery")
	default:
		writeJSON(w, http.StatusOK, map[string]bool{"queued": true})
	}
}

func (h *SupportInboxHandler) RetryInboundAttachment(w http.ResponseWriter, r *http.Request) {
	if err := h.supportService.RetryInboundAttachment(r.Context(), getWorkspaceID(r), chi.URLParam(r, "id"), chi.URLParam(r, "attachmentID")); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"queued": true})
}
