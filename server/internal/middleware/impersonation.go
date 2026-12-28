package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"regexp"
	"sync/atomic"

	"github.com/helpin-ai/helpin/server/internal/auth"
)

// Read-only impersonation policy. A "view as user" token may only make GET
// requests, and even then not to the GET routes below:
// they start OAuth flows, mint credentials, reveal secrets, export data or
// write on read. internal/router/impersonation_routes_test.go fails when a new
// GET route appears that hasn't been classified here or as safe.

const (
	impersonationReadOnlyCode  = "impersonation_read_only"
	impersonationForbiddenCode = "impersonation_forbidden"
)

// impersonationBlockedGETs lists the GET routes an impersonation token may not
// use, from the route audit of 2026-12-01. Patterns match the full path, both
// decoded and as sent.
//
// Accepted on purpose: reads that lazily create or reconcile rows the same way
// on the customer's own next request, with no operator input and no outside
// call (billing normalization, stuck-run recovery, default settings and
// workflow rows, derived scores). Reads that would store operator-chosen
// values skip that write instead (see IsImpersonating).
var impersonationBlockedGETs = []*regexp.Regexp{
	// Start an OAuth flow or mint a signed link bound to the user.
	regexp.MustCompile(`^/api/crm/email/oauth/`),
	regexp.MustCompile(`^/api/(organizations/[^/]+/)?git/github/install-url/?$`),
	// Call an AI provider and may refresh and store its OAuth token.
	regexp.MustCompile(`^/api/ai-connections/[^/]+/models/?$`),
	// Reveal reusable links or secrets that would outlive the session.
	regexp.MustCompile(`^/api/invitations/?$`),
	regexp.MustCompile(`^/api/dock/shares/`),
	regexp.MustCompile(`^/api/support/webhooks(/|$)`),
	regexp.MustCompile(`^/api/organizations/[^/]+/billing/invoices/?$`),
	// Private attachment and recording handlers can return reusable storage URLs.
	regexp.MustCompile(`^/api/pm/attachments/[^/]+/content/?$`),
	regexp.MustCompile(`^/api/crm/email/attachments/[^/]+/download/?$`),
	regexp.MustCompile(`^/api/support/email-attachments/download/?$`),
	regexp.MustCompile(`^/api/crm/meetings/[^/]+/recording/?$`),
	regexp.MustCompile(`^/api/agent-artifacts/[^/]+/content-url/?$`),
	// Bulk exports.
	regexp.MustCompile(`^/api/support/improvements/replay/?$`),
	regexp.MustCompile(`^/api/support/reports/[^/]+\.csv$`),
	regexp.MustCompile(`^/api/docs/import/[^/]+/redirect-map/?$`),
	// Import history omits snapshots. Each import detail returns the full downloadable backup.
	regexp.MustCompile(`^/api/docs/redirects/imports/[^/]+/?$`),
	// Paid AI calls, outside fetches, or writes the user would notice.
	regexp.MustCompile(`^/api/support/inbox/conversations/[^/]+/translation(/messages)?/?$`),
	regexp.MustCompile(`^/api/support/email/image-proxy/?$`),
	regexp.MustCompile(`^/api/pm/agents/[^/]+/support-preview/`),
	// Quickstart status can provision widget credentials on first read.
	regexp.MustCompile(`^/api/workspaces/[^/]+/support/quickstart/?$`),
	regexp.MustCompile(`^/api/workspaces/[^/]+/setup/?$`),
	regexp.MustCompile(`^/api/workspaces/[^/]+/import/`),
}

type impersonationKey struct{}

// ImpersonationInfo identifies the "view as user" session behind a request.
type ImpersonationInfo struct {
	SessionID string
	ActorID   string
}

// WithImpersonation marks the request context as impersonated.
func WithImpersonation(ctx context.Context, info ImpersonationInfo) context.Context {
	return context.WithValue(ctx, impersonationKey{}, info)
}

// ImpersonationFrom returns the impersonation behind the request, if any.
// Code that writes on a read (marking things seen, last-seen times) must skip
// the write when this reports true.
func ImpersonationFrom(ctx context.Context) (ImpersonationInfo, bool) {
	info, ok := ctx.Value(impersonationKey{}).(ImpersonationInfo)
	return info, ok
}

// IsImpersonating reports whether the request is a read-only "view as user"
// request.
func IsImpersonating(ctx context.Context) bool {
	_, ok := ImpersonationFrom(ctx)
	return ok
}

// ImpersonationDenial returns the error code for a request an impersonation
// token may not make, or "" when it is allowed.
func ImpersonationDenial(r *http.Request) string {
	// GET only: some handlers send any non-GET method to a write path, and
	// CORS preflights never carry the token.
	if r.Method != http.MethodGet {
		return impersonationReadOnlyCode
	}
	escaped := r.URL.EscapedPath()
	for _, pattern := range impersonationBlockedGETs {
		if pattern.MatchString(r.URL.Path) || pattern.MatchString(escaped) {
			return impersonationForbiddenCode
		}
	}
	return ""
}

// guardImpersonation enforces the read-only policy and logs every
// impersonated request with the operator behind it. It reports whether the
// request may continue.
func guardImpersonation(w http.ResponseWriter, r *http.Request, claims *auth.Claims) bool {
	denial := ImpersonationDenial(r)
	slog.InfoContext(r.Context(), "impersonated_request",
		"impersonation_id", claims.ImpersonationID,
		"impersonator_id", claims.ImpersonatorID,
		"user_id", claims.UserID,
		"method", r.Method,
		"path", r.URL.Path,
		"allowed", denial == "",
	)
	switch denial {
	case "":
		return checkImpersonationSession(w, r, claims)
	case impersonationReadOnlyCode:
		writeErrorCode(w, http.StatusForbidden, "view-as-user sessions are read-only", denial)
	default:
		writeErrorCode(w, http.StatusForbidden, "this page isn't available while viewing as a user", denial)
	}
	return false
}

// ImpersonationSessionCheck reports whether a view-as token may still be used:
// its session is running and both people still qualify.
type ImpersonationSessionCheck func(ctx context.Context, claims *auth.Claims) (bool, error)

var impersonationSessionCheck atomic.Pointer[ImpersonationSessionCheck]

// SetImpersonationSessionCheck registers the check RequireAuth runs on every
// view-as request, so ending a session stops its tokens at once instead of
// when they expire. The edition that issues view-as tokens registers it;
// without one, view-as tokens are refused. nil unregisters.
func SetImpersonationSessionCheck(check ImpersonationSessionCheck) {
	if check == nil {
		impersonationSessionCheck.Store(nil)
		return
	}
	impersonationSessionCheck.Store(&check)
}

func checkImpersonationSession(w http.ResponseWriter, r *http.Request, claims *auth.Claims) bool {
	check := impersonationSessionCheck.Load()
	if check == nil {
		writeErrorCode(w, http.StatusUnauthorized, "this view-as-user session has ended", "impersonation_ended")
		return false
	}
	active, err := (*check)(r.Context(), claims)
	if err != nil {
		slog.ErrorContext(r.Context(), "impersonation session check failed", "impersonation_id", claims.ImpersonationID, "error", err)
		writeErrorCode(w, http.StatusServiceUnavailable, "could not verify the session; try again", "session_check_failed")
		return false
	}
	if !active {
		writeErrorCode(w, http.StatusUnauthorized, "this view-as-user session has ended", "impersonation_ended")
		return false
	}
	return true
}
