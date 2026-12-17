//go:build ee

package handler

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/helpin-ai/helpin/server/ee/demo"
	eerepository "github.com/helpin-ai/helpin/server/ee/repository"
	eeservice "github.com/helpin-ai/helpin/server/ee/service"
)

// maxAdminBody bounds request bodies the admin handlers read themselves.
const maxAdminBody = 64 << 10

// AdminOpsHandler serves recovery, billing, demo and view-as-user endpoints.
type AdminOpsHandler struct {
	directory     *eeservice.AdminDirectoryService
	billing       *eeservice.AdminBillingService
	demos         *demo.Service
	impersonation *eeservice.AdminImpersonationService
}

// NewAdminOpsHandler creates an AdminOpsHandler. billing and demos may be nil
// when those features are off.
func NewAdminOpsHandler(directory *eeservice.AdminDirectoryService, billing *eeservice.AdminBillingService, demos *demo.Service, impersonation *eeservice.AdminImpersonationService) *AdminOpsHandler {
	return &AdminOpsHandler{directory: directory, billing: billing, demos: demos, impersonation: impersonation}
}

func (h *AdminOpsHandler) RecoverInbound(shared http.HandlerFunc) http.HandlerFunc {
	return h.auditedEmailAction(shared, eeservice.AdminActionInboundRecover)
}

func (h *AdminOpsHandler) ReactivateBounce(shared http.HandlerFunc) http.HandlerFunc {
	return h.auditedEmailAction(shared, eeservice.AdminActionBounceReactivate)
}

// Record the operator and reason before invoking a shared write handler.
func (h *AdminOpsHandler) auditedEmailAction(shared http.HandlerFunc, action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, maxAdminBody))
		if err != nil {
			writeErrorCode(w, http.StatusBadRequest, "invalid request body", "bad_request")
			return
		}
		var req struct {
			Reason         string `json:"reason"`
			ConversationID string `json:"conversation_id"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			writeErrorCode(w, http.StatusBadRequest, "invalid request body", "bad_request")
			return
		}
		id := chi.URLParam(r, "id")
		if action == eeservice.AdminActionEmailRestore {
			err = h.directory.RecordAction(r.Context(), actorFrom(r), action, "email_pause", id, req.Reason, nil)
		} else if action == eeservice.AdminActionBounceReactivate {
			err = h.directory.RecordAction(r.Context(), actorFrom(r), action, "email_webhook", id, req.Reason, nil)
		} else {
			err = h.directory.RecordInboundRecovery(r.Context(), actorFrom(r), id, req.ConversationID, req.Reason)
		}
		if err != nil {
			respond(w, r, http.StatusOK, nil, err)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		shared(w, r)
	}
}

// WorkspaceBilling handles GET /api/admin/workspaces/{id}/billing.
func (h *AdminOpsHandler) WorkspaceBilling(w http.ResponseWriter, r *http.Request) {
	if !h.billingAvailable(w) {
		return
	}
	result, err := h.billing.WorkspaceBilling(r.Context(), chi.URLParam(r, "id"))
	respond(w, r, http.StatusOK, result, err)
}

// WorkspaceUsage handles GET /api/admin/workspaces/{id}/usage.
func (h *AdminOpsHandler) WorkspaceUsage(w http.ResponseWriter, r *http.Request) {
	if !h.billingAvailable(w) {
		return
	}
	q := r.URL.Query()
	result, err := h.billing.WorkspaceUsage(r.Context(), chi.URLParam(r, "id"), q.Get("period"), q.Get("mode"), q.Get("start"), q.Get("end"))
	respond(w, r, http.StatusOK, result, err)
}

// OrganizationBilling handles GET /api/admin/organizations/{id}/billing.
func (h *AdminOpsHandler) OrganizationBilling(w http.ResponseWriter, r *http.Request) {
	if !h.billingAvailable(w) {
		return
	}
	result, err := h.billing.OrganizationBilling(r.Context(), chi.URLParam(r, "id"))
	respond(w, r, http.StatusOK, result, err)
}

// ListDemos handles GET /api/admin/demos.
func (h *AdminOpsHandler) ListDemos(w http.ResponseWriter, r *http.Request) {
	if !h.demosAvailable(w) {
		return
	}
	after, err := eerepository.DecodeAdminCursor(r.URL.Query().Get("cursor"))
	if err != nil {
		respond(w, r, http.StatusOK, nil, err)
		return
	}
	limit := queryLimit(r)
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	views, err := h.demos.AdminList(r.Context(), r.URL.Query().Get("status"), after, limit+1)
	if err != nil {
		respond(w, r, http.StatusOK, nil, err)
		return
	}
	page := eeservice.AdminPage[demo.AdminView]{Data: views}
	if len(views) > limit {
		page.Data = views[:limit]
		last := views[limit-1]
		page.NextCursor = eerepository.EncodeAdminCursor(last.CreatedAt, last.ID)
	}
	writeJSON(w, http.StatusOK, page)
}

// GetDemo handles GET /api/admin/demos/{id}.
func (h *AdminOpsHandler) GetDemo(w http.ResponseWriter, r *http.Request) {
	if !h.demosAvailable(w) {
		return
	}
	view, err := h.demos.AdminGet(r.Context(), chi.URLParam(r, "id"))
	respond(w, r, http.StatusOK, view, err)
}

// RefreshDemo handles POST /api/admin/demos/{id}/refresh.
func (h *AdminOpsHandler) RefreshDemo(w http.ResponseWriter, r *http.Request) {
	if !h.demosAvailable(w) {
		return
	}
	var req adminReasonRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "invalid request body", "bad_request")
		return
	}
	demoID := chi.URLParam(r, "id")
	if err := h.directory.RecordAction(r.Context(), actorFrom(r), eeservice.AdminActionDemoRefresh, "demo", demoID, req.Reason, nil); err != nil {
		respond(w, r, http.StatusOK, nil, err)
		return
	}
	view, err := h.demos.AdminRefresh(r.Context(), demoID)
	respond(w, r, http.StatusOK, view, err)
}

type adminImpersonationRequest struct {
	Reason          string `json:"reason"`
	DurationMinutes int    `json:"duration_minutes"`
}

// StartImpersonation handles POST /api/admin/users/{id}/impersonation.
func (h *AdminOpsHandler) StartImpersonation(w http.ResponseWriter, r *http.Request) {
	var req adminImpersonationRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "invalid request body", "bad_request")
		return
	}
	start, err := h.impersonation.Start(r.Context(), actorFrom(r), chi.URLParam(r, "id"), req.Reason, req.DurationMinutes)
	respond(w, r, http.StatusCreated, start, err)
}

// ListImpersonations handles GET /api/admin/impersonations.
func (h *AdminOpsHandler) ListImpersonations(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, err := h.impersonation.List(r.Context(), q.Get("actor_id"), q.Get("target_id"), q.Get("active") == "true", q.Get("cursor"), queryLimit(r))
	respond(w, r, http.StatusOK, page, err)
}

// EndImpersonation handles POST /api/admin/impersonations/{id}/end.
func (h *AdminOpsHandler) EndImpersonation(w http.ResponseWriter, r *http.Request) {
	var req adminReasonRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "invalid request body", "bad_request")
		return
	}
	if err := h.impersonation.EndByAdmin(r.Context(), actorFrom(r), chi.URLParam(r, "id"), req.Reason); err != nil {
		respond(w, r, http.StatusOK, nil, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *AdminOpsHandler) billingAvailable(w http.ResponseWriter) bool {
	if h.billing == nil {
		writeErrorCode(w, http.StatusNotFound, "billing is not available", "billing_unavailable")
		return false
	}
	return true
}

func (h *AdminOpsHandler) demosAvailable(w http.ResponseWriter) bool {
	if h.demos == nil {
		writeErrorCode(w, http.StatusNotFound, "demo provisioning is off", "demos_unavailable")
		return false
	}
	return true
}
