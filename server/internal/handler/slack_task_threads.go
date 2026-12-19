package handler

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/service"
)

func threadResponse(w http.ResponseWriter, r *http.Request, out any, err error) {
	switch {
	case errors.Is(err, service.ErrChannelWebhookUnauthorized):
		writeError(w, http.StatusForbidden, "You cannot access this task.")
	case errors.Is(err, service.ErrChannelInvalid):
		writeError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), service.ErrChannelInvalid.Error()+": "))
	case errors.Is(err, repository.ErrSlackThreadChanged):
		writeError(w, http.StatusConflict, "This thread is already linked elsewhere or its settings changed. Refresh and try again.")
	default:
		slackResponse(w, r, out, err)
	}
}

func (h *SlackHandler) TaskThreads(w http.ResponseWriter, r *http.Request) {
	out, err := h.s.TaskThreads(r.Context(), getWorkspaceID(r), chi.URLParam(r, "id"))
	threadResponse(w, r, out, err)
}

func (h *SlackHandler) SaveTaskThread(w http.ResponseWriter, r *http.Request) {
	var in model.SlackTaskThreadInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, 400, "Invalid Slack thread settings.")
		return
	}
	err := h.s.SaveTaskThread(r.Context(), getWorkspaceID(r), chi.URLParam(r, "id"), chi.URLParam(r, "link"), in)
	threadResponse(w, r, true, err)
}

func (h *SlackHandler) RemoveTaskThread(w http.ResponseWriter, r *http.Request) {
	err := h.s.RemoveTaskThread(r.Context(), getWorkspaceID(r), chi.URLParam(r, "id"), chi.URLParam(r, "link"))
	threadResponse(w, r, true, err)
}
