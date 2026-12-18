package handler

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/service"
)

// AdminWebhookEventHandler serves admin endpoints for webhook event inspection.
type AdminWebhookEventHandler struct {
	webhookRepo          *repository.SupportEmailWebhookEventRepository
	emailFallbackService *service.EmailFallbackService
}

// NewAdminWebhookEventHandler creates a new AdminWebhookEventHandler.
func NewAdminWebhookEventHandler(webhookRepo *repository.SupportEmailWebhookEventRepository, emailFallbackService *service.EmailFallbackService) *AdminWebhookEventHandler {
	return &AdminWebhookEventHandler{webhookRepo: webhookRepo, emailFallbackService: emailFallbackService}
}

// List handles GET /api/admin/webhook-events.
func (h *AdminWebhookEventHandler) List(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	perPage, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
	if perPage < 1 || perPage > 100 {
		perPage = 25
	}

	eventType := r.URL.Query().Get("event_type")
	provider := r.URL.Query().Get("provider")

	result, err := h.webhookRepo.ListPaginated(r.Context(), page, perPage, eventType, provider)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list webhook events")
		return
	}

	writeJSON(w, http.StatusOK, result)
}

// GetByID handles GET /api/admin/webhook-events/{id}.
func (h *AdminWebhookEventHandler) GetByID(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing id")
		return
	}

	event, err := h.webhookRepo.GetByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "get webhook event")
		return
	}
	if event == nil {
		writeError(w, http.StatusNotFound, "webhook event not found")
		return
	}

	writeJSON(w, http.StatusOK, struct {
		*model.SupportEmailWebhookEvent
		ReactivationAddress string `json:"reactivation_address,omitempty"`
	}{event, h.emailFallbackService.AdminBounceAddress(r.Context(), event)})
}

// ReactivateBounce acts on the shared stream, never on a workspace override.
func (h *AdminWebhookEventHandler) ReactivateBounce(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Reason  string `json:"reason"`
		Address string `json:"address"`
	}
	id := chi.URLParam(r, "id")
	if _, err := uuid.Parse(id); err != nil || decodeJSON(r, &req) != nil || strings.TrimSpace(req.Reason) == "" || strings.TrimSpace(req.Address) == "" {
		writeError(w, http.StatusBadRequest, "A bounce event, address and reason are required.")
		return
	}
	if err := h.emailFallbackService.ReactivateAdminBounce(r.Context(), id, middleware.GetUserID(r.Context()), req.Address); err != nil {
		writeError(w, http.StatusConflict, "Couldn’t confirm reactivation. Check the latest bounce and suppression in Postmark.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "active"})
}

// PausedEmails lists customer pauses for platform Email Ops.
func (h *AdminWebhookEventHandler) PausedEmails(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	pauses, err := h.emailFallbackService.PausedEmails(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "Unable to load email pauses.")
		return
	}
	writeJSON(w, http.StatusOK, pauses)
}

// RestoreEmailSending lifts only the specific pause the operator reviewed.
func (h *AdminWebhookEventHandler) RestoreEmailSending(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Reason string `json:"reason"`
	}
	if decodeJSON(r, &req) != nil || strings.TrimSpace(req.Reason) == "" {
		writeError(w, http.StatusBadRequest, "Enter a review reason.")
		return
	}
	if err := h.emailFallbackService.RestoreEmailSending(r.Context(), chi.URLParam(r, "id"), middleware.GetUserID(r.Context()), req.Reason); err != nil {
		writeError(w, http.StatusConflict, "Could not restore email. Check the current pause and try again.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "restored"})
}
