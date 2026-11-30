package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/querybuilder"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/service"
)

// CRMContactHandler handles CRM contact HTTP endpoints.
type CRMContactHandler struct {
	contactService *service.CRMContactService
	authz          *authorization.AuthzService
}

// SetAuthorization lets the handler recognize support admins, who alone may
// change the email of or delete a contact with a customer portal decision.
func (h *CRMContactHandler) SetAuthorization(authz *authorization.AuthzService) *CRMContactHandler {
	h.authz = authz
	return h
}

// withPortalAccessAuthority marks support admin requests for the contact
// repository's portal guard.
func (h *CRMContactHandler) withPortalAccessAuthority(r *http.Request) context.Context {
	actor := authorization.GetActor(r.Context())
	if h.authz != nil && actor != nil && h.authz.Can(actor, authorization.PermSupportAdmin) {
		return repository.WithPortalAccessAuthority(r.Context())
	}
	return r.Context()
}

// NewCRMContactHandler creates a new CRMContactHandler.
func NewCRMContactHandler(contactService *service.CRMContactService) *CRMContactHandler {
	return &CRMContactHandler{contactService: contactService}
}

func writeCRMContactError(w http.ResponseWriter, err error) {
	var entitlementErr *service.EntitlementError
	if errors.As(err, &entitlementErr) {
		writeError(w, http.StatusPaymentRequired, entitlementErr.Error())
		return
	}
	writeError(w, http.StatusInternalServerError, err.Error())
}

// List handles GET /api/crm/contacts.
func (h *CRMContactHandler) List(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	queryFilters, err := queryFilterGroup(r, "filters")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid filters query")
		return
	}
	filters := model.CRMContactListFilters{
		LifecycleStage: queryStringPtr(r, "lifecycle_stage"),
		LeadStatus:     queryStringPtr(r, "lead_status"),
		OwnerMemberID:  queryStringPtr(r, "owner_member_id"),
		Search:         queryStringPtr(r, "search"),
		Query:          queryFilters,
	}
	pagination := queryPagination(r)

	contacts, total, err := h.contactService.List(r.Context(), workspaceID, filters, pagination)
	if err != nil {
		var validationErr *querybuilder.ValidationError
		if errors.As(err, &validationErr) {
			writeError(w, http.StatusBadRequest, validationErr.Error())
			return
		}
		writeCRMContactError(w, err)
		return
	}
	if contacts == nil {
		contacts = []model.CRMContact{}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"data":  contacts,
		"total": total,
		"page":  pagination.Page,
	})
}

// Create handles POST /api/crm/contacts.
func (h *CRMContactHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req model.CreateCRMContactRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = getWorkspaceID(r)
	}
	contact, err := h.contactService.Create(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, contact)
}

// Seed handles POST /api/crm/contacts/seed.
func (h *CRMContactHandler) Seed(w http.ResponseWriter, r *http.Request) {
	var req model.SeedCRMContactsRequest
	if err := decodeJSON(r, &req); err != nil && r.ContentLength > 0 {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = getWorkspaceID(r)
	}
	result, err := h.contactService.Seed(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

// Get handles GET /api/crm/contacts/{id}.
func (h *CRMContactHandler) Get(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	contact, err := h.contactService.GetByID(r.Context(), id)
	if err != nil {
		var entitlementErr *service.EntitlementError
		if errors.As(err, &entitlementErr) {
			writeError(w, http.StatusPaymentRequired, entitlementErr.Error())
			return
		}
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if contact == nil || contact.WorkspaceID != getWorkspaceID(r) {
		writeError(w, http.StatusNotFound, "contact not found")
		return
	}
	writeJSON(w, http.StatusOK, contact)
}

// ListTimeline handles GET /api/crm/contacts/{id}/timeline.
func (h *CRMContactHandler) ListTimeline(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	contactID := chi.URLParam(r, "id")
	page, err := h.contactService.ListTimeline(
		r.Context(),
		workspaceID,
		contactID,
		r.URL.Query().Get("filter"),
		r.URL.Query().Get("cursor"),
		queryInt(r, "limit", 25),
	)
	if err != nil {
		var entitlementErr *service.EntitlementError
		if errors.As(err, &entitlementErr) {
			writeError(w, http.StatusPaymentRequired, entitlementErr.Error())
			return
		}
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "invalid timeline") || strings.Contains(err.Error(), "required") {
			status = http.StatusBadRequest
		} else if strings.Contains(err.Error(), "contact not found") {
			status = http.StatusNotFound
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// Update handles PUT /api/crm/contacts/{id}.
func (h *CRMContactHandler) Update(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req model.UpdateCRMContactRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	var actorUserID, actorMemberID string
	if actor := authorization.GetActor(r.Context()); actor != nil {
		actorUserID = actor.UserID
		actorMemberID = actor.WorkspaceMemberID
	}
	contact, err := h.contactService.UpdateWithActor(h.withPortalAccessAuthority(r), id, req, actorUserID, actorMemberID)
	if errors.Is(err, repository.ErrPortalProtectedContact) {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, contact)
}

// SetCustomFields handles PATCH /api/crm/contacts/{id}/custom-properties:
// defined field values, key by key; null clears a field.
func (h *CRMContactHandler) SetCustomFields(w http.ResponseWriter, r *http.Request) {
	var req model.SetCustomFieldValuesRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := h.contactService.SetCustomFieldValues(r.Context(), getWorkspaceID(r), chi.URLParam(r, "id"), middleware.GetUserID(r.Context()), req.Values); err != nil {
		writeCustomFieldError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Delete handles DELETE /api/crm/contacts/{id}.
func (h *CRMContactHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.contactService.Delete(h.withPortalAccessAuthority(r), getWorkspaceID(r), id); errors.Is(err, repository.ErrPortalProtectedContact) {
		writeError(w, http.StatusForbidden, err.Error())
		return
	} else if err != nil {
		slog.ErrorContext(r.Context(), "contact anonymization failed", "workspace_id", getWorkspaceID(r), "contact_id", id, "error", err)
		writeError(w, http.StatusBadRequest, "Could not delete contact. No changes were made.")
		return
	}
	writeJSON(w, http.StatusOK, model.MessageResponse{Message: "contact deleted; linked support identity anonymized"})
}

// FilterOptions handles GET /api/crm/contacts/filter-options. It returns the
// custom property keys in use on contacts, with their common values.
func (h *CRMContactHandler) FilterOptions(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	options, err := h.contactService.FilterOptions(r.Context(), workspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load contact filter options")
		return
	}
	writeJSON(w, http.StatusOK, options)
}
