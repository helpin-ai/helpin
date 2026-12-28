package handler

import (
	"errors"
	"net/http"
	"strconv"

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
			case errors.Is(err, service.ErrPostmarkComplaint):
				writeJSON(w, http.StatusConflict, map[string]string{"code": "postmark_spam_complaint", "error": "Postmark recorded a spam complaint. This address can’t be unblocked here."})
			case errors.Is(err, service.ErrPostmarkManual):
				writeJSON(w, http.StatusConflict, map[string]string{"code": "postmark_manual_block", "error": "A manual block in Postmark needs review."})
			case errors.Is(err, service.ErrProviderSuppression):
				writeJSON(w, http.StatusConflict, map[string]string{"code": "email_provider_suppressed", "error": "Postmark still blocks this address. We couldn’t verify a hard bounce for this workspace."})
			case errors.Is(err, service.ErrProviderCheck):
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{"code": "email_provider_check_failed", "error": "We couldn’t check delivery with Postmark. Try again in a moment."})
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

// EmailHealth serves the inbox pause indicator or an admin-only review page.
func (h *SupportInboxHandler) EmailHealth(details bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		if offset < 0 || offset > 1000000 {
			writeError(w, http.StatusBadRequest, "Invalid offset.")
			return
		}
		v, err := h.supportService.EmailHealth(r.Context(), getWorkspaceID(r), details, offset)
		if err != nil {
			if errors.Is(err, service.ErrDeliveryUnavailable) {
				writeError(w, http.StatusForbidden, "Email delivery is unavailable.")
				return
			}
			writeError(w, http.StatusServiceUnavailable, "Could not load email delivery.")
			return
		}
		writeJSON(w, http.StatusOK, v)
	}
}

// WorkspaceEmailDelivery uses a request body so recipient searches stay out of URLs.
func (h *SupportInboxHandler) WorkspaceEmailDelivery(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	var f service.EmailDeliveryFilter
	if err := decodeJSON(r, &f); err != nil ||
		(f.Tab != "blocks" && f.Tab != "recent") ||
		(f.Source != "all" && f.Source != "support" && f.Source != "crm") ||
		(f.Period != "day" && f.Period != "week") ||
		f.Offset < 0 || f.Offset > 1000000 || len(f.Search) > 512 {
		writeError(w, http.StatusBadRequest, "Invalid email delivery filter.")
		return
	}
	result, err := h.supportService.WorkspaceEmailDelivery(r.Context(), getWorkspaceID(r), f)
	if errors.Is(err, service.ErrDeliveryUnavailable) {
		writeError(w, http.StatusForbidden, "Email delivery is unavailable.")
		return
	}
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "Could not load email delivery.")
		return
	}
	writeJSON(w, http.StatusOK, result)
}
