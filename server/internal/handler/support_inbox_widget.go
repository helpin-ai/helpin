package handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/requestmeta"
	"github.com/helpin-ai/helpin/server/internal/service"
)

// SupportInboxWidgetHandler handles public widget HTTP endpoints (no JWT required).
type SupportInboxWidgetHandler struct {
	publicOrigin   string
	supportService *service.SupportInboxService
}

// NewSupportInboxWidgetHandler creates a new SupportInboxWidgetHandler.
func NewSupportInboxWidgetHandler(supportService *service.SupportInboxService) *SupportInboxWidgetHandler {
	return &SupportInboxWidgetHandler{supportService: supportService}
}

func widgetKeyFromRequest(r *http.Request) string {
	return r.URL.Query().Get("widget_key")
}

func widgetRequestContext(r *http.Request) context.Context {
	ctx := r.Context()
	if clientIP, ok := requestmeta.ExtractClientIP(r); ok {
		ctx = requestmeta.WithClientIP(ctx, clientIP)
	}
	return ctx
}

// GetWidgetTokens handles GET /api/internal/widget-tokens.
// Returns all active widget installations as tokens for the events-pipeline.
// Protected by a dedicated event service bearer credential.
func (h *SupportInboxWidgetHandler) GetWidgetTokens(w http.ResponseWriter, r *http.Request) {
	tokens, err := h.supportService.ListWidgetTokens(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to fetch widget tokens")
		return
	}
	response := model.WidgetTokensResponse{Tokens: tokens}
	body, err := json.Marshal(response)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to encode widget tokens")
		return
	}
	digest := sha256.Sum256(body)
	etag := `"` + hex.EncodeToString(digest[:]) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(body); err != nil {
		return
	}
}

// VerifyEventCredentials authorizes server events and verifies browser proofs in one request per batch.
func (h *SupportInboxWidgetHandler) VerifyEventCredentials(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req service.EventCredentialCheck
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.InstallationID == "" || (req.EventHash == "" && len(req.Identities) == 0) {
		writeError(w, http.StatusBadRequest, "invalid event credentials")
		return
	}
	verified, err := h.supportService.VerifyEventCredentials(r.Context(), req)
	if err != nil {
		status := http.StatusServiceUnavailable
		if errors.Is(err, service.ErrEventCredentialsDenied) {
			status = http.StatusForbidden
		}
		writeError(w, status, "event credentials unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"verified": verified})
}

// GetConfig handles GET /api/widget/support/config?widget_key=...
func (h *SupportInboxWidgetHandler) GetConfig(w http.ResponseWriter, r *http.Request) {
	widgetKey := widgetKeyFromRequest(r)
	if widgetKey == "" {
		writeError(w, http.StatusBadRequest, "widget_key is required")
		return
	}

	config, err := h.supportService.GetPublicWidgetConfig(r.Context(), widgetKey)
	if err != nil || config == nil {
		writeError(w, http.StatusNotFound, "widget not found")
		return
	}

	writeJSON(w, http.StatusOK, config)
}

// GetConfigByID handles GET /api/settings/website/{id}
func (h *SupportInboxWidgetHandler) GetConfigByID(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "id is required")
		return
	}

	config, err := h.supportService.GetPublicWidgetConfigByID(r.Context(), id)
	if err != nil || config == nil {
		writeError(w, http.StatusNotFound, "widget not found")
		return
	}

	writeJSON(w, http.StatusOK, config)
}

// CreateSession handles POST /api/widget/support/session (legacy HTTP endpoint).
func (h *SupportInboxWidgetHandler) CreateSession(w http.ResponseWriter, r *http.Request) {
	var req model.WidgetSessionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.WidgetKey == "" {
		writeError(w, http.StatusBadRequest, "widget_key is required")
		return
	}

	// Legacy HTTP path — anonymous_id defaults to empty, will be set by WS flow
	session, err := h.supportService.CreateWidgetSession(widgetRequestContext(r), req.WidgetKey, "", req.CustomerName, req.CustomerEmail, nil, nil, nil, req.Locale)
	if err != nil {
		writeWidgetError(w, r, http.StatusBadRequest, err)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"session_token": session.SessionToken,
		"expires_at":    session.ExpiresAt,
	})
}

// RevokeSession handles POST /widget/session/revoke (HTTP fallback for shutdown).
func (h *SupportInboxWidgetHandler) RevokeSession(w http.ResponseWriter, r *http.Request) {
	var req model.WidgetSessionRevokeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.SessionToken == "" {
		writeError(w, http.StatusBadRequest, "session_token is required")
		return
	}

	if err := h.supportService.RevokeWidgetSession(r.Context(), req.SessionToken); err != nil {
		writeWidgetError(w, r, http.StatusBadRequest, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// SendMessage handles POST /api/widget/support/messages.
func (h *SupportInboxWidgetHandler) SendMessage(w http.ResponseWriter, r *http.Request) {
	var req model.WidgetMessageRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.SessionToken == "" || req.Content == "" {
		writeError(w, http.StatusBadRequest, "session_token and content are required")
		return
	}

	msg, err := h.supportService.WidgetCreateMessage(widgetRequestContext(r), req.SessionToken, req.Content, nil, "")
	if err != nil {
		writeWidgetError(w, r, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, widgetSendResult(msg))
}

// TypingIndicator handles POST /widget/typing as an HTTP fallback when widget WS is unavailable.
func (h *SupportInboxWidgetHandler) TypingIndicator(w http.ResponseWriter, r *http.Request) {
	var req model.WidgetTypingRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.SessionToken == "" {
		writeError(w, http.StatusBadRequest, "session_token is required")
		return
	}

	if err := h.supportService.PublishWidgetTypingIndicator(r.Context(), req.SessionToken, req.IsTyping); err != nil {
		writeWidgetError(w, r, http.StatusBadRequest, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// GetMessages handles GET /api/widget/support/messages?session_token=...
func (h *SupportInboxWidgetHandler) GetMessages(w http.ResponseWriter, r *http.Request) {
	sessionToken := r.URL.Query().Get("session_token")
	if sessionToken == "" {
		writeError(w, http.StatusBadRequest, "session_token is required")
		return
	}

	session, err := h.supportService.GetWidgetSession(widgetRequestContext(r), sessionToken)
	if err != nil {
		writeWidgetError(w, r, http.StatusUnauthorized, err)
		return
	}
	if locale := r.URL.Query().Get("locale"); locale != "" {
		_ = h.supportService.RefreshWidgetLocale(r.Context(), session, locale)
	}
	conversationID := session.ConversationID
	if conversationID == nil {
		writeJSON(w, http.StatusOK, []model.SupportMessage{})
		return
	}

	messages, err := h.supportService.ListWidgetConversationMessages(r.Context(), session.WorkspaceID, *conversationID)
	if err != nil {
		writeWidgetError(w, r, http.StatusInternalServerError, err)
		return
	}
	if messages == nil {
		messages = []model.SupportMessage{}
	}
	writeJSON(w, http.StatusOK, widgetSafeSupportMessages(messages))
}

// Keep the existing message shape for HTTP clients. Only the sending client
// needs the optional response. History returns the two saved rows separately.
type widgetSendResponse struct {
	*model.WidgetMessage
	ImmediateReply *model.WidgetMessage `json:"immediate_reply,omitempty"`
}

func widgetSendResult(message *model.SupportMessage) *widgetSendResponse {
	public := widgetSafeSupportMessage(message)
	if public == nil {
		return nil
	}
	out := &widgetSendResponse{WidgetMessage: public}
	if reply := message.ImmediateWidgetReply; reply != nil && reply.WorkspaceID == message.WorkspaceID && reply.ConversationID == message.ConversationID {
		out.ImmediateReply = widgetSafeSupportMessage(reply)
	}
	return out
}

func widgetSafeSupportMessage(message *model.SupportMessage) *model.WidgetMessage {
	return model.PublicWidgetMessage(message)
}

func widgetSafeSupportMessages(messages []model.SupportMessage) []model.WidgetMessage {
	return model.PublicWidgetMessages(messages)
}

// SendTranscript handles POST /api/widget/support/conversations/{id}/transcript.
func (h *SupportInboxWidgetHandler) SendTranscript(w http.ResponseWriter, r *http.Request) {
	conversationID := chi.URLParam(r, "conversationId")
	if conversationID == "" {
		writeError(w, http.StatusBadRequest, "conversation_id is required")
		return
	}

	var req model.WidgetTranscriptRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.SessionToken == "" {
		writeError(w, http.StatusBadRequest, "session_token is required")
		return
	}

	resp, err := h.supportService.SendWidgetConversationTranscript(widgetRequestContext(r), req.SessionToken, conversationID, req.Email)
	if err != nil {
		writeWidgetError(w, r, http.StatusBadRequest, err)
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

// Identify handles POST /api/widget/identify (headless SDK path).
// When the widget is not open, the SDK sends identity data via HTTP instead of WebSocket.
func (h *SupportInboxWidgetHandler) Identify(w http.ResponseWriter, r *http.Request) {
	var req model.WidgetIdentifyRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.APIKey == "" {
		writeError(w, http.StatusBadRequest, "api_key is required")
		return
	}
	if req.AnonymousID == "" {
		writeError(w, http.StatusBadRequest, "anonymous_id is required")
		return
	}
	source := req.Source
	if source == "" {
		source = "sdk_identify"
	}

	// Allow empty email — visitor skipped identification.
	if req.Email != "" {
		req.Source = source
		if err := h.supportService.IdentifyByAnonymousID(r.Context(), req.APIKey, req.AnonymousID, req.WidgetIdentityPayload); err != nil {
			writeWidgetError(w, r, http.StatusBadRequest, err)
			return
		}
	}

	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// GetHelpCollections handles GET /api/widget/support/help/spaces/{spaceSlug}/collections?widget_key=...
func (h *SupportInboxWidgetHandler) GetHelpCollections(w http.ResponseWriter, r *http.Request) {
	widgetKey := widgetKeyFromRequest(r)
	if widgetKey == "" {
		writeError(w, http.StatusBadRequest, "widget_key is required")
		return
	}

	spaceSlug := chi.URLParam(r, "spaceSlug")
	if spaceSlug == "" {
		writeError(w, http.StatusBadRequest, "spaceSlug is required")
		return
	}

	collections, err := h.supportService.ListWidgetHelpCollections(r.Context(), widgetKey, spaceSlug)
	if err != nil {
		if err.Error() == "widget not found" || err.Error() == "space not found" {
			writeWidgetError(w, r, http.StatusNotFound, err)
			return
		}
		writeWidgetError(w, r, http.StatusBadRequest, err)
		return
	}

	if collections == nil {
		collections = []model.WidgetHelpCollection{}
	}
	writeJSON(w, http.StatusOK, collections)
}

// GetHelpArticles handles GET /api/widget/support/help/collections/{collectionSlug}/articles?widget_key=...
func (h *SupportInboxWidgetHandler) GetHelpArticles(w http.ResponseWriter, r *http.Request) {
	widgetKey := widgetKeyFromRequest(r)
	if widgetKey == "" {
		writeError(w, http.StatusBadRequest, "widget_key is required")
		return
	}

	collectionSlug := chi.URLParam(r, "collectionSlug")
	if collectionSlug == "" {
		writeError(w, http.StatusBadRequest, "collectionSlug is required")
		return
	}

	articles, err := h.supportService.ListWidgetHelpArticles(r.Context(), widgetKey, collectionSlug)
	if err != nil {
		if err.Error() == "widget not found" || err.Error() == "collection not found" {
			writeWidgetError(w, r, http.StatusNotFound, err)
			return
		}
		writeWidgetError(w, r, http.StatusBadRequest, err)
		return
	}

	if articles == nil {
		articles = []model.WidgetHelpArticleSummary{}
	}
	writeJSON(w, http.StatusOK, articles)
}

// SearchHelpArticles handles GET /api/widget/support/help/search?widget_key=...&q=...
func (h *SupportInboxWidgetHandler) SearchHelpArticles(w http.ResponseWriter, r *http.Request) {
	widgetKey := widgetKeyFromRequest(r)
	if widgetKey == "" {
		writeError(w, http.StatusBadRequest, "widget_key is required")
		return
	}

	query := r.URL.Query().Get("q")
	if query == "" {
		writeError(w, http.StatusBadRequest, "q is required")
		return
	}

	limit := 0
	if l := r.URL.Query().Get("limit"); l != "" {
		if n, err := strconv.Atoi(l); err == nil {
			limit = n
		}
	}

	anonymousID := r.URL.Query().Get("anonymous_id")
	coverageSignal := r.URL.Query().Get("coverage_signal") == "1"

	results, err := h.supportService.SearchWidgetHelpArticles(r.Context(), widgetKey, query, limit, anonymousID, coverageSignal)
	if err != nil {
		if err.Error() == "widget not found" {
			writeWidgetError(w, r, http.StatusNotFound, err)
			return
		}
		writeWidgetError(w, r, http.StatusBadRequest, err)
		return
	}

	if results == nil {
		results = []model.WidgetHelpSearchResult{}
	}
	writeJSON(w, http.StatusOK, results)
}

// GetHelpArticle handles GET /api/widget/support/help/articles/{articleKey}?widget_key=...
func (h *SupportInboxWidgetHandler) GetHelpArticle(w http.ResponseWriter, r *http.Request) {
	widgetKey := widgetKeyFromRequest(r)
	if widgetKey == "" {
		writeError(w, http.StatusBadRequest, "widget_key is required")
		return
	}

	articleKey := chi.URLParam(r, "articleKey")
	if articleKey == "" {
		writeError(w, http.StatusBadRequest, "articleKey is required")
		return
	}

	article, err := h.supportService.GetWidgetHelpArticle(r.Context(), widgetKey, articleKey)
	if err != nil {
		if err.Error() == "widget not found" || err.Error() == "article not found" {
			writeWidgetError(w, r, http.StatusNotFound, err)
			return
		}
		writeWidgetError(w, r, http.StatusBadRequest, err)
		return
	}

	writeJSON(w, http.StatusOK, article)
}

// writeWidgetError keeps unexpected database/provider errors out of visitor responses.
func writeWidgetError(w http.ResponseWriter, r *http.Request, status int, err error) {
	slog.WarnContext(r.Context(), "widget request failed", "error", err)
	message := "Something went wrong. Please try again."
	switch err.Error() {
	case "widget not found", "space not found", "collection not found", "article not found", "conversation not found", "attachment not found", "file_name is required", "file_size must be positive", "content_type is required", "invalid email address", "email is required":
		message = err.Error()
	}
	// A refused file has a reason the visitor can act on, and its code tells
	// the widget whether a retry could help.
	code := ""
	if rejected, ok := service.IsSupportAttachmentRejected(err); ok {
		message = rejected
		code = service.SupportAttachmentRejectionCode(err)
	}
	if status == http.StatusUnauthorized {
		message = "Please reconnect to continue this conversation."
		code = ""
	}
	writeErrorCode(w, status, message, code)
}

// SubmitCSAT handles a visitor's rating of their resolved conversation.
func (h *SupportInboxWidgetHandler) SubmitCSAT(w http.ResponseWriter, r *http.Request) {
	var req model.WidgetCSATRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(req.SessionToken) == "" {
		writeError(w, http.StatusBadRequest, "session_token is required")
		return
	}
	csat, err := h.supportService.SubmitWidgetCSAT(widgetRequestContext(r), req.SessionToken, chi.URLParam(r, "conversationId"), req.Rating, req.Comment)
	switch {
	case errors.Is(err, service.ErrSupportWidgetSessionInvalid):
		writeWidgetError(w, r, http.StatusUnauthorized, err)
	case errors.Is(err, service.ErrSupportCSATInvalid):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, service.ErrSupportCSATUnavailable):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		writeWidgetError(w, r, http.StatusInternalServerError, err)
	default:
		writeJSON(w, http.StatusOK, map[string]any{"csat": csat})
	}
}

// SubmitAnswerFeedback handles session-authenticated feedback on one public AI reply.
func (h *SupportInboxWidgetHandler) SubmitAnswerFeedback(w http.ResponseWriter, r *http.Request) {
	var req model.WidgetAnswerFeedbackRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	messageID := chi.URLParam(r, "messageId")
	if req.SessionToken == "" || req.Helpful == nil || messageID == "" {
		writeError(w, http.StatusBadRequest, "session_token, message ID and helpful are required")
		return
	}
	feedback, err := h.supportService.SubmitWidgetAnswerFeedback(widgetRequestContext(r), req.SessionToken, messageID, *req.Helpful)
	if err != nil {
		writeWidgetError(w, r, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"feedback": feedback})
}
