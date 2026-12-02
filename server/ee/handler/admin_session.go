//go:build ee

package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	eeservice "github.com/helpin-ai/helpin/server/ee/service"
	"github.com/helpin-ai/helpin/server/internal/auth"
)

// Sign-in attempts allowed per client IP and per email in each window.
const (
	adminSignInLimit  = 10
	adminSignInWindow = 15 * time.Minute
)

// AdminSessionHandler serves admin console sign-in, refresh, step-up,
// sign-out and the current operator.
type AdminSessionHandler struct {
	sessions *eeservice.AdminSessionService
	gate     *AdminGate
	limiter  *adminSignInLimiter
}

// NewAdminSessionHandler creates an AdminSessionHandler. The gate supplies
// the cookie names and attributes for the admin origin.
func NewAdminSessionHandler(sessions *eeservice.AdminSessionService, gate *AdminGate) *AdminSessionHandler {
	return &AdminSessionHandler{sessions: sessions, gate: gate, limiter: newAdminSignInLimiter(adminSignInLimit, adminSignInWindow)}
}

type adminSignInRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	TOTPCode string `json:"totp_code"`
}

type adminStepUpRequest struct {
	TOTPCode string `json:"totp_code"`
}

type adminMeResponse struct {
	DefaultWorkspaceID *string           `json:"default_workspace_id,omitempty"`
	UserID             string            `json:"user_id"`
	Email              string            `json:"email"`
	FullName           string            `json:"full_name"`
	Role               string            `json:"role"`
	Permissions        []AdminPermission `json:"permissions"`
	AuthTime           time.Time         `json:"auth_time"`
	StepUpExpiresAt    time.Time         `json:"step_up_expires_at"`
	SessionExpiresAt   time.Time         `json:"session_expires_at"`
}

// SignIn handles POST /api/admin/auth/signin.
func (h *AdminSessionHandler) SignIn(w http.ResponseWriter, r *http.Request) {
	var req adminSignInRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "invalid request body", "bad_request")
		return
	}
	if !h.limiter.allow("ip:"+clientIP(r), "email:"+strings.ToLower(strings.TrimSpace(req.Email))) {
		writeErrorCode(w, http.StatusTooManyRequests, "too many sign-in attempts; try again in a few minutes", "rate_limited")
		return
	}
	session, err := h.sessions.SignIn(r.Context(), req.Email, req.Password, req.TOTPCode)
	if err != nil {
		writeAdminSessionError(w, err)
		return
	}
	h.setCookies(w, session)
	writeJSON(w, http.StatusOK, meFromSession(session))
}

// Refresh handles POST /api/admin/auth/refresh.
func (h *AdminSessionHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	session, err := h.sessions.Refresh(r.Context(), h.cookie(r, h.gate.refreshCookie()))
	if err != nil {
		h.clearCookies(w)
		writeAdminSessionError(w, err)
		return
	}
	h.setCookies(w, session)
	writeJSON(w, http.StatusOK, meFromSession(session))
}

// StepUp handles POST /api/admin/auth/step-up.
func (h *AdminSessionHandler) StepUp(w http.ResponseWriter, r *http.Request) {
	operator := operatorFrom(r.Context())
	var req adminStepUpRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "invalid request body", "bad_request")
		return
	}
	if !h.limiter.allow("stepup:" + operator.UserID) {
		writeErrorCode(w, http.StatusTooManyRequests, "too many attempts; try again in a few minutes", "rate_limited")
		return
	}
	session, err := h.sessions.StepUp(r.Context(), operator.Claims, req.TOTPCode)
	if err != nil {
		writeAdminSessionError(w, err)
		return
	}
	h.setCookies(w, session)
	writeJSON(w, http.StatusOK, meFromSession(session))
}

// SignOut handles POST /api/admin/auth/signout. It ends every admin session
// of the operator, so a copied refresh token stops working too.
func (h *AdminSessionHandler) SignOut(w http.ResponseWriter, r *http.Request) {
	if err := h.sessions.SignOut(r.Context(), h.cookie(r, h.gate.accessCookie()), h.cookie(r, h.gate.refreshCookie())); err != nil {
		// Keep the cookies: the session is still live, and the operator should retry.
		slog.ErrorContext(r.Context(), "admin sign-out failed", "error", err)
		writeErrorCode(w, http.StatusServiceUnavailable, "sign-out failed; your session is still active, try again", "signout_failed")
		return
	}
	h.clearCookies(w)
	w.WriteHeader(http.StatusNoContent)
}

// Me handles GET /api/admin/me.
func (h *AdminSessionHandler) Me(w http.ResponseWriter, r *http.Request) {
	operator := operatorFrom(r.Context())
	resp := adminMeResponse{
		DefaultWorkspaceID: operator.DefaultWorkspaceID, UserID: operator.UserID, Email: operator.Email, FullName: operator.FullName, Role: operator.Role,
		Permissions: eeservice.RolePermissions(operator.Role),
	}
	if operator.Claims.AuthTime != nil {
		resp.AuthTime = operator.Claims.AuthTime.Time
		resp.StepUpExpiresAt = resp.AuthTime.Add(adminStepUpMaxAge)
	}
	if operator.Claims.SessionExpiresAt != nil {
		resp.SessionExpiresAt = operator.Claims.SessionExpiresAt.Time
	}
	writeJSON(w, http.StatusOK, resp)
}

func meFromSession(session *eeservice.AdminSession) adminMeResponse {
	role := eeservice.PlatformRole(session.User)
	return adminMeResponse{
		DefaultWorkspaceID: session.User.DefaultWorkspaceID, UserID: session.User.ID, Email: session.User.Email, FullName: session.User.FullName, Role: role,
		Permissions: eeservice.RolePermissions(role), AuthTime: session.AuthTime,
		StepUpExpiresAt: session.AuthTime.Add(adminStepUpMaxAge), SessionExpiresAt: session.ExpiresAt,
	}
}

func writeAdminSessionError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, eeservice.ErrAdminInvalidCredentials):
		writeErrorCode(w, http.StatusUnauthorized, err.Error(), "invalid_credentials")
	case errors.Is(err, eeservice.ErrAdminTOTPReused):
		writeErrorCode(w, http.StatusUnauthorized, err.Error(), "totp_reused")
	case errors.Is(err, eeservice.ErrAdminTOTPNotEnrolled):
		writeErrorCode(w, http.StatusForbidden, err.Error(), "totp_not_enrolled")
	case errors.Is(err, eeservice.ErrAdminSessionInvalid):
		writeErrorCode(w, http.StatusUnauthorized, "sign in to the admin console", "admin_session_required")
	case errors.Is(err, eeservice.ErrAdminTOTPUnavailable):
		writeErrorCode(w, http.StatusServiceUnavailable, err.Error(), "totp_unavailable")
	default:
		writeErrorCode(w, http.StatusInternalServerError, "admin sign-in failed", "internal_error")
	}
}

// setCookies stores the admin tokens in host-only cookies on the admin host:
// HttpOnly, SameSite=Strict, Path=/ and, on HTTPS, Secure with the __Host-
// prefix. The Origin check in AdminGate covers same-site pages.
func (h *AdminSessionHandler) setCookies(w http.ResponseWriter, session *eeservice.AdminSession) {
	accessMaxAge := auth.AccessTokenTTL
	if until := time.Until(session.ExpiresAt); until < accessMaxAge {
		accessMaxAge = until
	}
	http.SetCookie(w, h.newCookie(h.gate.accessCookie(), session.AccessToken, accessMaxAge))
	http.SetCookie(w, h.newCookie(h.gate.refreshCookie(), session.RefreshToken, time.Until(session.ExpiresAt)))
}

func (h *AdminSessionHandler) clearCookies(w http.ResponseWriter) {
	http.SetCookie(w, h.newCookie(h.gate.accessCookie(), "", -1))
	http.SetCookie(w, h.newCookie(h.gate.refreshCookie(), "", -1))
}

func (h *AdminSessionHandler) cookie(r *http.Request, name string) string {
	if cookie, err := r.Cookie(name); err == nil {
		return cookie.Value
	}
	return ""
}

func (h *AdminSessionHandler) newCookie(name, value string, maxAge time.Duration) *http.Cookie {
	cookie := &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: h.gate.secure}
	if maxAge < 0 || value == "" {
		cookie.MaxAge = -1
		cookie.Expires = time.Unix(0, 0)
		return cookie
	}
	cookie.MaxAge = max(1, int(maxAge.Seconds()))
	return cookie
}
