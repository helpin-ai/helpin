package handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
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
	switch view {
	case "needs_action", "resolved", "ignored", "review", "following":
	default:
		writeError(w, 400, "Unknown improvement view")
		return
	}
	item := r.URL.Query().Get("item")
	if item != "" && uuid.Validate(item) != nil {
		writeError(w, 400, "Invalid improvement")
		return
	}
	if view != "review" && view != "following" {
		filter, valid := parseImprovementFilter(r.URL.Query())
		if !valid {
			writeError(w, http.StatusBadRequest, "Invalid improvement filters")
			return
		}
		page, err := h.coverageSvc.ListImprovements(r.Context(), filter)
		if err != nil {
			writeError(w, 500, "Could not load improvements")
			return
		}
		writeJSON(w, http.StatusOK, page)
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

func parseImprovementFilter(q url.Values) (model.ImprovementFilter, bool) {
	f := model.ImprovementFilter{View: q.Get("view"), Item: q.Get("item"), Sort: q.Get("sort"), Search: strings.TrimSpace(q.Get("q")), Page: 1}
	if v := q.Get("page"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 1_000_000 {
			return f, false
		}
		f.Page = n
	}
	if len([]rune(f.Search)) > 200 || strings.ContainsRune(f.Search, 0) || !slices.Contains([]string{"", "priority", "newest", "oldest", "alpha"}, f.Sort) {
		return f, false
	}
	for _, key := range []string{"category", "work"} {
		allowed := []string{"knowledge", "bug", "data", "action", "policy", "other"}
		values := &f.Categories
		if key == "work" {
			allowed = []string{"review", "draft", "unpublished_changes", "published", "task", "backlog", "started", "done", "none"}
			values = &f.Work
		}
		for _, value := range q[key] {
			if !slices.Contains(allowed, value) {
				return f, false
			}
			if !slices.Contains(*values, value) {
				*values = append(*values, value)
			}
		}
	}
	return f, true
}

func (h *SupportCoverageHandler) GetImprovement(w http.ResponseWriter, r *http.Request) {
	actor := h.improvementActor(w, r)
	if actor == nil {
		return
	}
	detail, err := h.coverageSvc.GetImprovement(r.Context(), actor.WorkspaceID, chi.URLParam(r, "gapId"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not load improvement")
		return
	}
	if detail == nil {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, detail)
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
	ctx := r.Context()
	writeImprovementDecision(w, h.coverageSvc.ResolveImprovement(ctx, middleware.GetWorkspaceID(ctx), middleware.GetUserID(ctx), id))
}

func (h *SupportCoverageHandler) IgnoreImprovement(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Reason string `json:"reason"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid reason")
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if len([]rune(reason)) > 500 {
		writeError(w, http.StatusBadRequest, "Use 500 characters or fewer")
		return
	}
	ctx := r.Context()
	writeImprovementDecision(w, h.coverageSvc.RejectGap(ctx, middleware.GetWorkspaceID(ctx), chi.URLParam(r, "gapId"), middleware.GetUserID(ctx), &reason))
}

func (h *SupportCoverageHandler) RestoreImprovement(from string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		writeImprovementDecision(w, h.coverageSvc.RestoreImprovement(ctx, middleware.GetWorkspaceID(ctx), middleware.GetUserID(ctx), chi.URLParam(r, "gapId"), from))
	}
}

func writeImprovementDecision(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		writeError(w, http.StatusNotFound, "Item not found")
	case errors.Is(err, repository.ErrGapAlreadyClosed):
		writeError(w, http.StatusConflict, "This improvement has changed. Refresh and try again.")
	case err != nil:
		writeError(w, http.StatusInternalServerError, "Could not update the improvement")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
