package handler

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/service"
)

func writeRedirectError(w http.ResponseWriter, err error, status int) {
	var validation service.RedirectValidationError
	if errors.As(err, &validation) {
		writeError(w, status, validation.Error())
		return
	}
	if errors.Is(err, service.ErrDocsRedirectNotFound) {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeError(w, http.StatusInternalServerError, "could not complete the redirect operation")
}

func (h *DocsHandler) RedirectTargets(w http.ResponseWriter, r *http.Request) {
	items, err := h.helpcenterSvc.RedirectTargets(r.Context(), middleware.GetWorkspaceID(r.Context()))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load public pages")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (h *DocsHandler) PreviewRedirects(w http.ResponseWriter, r *http.Request) {
	h.redirectCSV(w, r, false)
}

func (h *DocsHandler) ApplyRedirects(w http.ResponseWriter, r *http.Request) {
	h.redirectCSV(w, r, true)
}

func (h *DocsHandler) redirectCSV(w http.ResponseWriter, r *http.Request, apply bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	var req model.DocsRedirectImportRequest
	if err := decodeJSON(r, &req); err != nil || req.CSV == "" {
		writeError(w, http.StatusBadRequest, "a CSV is required")
		return
	}
	ws := middleware.GetWorkspaceID(r.Context())
	var result any
	var err error
	if apply {
		result, err = h.helpcenterSvc.ApplyRedirects(r.Context(), ws, req)
	} else {
		result, err = h.helpcenterSvc.PreviewRedirects(r.Context(), ws, req)
	}
	if err != nil {
		writeRedirectError(w, err, http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *DocsHandler) RedirectImports(w http.ResponseWriter, r *http.Request) {
	items, err := h.helpcenterSvc.RedirectImports(r.Context(), middleware.GetWorkspaceID(r.Context()))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load import history")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (h *DocsHandler) RedirectBackup(w http.ResponseWriter, r *http.Request) {
	item, err := h.helpcenterSvc.RedirectBackup(r.Context(), middleware.GetWorkspaceID(r.Context()), chi.URLParam(r, "import_id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "redirect backup not found")
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *DocsHandler) RestoreRedirects(w http.ResponseWriter, r *http.Request) {
	err := h.helpcenterSvc.RestoreRedirects(r.Context(), middleware.GetWorkspaceID(r.Context()), chi.URLParam(r, "import_id"))
	if err != nil {
		writeRedirectError(w, err, http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, model.MessageResponse{Message: "redirects restored"})
}
