package handler

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/service"
)

// PreviewReplyEmail handles POST /inbox/conversations/{id}/reply-email/preview.
// It renders a draft reply as the customer's email without saving anything.
func (h *SupportInboxHandler) PreviewReplyEmail(w http.ResponseWriter, r *http.Request) {
	var req model.SupportReplyEmailPreviewRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	preview, err := h.supportService.PreviewReplyEmail(r.Context(), getWorkspaceID(r), chi.URLParam(r, "id"), middleware.GetUserID(r.Context()), req)
	if err != nil {
		writeReplyEmailError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

// SendReplyTestEmail handles POST /inbox/conversations/{id}/reply-email/test.
// It emails the draft to the signed-in teammate's own verified address.
func (h *SupportInboxHandler) SendReplyTestEmail(w http.ResponseWriter, r *http.Request) {
	var req model.SupportReplyEmailPreviewRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	result, err := h.supportService.SendReplyTestEmail(r.Context(), getWorkspaceID(r), chi.URLParam(r, "id"), middleware.GetUserID(r.Context()), req)
	if err != nil {
		writeReplyEmailError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writeReplyEmailError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrEmailRecipientBlocked):
		writeError(w, http.StatusConflict, "Your email address is marked invalid or blocked, so the test was not sent.")
	case writeDeliveryConflict(w, err):
	case errors.Is(err, service.ErrSupportInboxClearNotFound):
		writeError(w, http.StatusNotFound, "conversation not found")
	case errors.Is(err, service.ErrReplyTestEmailLimit):
		writeError(w, http.StatusTooManyRequests, "You have sent 20 test emails today. Try again tomorrow.")
	case errors.Is(err, service.ErrReplyTestEmailUnverified):
		writeError(w, http.StatusForbidden, "Verify your account email to send test emails.")
	case errors.Is(err, service.ErrReplyEmailDraftInvalid):
		writeError(w, http.StatusBadRequest, "The reply is too long, or the subject has line breaks or more than 500 characters.")
	case errors.Is(err, service.ErrReplyTestEmailEmpty):
		writeError(w, http.StatusBadRequest, "Write a reply before sending a test.")
	case errors.Is(err, service.ErrReplyEmailPreviewUnavailable):
		writeError(w, http.StatusConflict, "Support email is not set up for this workspace.")
	default:
		slog.Error("reply email preview failed", "error", err)
		writeError(w, http.StatusInternalServerError, "Could not prepare the email. Try again.")
	}
}
