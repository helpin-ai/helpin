package middleware

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	chimiddleware "github.com/go-chi/chi/v5/middleware"

	"github.com/helpin-ai/helpin/server/internal/auth"
)

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// AdminAuditLogger emits one structured audit event for every /api/admin request.
func AdminAuditLogger(jwtManager *auth.JWTManager) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			start := time.Now()

			next.ServeHTTP(recorder, r)

			claims := auditClaimsFromRequest(r, jwtManager)
			userID := ""
			userEmail := ""
			if claims != nil {
				userID = claims.UserID
				userEmail = claims.Email
			}

			requestID, _ := r.Context().Value(chimiddleware.RequestIDKey).(string)
			slog.InfoContext(r.Context(), "admin_request",
				"user_id", userID,
				"user_email", userEmail,
				"method", r.Method,
				"path", r.URL.Path,
				"status", recorder.status,
				"duration_ms", time.Since(start).Milliseconds(),
				"request_id", requestID,
			)
		})
	}
}

func auditClaimsFromRequest(r *http.Request, jwtManager *auth.JWTManager) *auth.Claims {
	if claims := ClaimsFrom(r.Context()); claims != nil {
		return claims
	}
	if jwtManager == nil {
		return nil
	}
	token := ""
	header := r.Header.Get("Authorization")
	if parts := strings.SplitN(header, " ", 2); len(parts) == 2 && strings.EqualFold(parts[0], "bearer") {
		token = parts[1]
	} else if cookie, err := r.Cookie(auth.AdminSecureCookiePrefix + auth.AdminAccessCookieName); err == nil {
		// Admin console sessions travel in a host-only cookie, not a header.
		token = cookie.Value
	} else if cookie, err := r.Cookie(auth.AdminAccessCookieName); err == nil {
		token = cookie.Value
	}
	if token == "" {
		return nil
	}
	claims, err := jwtManager.ValidateToken(token)
	if err != nil {
		return nil
	}
	return claims
}
