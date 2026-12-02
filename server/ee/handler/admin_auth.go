//go:build ee

package handler

import (
	"context"
	"errors"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	chimiddleware "github.com/go-chi/chi/v5/middleware"

	eeservice "github.com/helpin-ai/helpin/server/ee/service"
	"github.com/helpin-ai/helpin/server/internal/auth"
	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/model"
)

// AdminPermission names one thing an operator may do in the admin console.
// The role-to-permission map lives in the service package.
type AdminPermission = eeservice.AdminPermission

// Admin permissions, re-exported for route registration.
const (
	PermAdminPlayground         = eeservice.PermAdminPlayground
	PermAdminUsersRead          = eeservice.PermAdminUsersRead
	PermAdminUsersWrite         = eeservice.PermAdminUsersWrite
	PermAdminUsersPasswordReset = eeservice.PermAdminUsersPasswordReset
	PermAdminUsersSuspend       = eeservice.PermAdminUsersSuspend
	PermAdminImpersonate        = eeservice.PermAdminImpersonate
	PermAdminOrgsRead           = eeservice.PermAdminOrgsRead
	PermAdminAuditRead          = eeservice.PermAdminAuditRead
	PermAdminEmailOpsRead       = eeservice.PermAdminEmailOpsRead
	PermAdminEmailOpsWrite      = eeservice.PermAdminEmailOpsWrite
	PermAdminBillingRead        = eeservice.PermAdminBillingRead
	PermAdminDemosRead          = eeservice.PermAdminDemosRead
	PermAdminDemosWrite         = eeservice.PermAdminDemosWrite
)

// adminStepUpMaxAge is how recent a TOTP proof must be for risky writes.
const adminStepUpMaxAge = 15 * time.Minute

// Operator is the signed-in admin, placed in the request context.
type Operator struct {
	DefaultWorkspaceID *string
	UserID             string
	Email              string
	FullName           string
	Role               string
	Perms              map[AdminPermission]bool
	Claims             *auth.Claims
}

type operatorKey struct{}

func operatorFrom(ctx context.Context) *Operator {
	operator, _ := ctx.Value(operatorKey{}).(*Operator)
	return operator
}

// AdminGate guards the admin API: it answers only on the admin host, refuses
// cross-origin and non-JSON writes, and checks the admin session.
type AdminGate struct {
	sessions    *eeservice.AdminSessionService
	adminOrigin string
	adminHost   string
	// secure is true for an https admin origin: cookies are then Secure and
	// carry the __Host- prefix.
	secure bool
}

// accessCookie and refreshCookie return the admin cookie names for the origin.
func (g *AdminGate) accessCookie() string  { return g.cookieName(auth.AdminAccessCookieName) }
func (g *AdminGate) refreshCookie() string { return g.cookieName(auth.AdminRefreshCookieName) }

func (g *AdminGate) cookieName(base string) string {
	if g.secure {
		return auth.AdminSecureCookiePrefix + base
	}
	return base
}

// NewAdminGate creates an AdminGate for the admin console origin, such as
// https://admin.helpin.ai. It returns an error for an origin it cannot parse.
func NewAdminGate(sessions *eeservice.AdminSessionService, adminBaseURL string) (*AdminGate, error) {
	parsed, err := url.Parse(strings.TrimSpace(adminBaseURL))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return nil, errors.New("ADMIN_BASE_URL must be an absolute http(s) origin")
	}
	return &AdminGate{
		sessions:    sessions,
		adminOrigin: strings.ToLower(parsed.Scheme + "://" + parsed.Host),
		adminHost:   strings.ToLower(parsed.Host),
		secure:      parsed.Scheme == "https",
	}, nil
}

// RequireAdminHost rejects requests that did not arrive on the admin host or
// that a page on another origin sent. Subdomains of one site share SameSite
// cookies, so the Origin check is what keeps the app's pages out.
func (g *AdminGate) RequireAdminHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// r.Host only: X-Forwarded-Host can be set by a script on the app.
		if !strings.EqualFold(r.Host, g.adminHost) {
			writeErrorCode(w, http.StatusNotFound, "API route not found", "not_found")
			return
		}
		origin := strings.ToLower(strings.TrimSpace(r.Header.Get("Origin")))
		isWrite := r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions
		if (origin != "" && origin != g.adminOrigin) || (isWrite && origin == "") {
			writeErrorCode(w, http.StatusForbidden, "request origin is not allowed", "origin_not_allowed")
			return
		}
		if isWrite {
			mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if mediaType != "application/json" {
				writeErrorCode(w, http.StatusUnsupportedMediaType, "admin requests must send JSON", "json_required")
				return
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// RequireAdminSession admits only a valid admin console session and puts the
// operator in the context.
func (g *AdminGate) RequireAdminSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := ""
		if cookie, err := r.Cookie(g.accessCookie()); err == nil {
			token = cookie.Value
		}
		claims, user, err := g.sessions.Authenticate(r.Context(), token)
		if err != nil {
			if !errors.Is(err, eeservice.ErrAdminSessionInvalid) {
				writeErrorCode(w, http.StatusInternalServerError, "could not check the admin session", "internal_error")
				return
			}
			writeErrorCode(w, http.StatusUnauthorized, "sign in to the admin console", "admin_session_required")
			return
		}
		operator := &Operator{DefaultWorkspaceID: user.DefaultWorkspaceID, UserID: user.ID, Email: user.Email, FullName: user.FullName, Role: eeservice.PlatformRole(user), Claims: claims, Perms: map[AdminPermission]bool{}}
		for _, perm := range eeservice.RolePermissions(operator.Role) {
			operator.Perms[perm] = true
		}
		ctx := context.WithValue(r.Context(), operatorKey{}, operator)
		ctx = middleware.WithUserID(ctx, user.ID)
		ctx = middleware.WithUserEmail(ctx, user.Email)
		ctx = middleware.WithClaims(ctx, claims)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// RequireAdminPerm admits operators that hold perm.
func RequireAdminPerm(perm AdminPermission) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			operator := operatorFrom(r.Context())
			if operator == nil || !operator.Perms[perm] {
				writeErrorCode(w, http.StatusForbidden, "you don't have permission for this", "admin_permission_required")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireRecentAuth asks for a fresh TOTP code before risky writes.
func RequireRecentAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		operator := operatorFrom(r.Context())
		if operator == nil || operator.Claims == nil || operator.Claims.AuthTime == nil ||
			time.Since(operator.Claims.AuthTime.Time) > adminStepUpMaxAge {
			writeErrorCode(w, http.StatusForbidden, "enter your authentication code again to continue", "reauth_required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// actorFrom describes the operator and request for the audit trail.
func actorFrom(r *http.Request) eeservice.AdminActor {
	actor := eeservice.AdminActor{
		RequestID: chimiddleware.GetReqID(r.Context()),
		IP:        clientIP(r),
		UserAgent: truncate(r.UserAgent(), 300),
	}
	if operator := operatorFrom(r.Context()); operator != nil {
		actor.UserID, actor.Email = operator.UserID, operator.Email
	}
	return actor
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return strings.TrimSpace(r.RemoteAddr)
	}
	return host
}

func truncate(value string, max int) string {
	if len(value) <= max {
		return value
	}
	return value[:max]
}

func writeErrorCode(w http.ResponseWriter, status int, message, code string) {
	writeJSON(w, status, model.APIError{Error: message, Code: code})
}

// adminSignInLimiter caps sign-in attempts per client IP and per email in a
// fixed window. shortcut: counts live in this API pod only, so N pods allow N
// times the limit; move to Redis if sign-in abuse shows up.
type adminSignInLimiter struct {
	mu          sync.Mutex
	window      time.Duration
	limit       int
	now         func() time.Time
	buckets     map[string]*limiterBucket
	lastCleanup time.Time
}

// Limiter memory bounds: expired buckets are swept at most once a minute once
// the map is large, and a flood of distinct keys resets it outright.
const (
	limiterSweepAbove = 10000
	limiterHardCap    = 100000
)

type limiterBucket struct {
	start time.Time
	count int
}

func newAdminSignInLimiter(limit int, window time.Duration) *adminSignInLimiter {
	return &adminSignInLimiter{window: window, limit: limit, now: time.Now, buckets: map[string]*limiterBucket{}}
}

// allow records one attempt for every key and reports whether all stay
// within the limit.
func (l *adminSignInLimiter) allow(keys ...string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	switch {
	case len(l.buckets) > limiterHardCap:
		l.buckets = map[string]*limiterBucket{}
	case len(l.buckets) > limiterSweepAbove && now.Sub(l.lastCleanup) > time.Minute:
		for key, bucket := range l.buckets {
			if now.Sub(bucket.start) >= l.window {
				delete(l.buckets, key)
			}
		}
		l.lastCleanup = now
	}
	allowed := true
	for _, key := range keys {
		if key == "" {
			continue
		}
		bucket := l.buckets[key]
		if bucket == nil || now.Sub(bucket.start) >= l.window {
			bucket = &limiterBucket{start: now}
			l.buckets[key] = bucket
		}
		bucket.count++
		if bucket.count > l.limit {
			allowed = false
		}
	}
	return allowed
}
