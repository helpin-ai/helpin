package handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"gorm.io/gorm"
)

// The private pilot is pinned to one account and verified email. Store only their combined fingerprint in source.
const supportImprovementsReviewer = "62add70ac12f4326454a71cab87845ceee19f946d08c2da42efccb299e9af7aa"

// SupportImprovementsAccess is shared by the /me capability and the preview routes.
type SupportImprovementsAccess struct {
	reviewerFingerprint string
	lookupUser          func(context.Context, string) (*model.User, error)
}

func NewSupportImprovementsAccess(lookupUser func(context.Context, string) (*model.User, error)) SupportImprovementsAccess {
	return SupportImprovementsAccess{reviewerFingerprint: supportImprovementsReviewer, lookupUser: lookupUser}
}

func reviewerFingerprint(userID, email string) string {
	digest := sha256.Sum256([]byte(userID + "\x00" + strings.ToLower(email)))
	return hex.EncodeToString(digest[:])
}

func (a SupportImprovementsAccess) Allows(ctx context.Context) bool {
	if a.lookupUser == nil || !middleware.ClaimsFrom(ctx).IsAppToken() {
		return false
	}
	id, email := middleware.GetUserID(ctx), middleware.GetUserEmail(ctx)
	if reviewerFingerprint(id, email) != a.reviewerFingerprint {
		return false
	}
	user, err := a.lookupUser(ctx, id)
	return err == nil && user != nil && user.ID == id && user.EmailVerifiedAt != nil && strings.EqualFold(user.Email, email)
}

func (a SupportImprovementsAccess) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !a.Allows(r.Context()) {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *SupportCoverageHandler) ListImprovements(w http.ResponseWriter, r *http.Request) {
	if h.improvementActor(w, r) == nil {
		return
	}
	view := r.URL.Query().Get("view")
	if view != "review" && view != "following" {
		writeError(w, 400, "Unknown improvement view")
		return
	}
	item := r.URL.Query().Get("item")
	if item != "" && uuid.Validate(item) != nil {
		writeError(w, 400, "Invalid improvement")
		return
	}
	items, total, err := h.coverageSvc.ListGaps(r.Context(), middleware.GetWorkspaceID(r.Context()), model.SupportCoverageGapFilter{
		ImprovementID: item, ImprovementView: view, ReviewerID: middleware.GetUserID(r.Context()), Page: queryInt(r, "page", 1), PerPage: 20,
	})
	if err != nil {
		writeError(w, 500, "Could not load improvements")
		return
	}
	writeJSON(w, 200, map[string]any{"items": items, "total": total})
}

func (h *SupportCoverageHandler) FollowImprovement(w http.ResponseWriter, r *http.Request) {
	h.setImprovementFollow(w, r, true)
}
func (h *SupportCoverageHandler) UnfollowImprovement(w http.ResponseWriter, r *http.Request) {
	h.setImprovementFollow(w, r, false)
}

func (h *SupportCoverageHandler) setImprovementFollow(w http.ResponseWriter, r *http.Request, follow bool) {
	gapID := chi.URLParam(r, "gapId")
	if _, err := uuid.Parse(gapID); err != nil {
		writeError(w, 400, "Invalid item")
		return
	}
	decision := r.URL.Query().Get("decision")
	if decision == "" {
		decision = "watch"
	}
	if decision != "watch" && decision != "kept_answer" {
		writeError(w, http.StatusBadRequest, "Unknown review decision")
		return
	}
	err := h.coverageSvc.SetImprovementFollow(r.Context(), middleware.GetWorkspaceID(r.Context()), middleware.GetUserID(r.Context()), gapID, follow, decision)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		writeError(w, 404, "Item not found")
		return
	}
	if err != nil {
		writeError(w, 500, "Could not update Following")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *SupportCoverageHandler) ResolveImprovement(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "gapId")
	if _, err := uuid.Parse(id); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid item")
		return
	}
	err := h.coverageSvc.ResolveImprovement(r.Context(), middleware.GetWorkspaceID(r.Context()), middleware.GetUserID(r.Context()), id)
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		writeError(w, http.StatusNotFound, "Item not found")
	case errors.Is(err, repository.ErrGapAlreadyClosed):
		writeError(w, http.StatusConflict, "This item is already closed")
	case err != nil:
		writeError(w, http.StatusInternalServerError, "Could not record the resolution")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
