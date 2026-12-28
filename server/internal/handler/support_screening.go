package handler

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/service"
)

// ReviewSupportMessages records the human outcome for selected messages in a conversation.
func (h *SupportInboxHandler) ReviewSupportMessages(w http.ResponseWriter, r *http.Request) {
	var body struct {
		MessageIDs []string `json:"message_ids"`
		Resolution string   `json:"resolution"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid review request")
		return
	}
	for _, id := range body.MessageIDs {
		if uuid.Validate(id) != nil {
			writeError(w, http.StatusBadRequest, "Invalid message ID")
			return
		}
	}
	err := h.supportService.ReviewSupportMessages(r.Context(), getWorkspaceID(r), chi.URLParam(r, "id"), body.MessageIDs, body.Resolution)
	switch {
	case errors.Is(err, service.ErrInvalidScreeningReview):
		writeError(w, http.StatusBadRequest, "Select up to 100 messages and choose legitimate or unwanted")
	case errors.Is(err, service.ErrSupportConversationUnavailable):
		writeError(w, http.StatusNotFound, "The selected messages are unavailable for review")
	case err != nil:
		writeError(w, http.StatusInternalServerError, "Could not record this review")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// SupportScreeningCounts returns aggregate outcomes for the past seven days.
func (h *SupportInboxHandler) SupportScreeningCounts(w http.ResponseWriter, r *http.Request) {
	counts, err := h.supportService.SupportScreeningCounts(r.Context(), getWorkspaceID(r))
	if errors.Is(err, service.ErrSupportConversationUnavailable) {
		writeError(w, http.StatusForbidden, "Screening reports unavailable")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not load screening counts")
		return
	}
	writeJSON(w, http.StatusOK, counts)
}
