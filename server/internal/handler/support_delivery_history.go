package handler

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/helpin-ai/helpin/server/internal/service"
)

func (h *SupportInboxHandler) EmailDelivery(crm bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		result, err := h.supportService.DeliveryHistory(r.Context(), getWorkspaceID(r), chi.URLParam(r, "id"), crm)
		if err != nil {
			writeError(w, http.StatusNotFound, "Email activity is unavailable.")
			return
		}
		writeJSON(w, http.StatusOK, result)
	}
}
func (h *SupportInboxHandler) UnblockDelivery(crm bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req service.UnblockEmailRequest
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "Invalid request.")
			return
		}
		if err := h.supportService.UnblockDelivery(r.Context(), getWorkspaceID(r), chi.URLParam(r, "id"), chi.URLParam(r, "version"), crm, req); err != nil {
			switch {
			case errors.Is(err, service.ErrProviderSuppression):
				writeJSON(w, http.StatusConflict, map[string]string{"code": "email_provider_suppressed", "error": "Postmark still blocks this address. Ask your Helpin operator to review it, then check again."})
			case errors.Is(err, service.ErrProviderCheck):
				writeError(w, http.StatusServiceUnavailable, "Couldn’t verify delivery with Postmark. The address is still blocked.")
			default:
				writeError(w, http.StatusConflict, "Could not verify the current block. Refresh and check email activity.")
			}
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"unblocked": true})
	}
}
func (h *SupportInboxHandler) QueueEmailAttempt(w http.ResponseWriter, r *http.Request) {
	var req service.EmailAttemptRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid request.")
		return
	}
	if err := h.supportService.QueueEmailAttempt(r.Context(), getWorkspaceID(r), chi.URLParam(r, "id"), chi.URLParam(r, "msg_id"), req); err != nil {
		writeError(w, http.StatusConflict, "Delivery changed. Check message activity before sending.")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"queued": true})
}
