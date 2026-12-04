//go:build ee

package handler

import (
	"errors"
	"net/http"
	"strings"
	"time"

	eeservice "github.com/helpin-ai/helpin/server/ee/service"
	"github.com/helpin-ai/helpin/server/internal/auth"
)

// ImpersonationAppHandler serves the endpoints the main app calls in a
// "view as user" tab. They sit outside the normal auth middleware, which only
// lets impersonation tokens read, and check the token themselves.
type ImpersonationAppHandler struct {
	service *eeservice.AdminImpersonationService
	jwt     *auth.JWTManager
	limiter *adminSignInLimiter
}

// NewImpersonationAppHandler creates an ImpersonationAppHandler.
func NewImpersonationAppHandler(service *eeservice.AdminImpersonationService, jwt *auth.JWTManager) *ImpersonationAppHandler {
	return &ImpersonationAppHandler{service: service, jwt: jwt, limiter: newAdminSignInLimiter(30, 15*time.Minute)}
}

// Exchange handles POST /api/auth/impersonation/exchange.
func (h *ImpersonationAppHandler) Exchange(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.limiter.allow("ip:" + clientIP(r)) {
		writeErrorCode(w, http.StatusTooManyRequests, "too many attempts; try again later", "rate_limited")
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "invalid request body", "bad_request")
		return
	}
	token, err := h.service.Exchange(r.Context(), req.Code)
	h.write(w, r, token, err)
}

// Refresh handles POST /api/auth/impersonation/refresh.
func (h *ImpersonationAppHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	claims, ok := h.claims(w, r)
	if !ok {
		return
	}
	token, err := h.service.Refresh(r.Context(), claims)
	h.write(w, r, token, err)
}

// End handles POST /api/auth/impersonation/end.
func (h *ImpersonationAppHandler) End(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	claims, ok := h.claims(w, r)
	if !ok {
		return
	}
	if err := h.service.End(r.Context(), claims); err != nil {
		h.write(w, r, nil, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// claims reads an impersonation token from the Authorization header only;
// cookies belong to the operator's own app session and are never used here.
func (h *ImpersonationAppHandler) claims(w http.ResponseWriter, r *http.Request) (*auth.Claims, bool) {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	scheme, token, found := strings.Cut(header, " ")
	if !found || !strings.EqualFold(scheme, "bearer") {
		writeErrorCode(w, http.StatusUnauthorized, "view-as-user token required", "impersonation_invalid")
		return nil, false
	}
	claims, err := h.jwt.ValidateToken(strings.TrimSpace(token))
	if err != nil || !claims.IsImpersonation() || claims.TokenUse != auth.TokenUseAccess {
		writeErrorCode(w, http.StatusUnauthorized, "view-as-user token required", "impersonation_invalid")
		return nil, false
	}
	return claims, true
}

func (h *ImpersonationAppHandler) write(w http.ResponseWriter, r *http.Request, token *eeservice.ImpersonationToken, err error) {
	if errors.Is(err, eeservice.ErrImpersonationInvalid) {
		writeErrorCode(w, http.StatusUnauthorized, err.Error(), "impersonation_invalid")
		return
	}
	respond(w, r, http.StatusOK, token, err)
}
