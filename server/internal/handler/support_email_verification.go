package handler

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/service"
)

// EmailVerification reads status or offers a code in the active widget session.
func (h *SupportInboxHandler) EmailVerification(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	workspace, id := getWorkspaceID(r), chi.URLParam(r, "id")
	if uuid.Validate(id) != nil {
		writeError(w, http.StatusNotFound, "Conversation unavailable")
		return
	}
	var view service.EmailVerificationStatus
	var err error
	if r.Method == http.MethodPost {
		var body struct {
			ExpectedEmail string `json:"expected_email"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&body) != nil || body.ExpectedEmail == "" {
			writeError(w, http.StatusBadRequest, "The current email address is required.")
			return
		}
		view, err = h.supportService.RequestEmailVerification(r.Context(), workspace, id, body.ExpectedEmail)
	} else {
		view, err = h.supportService.GetEmailVerification(r.Context(), workspace, id)
	}
	if err != nil {
		writeError(w, http.StatusConflict, "Email verification is unavailable. Check the visitor’s address and chat session.")
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// WidgetEmailVerification accepts only the current session's response to a
// teammate-initiated offer. Never log or echo the request.
func (h *SupportInboxWidgetHandler) WidgetEmailVerification(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var in service.WidgetVerificationAction
	id := chi.URLParam(r, "conversationId")
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if uuid.Validate(id) != nil || dec.Decode(&in) != nil || in.SessionToken == "" {
		writeError(w, http.StatusBadRequest, "Invalid verification request.")
		return
	}
	view, err := h.supportService.WidgetEmailVerification(widgetRequestContext(r), id, in)
	if err != nil {
		writeError(w, http.StatusConflict, "Verification is unavailable. You can continue in chat.")
		return
	}
	writeJSON(w, http.StatusOK, view)
}
