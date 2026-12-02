//go:build ee

package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/helpin-ai/helpin/server/ee/demo"
	eerepository "github.com/helpin-ai/helpin/server/ee/repository"
	eeservice "github.com/helpin-ai/helpin/server/ee/service"
)

// AdminConsoleHandler serves the admin console's user, organization,
// workspace and audit endpoints.
type AdminConsoleHandler struct {
	users     *eeservice.AdminUserService
	directory *eeservice.AdminDirectoryService
}

// NewAdminConsoleHandler creates an AdminConsoleHandler.
func NewAdminConsoleHandler(users *eeservice.AdminUserService, directory *eeservice.AdminDirectoryService) *AdminConsoleHandler {
	return &AdminConsoleHandler{users: users, directory: directory}
}

type adminReasonRequest struct {
	Reason string `json:"reason"`
}

type adminBillingSyncResponse struct {
	Results []eeservice.BillingEmailSyncResult `json:"results"`
}

// ListUsers handles GET /api/admin/users.
func (h *AdminConsoleHandler) ListUsers(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	page, err := h.users.SearchUsers(r.Context(), query.Get("q"), query.Get("status"), query.Get("cursor"), queryLimit(r))
	respond(w, r, http.StatusOK, page, err)
}

// GetUser handles GET /api/admin/users/{id}.
func (h *AdminConsoleHandler) GetUser(w http.ResponseWriter, r *http.Request) {
	user, err := h.users.GetUser(r.Context(), chi.URLParam(r, "id"))
	respond(w, r, http.StatusOK, user, err)
}

// ChangeEmail handles PATCH /api/admin/users/{id}/email.
func (h *AdminConsoleHandler) ChangeEmail(w http.ResponseWriter, r *http.Request) {
	var req eeservice.AdminEmailChangeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "invalid request body", "bad_request")
		return
	}
	result, err := h.users.ChangeEmail(r.Context(), actorFrom(r), chi.URLParam(r, "id"), req)
	respond(w, r, http.StatusOK, result, err)
}

// RetryBillingEmailSync handles POST /api/admin/users/{id}/billing-email-sync.
func (h *AdminConsoleHandler) RetryBillingEmailSync(w http.ResponseWriter, r *http.Request) {
	var req adminReasonRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "invalid request body", "bad_request")
		return
	}
	results, err := h.users.RetryBillingEmailSync(r.Context(), actorFrom(r), chi.URLParam(r, "id"), req.Reason)
	respond(w, r, http.StatusOK, adminBillingSyncResponse{Results: results}, err)
}

// RevokeSessions handles POST /api/admin/users/{id}/sessions/revoke.
func (h *AdminConsoleHandler) RevokeSessions(w http.ResponseWriter, r *http.Request) {
	h.reasonAction(w, r, h.users.RevokeSessions)
}

// SendPasswordReset handles POST /api/admin/users/{id}/password-reset.
func (h *AdminConsoleHandler) SendPasswordReset(w http.ResponseWriter, r *http.Request) {
	h.reasonAction(w, r, h.users.SendPasswordReset)
}

// ResetTwoFactor handles POST /api/admin/users/{id}/2fa/reset.
func (h *AdminConsoleHandler) ResetTwoFactor(w http.ResponseWriter, r *http.Request) {
	h.reasonAction(w, r, h.users.ResetTwoFactor)
}

// RemovePasskeys handles POST /api/admin/users/{id}/passkeys/remove.
func (h *AdminConsoleHandler) RemovePasskeys(w http.ResponseWriter, r *http.Request) {
	h.reasonAction(w, r, h.users.RemovePasskeys)
}

// Suspend handles POST /api/admin/users/{id}/suspend.
func (h *AdminConsoleHandler) Suspend(w http.ResponseWriter, r *http.Request) {
	h.reasonAction(w, r, h.users.Suspend)
}

// Unsuspend handles POST /api/admin/users/{id}/unsuspend.
func (h *AdminConsoleHandler) Unsuspend(w http.ResponseWriter, r *http.Request) {
	h.reasonAction(w, r, h.users.Unsuspend)
}

func (h *AdminConsoleHandler) reasonAction(w http.ResponseWriter, r *http.Request, action func(ctx context.Context, actor eeservice.AdminActor, userID, reason string) error) {
	var req adminReasonRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "invalid request body", "bad_request")
		return
	}
	userID := chi.URLParam(r, "id")
	if err := action(r.Context(), actorFrom(r), userID, req.Reason); err != nil {
		respond(w, r, http.StatusOK, nil, err)
		return
	}
	user, err := h.users.GetUser(r.Context(), userID)
	respond(w, r, http.StatusOK, user, err)
}

// ListOrganizations handles GET /api/admin/organizations.
func (h *AdminConsoleHandler) ListOrganizations(w http.ResponseWriter, r *http.Request) {
	page, err := h.directory.ListOrganizations(r.Context(), r.URL.Query().Get("q"), r.URL.Query().Get("cursor"), queryLimit(r))
	respond(w, r, http.StatusOK, page, err)
}

// GetOrganization handles GET /api/admin/organizations/{id}.
func (h *AdminConsoleHandler) GetOrganization(w http.ResponseWriter, r *http.Request) {
	org, err := h.directory.GetOrganization(r.Context(), chi.URLParam(r, "id"))
	respond(w, r, http.StatusOK, org, err)
}

// ListWorkspaces handles GET /api/admin/workspaces.
func (h *AdminConsoleHandler) ListWorkspaces(w http.ResponseWriter, r *http.Request) {
	page, err := h.directory.ListWorkspaces(r.Context(), r.URL.Query().Get("q"), r.URL.Query().Get("cursor"), queryLimit(r))
	respond(w, r, http.StatusOK, page, err)
}

// GetWorkspace handles GET /api/admin/workspaces/{id}.
func (h *AdminConsoleHandler) GetWorkspace(w http.ResponseWriter, r *http.Request) {
	workspace, err := h.directory.GetWorkspace(r.Context(), chi.URLParam(r, "id"))
	respond(w, r, http.StatusOK, workspace, err)
}

// ListAuditEvents handles GET /api/admin/audit-events.
func (h *AdminConsoleHandler) ListAuditEvents(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	filter := eerepository.AdminAuditFilter{
		ActorUserID: query.Get("actor_id"),
		TargetType:  query.Get("target_type"),
		TargetID:    query.Get("target_id"),
		Action:      query.Get("action"),
	}
	page, err := h.directory.ListAuditEvents(r.Context(), filter, query.Get("cursor"), queryLimit(r))
	respond(w, r, http.StatusOK, page, err)
}

func queryLimit(r *http.Request) int {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	return limit
}

// respond writes data, or translates a service error into a safe response.
func respond(w http.ResponseWriter, r *http.Request, status int, data any, err error) {
	if err == nil {
		writeJSON(w, status, data)
		return
	}
	for _, mapping := range []struct {
		target error
		status int
		code   string
	}{
		{eerepository.ErrAdminNotFound, http.StatusNotFound, "not_found"},
		{eerepository.ErrAdminEmailTaken, http.StatusConflict, "email_taken"},
		{eerepository.ErrAdminEmailUnchanged, http.StatusBadRequest, "email_unchanged"},
		{eerepository.ErrAdminCursorInvalid, http.StatusBadRequest, "invalid_cursor"},
		{eeservice.ErrAdminInvalidEmail, http.StatusBadRequest, "invalid_email"},
		{eeservice.ErrAdminReasonRequired, http.StatusBadRequest, "reason_required"},
		{eeservice.ErrAdminReasonTooLong, http.StatusBadRequest, "reason_too_long"},
		{eeservice.ErrAdminSelfAction, http.StatusForbidden, "self_action_forbidden"},
		{eeservice.ErrAdminNothingToSync, http.StatusConflict, "nothing_to_sync"},
		{eeservice.ErrAdminEmailDelivery, http.StatusBadGateway, "email_delivery_failed"},
		{eeservice.ErrAdminProtectedUser, http.StatusForbidden, "protected_user"},
		{eeservice.ErrAdminUserSuspended, http.StatusConflict, "user_suspended"},
		{eeservice.ErrImpersonationInvalid, http.StatusUnauthorized, "impersonation_invalid"},
		{demo.ErrDemoNotFound, http.StatusNotFound, "not_found"},
		{demo.ErrUnavailable, http.StatusNotFound, "demos_unavailable"},
	} {
		if errors.Is(err, mapping.target) {
			writeErrorCode(w, mapping.status, err.Error(), mapping.code)
			return
		}
	}
	var inputErr *demo.InputError
	if errors.As(err, &inputErr) {
		writeErrorCode(w, http.StatusBadRequest, inputErr.Message, "bad_request")
		return
	}
	slog.ErrorContext(r.Context(), "admin request failed", "path", r.URL.Path, "error", err)
	writeErrorCode(w, http.StatusInternalServerError, "the admin request failed", "internal_error")
}
