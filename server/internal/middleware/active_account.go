package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

// AccountStatus is what RequireActiveAccount needs to know about a user.
type AccountStatus struct {
	TOTPVerified      bool
	Exists            bool
	SuspendedAt       *time.Time
	SessionsRevokedAt *time.Time
	// PlatformOperator is true for a platform admin with the operator role.
	PlatformOperator bool
}

type accountStatusKey struct{}

// AccountStatusFrom returns the status RequireActiveAccount loaded for this
// request.
func AccountStatusFrom(ctx context.Context) (AccountStatus, bool) {
	status, ok := ctx.Value(accountStatusKey{}).(AccountStatus)
	return status, ok
}

// AccountStatusFunc loads a user's account status.
type AccountStatusFunc func(ctx context.Context, userID string) (AccountStatus, error)

// accountStatusCacheLimit bounds the cache; past it the cache starts over.
const accountStatusCacheLimit = 50000

// RequireActiveAccount runs after RequireAuth. It refuses tokens of suspended
// accounts and tokens issued before "sign out everywhere", so those take
// effect within ttl instead of when the access token expires. Statuses are
// cached per user for ttl.
func RequireActiveAccount(lookup AccountStatusFunc, ttl time.Duration) func(http.Handler) http.Handler {
	cache := &accountStatusCache{ttl: ttl, entries: map[string]cachedAccountStatus{}}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims := ClaimsFrom(r.Context())
			if claims == nil {
				next.ServeHTTP(w, r)
				return
			}
			status, err := cache.get(r.Context(), claims.UserID, lookup)
			if err != nil {
				slog.ErrorContext(r.Context(), "account status check failed", "user_id", claims.UserID, "error", err)
				writeErrorCode(w, http.StatusServiceUnavailable, "could not verify the session; try again", "session_check_failed")
				return
			}
			switch {
			case !status.Exists:
				writeErrorCode(w, http.StatusUnauthorized, "invalid or expired token", "session_invalid")
			case status.SuspendedAt != nil:
				writeErrorCode(w, http.StatusForbidden, "this account is suspended; contact support", "account_suspended")
			case claims.RevokedBy(status.SessionsRevokedAt):
				writeErrorCode(w, http.StatusUnauthorized, "this session was signed out", "session_revoked")
			default:
				next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), accountStatusKey{}, status)))
			}
		})
	}
}

type cachedAccountStatus struct {
	status    AccountStatus
	fetchedAt time.Time
}

type accountStatusCache struct {
	mu      sync.Mutex
	ttl     time.Duration
	entries map[string]cachedAccountStatus
}

func (c *accountStatusCache) get(ctx context.Context, userID string, lookup AccountStatusFunc) (AccountStatus, error) {
	now := time.Now()
	c.mu.Lock()
	entry, ok := c.entries[userID]
	c.mu.Unlock()
	if ok && now.Sub(entry.fetchedAt) < c.ttl {
		return entry.status, nil
	}
	status, err := lookup(ctx, userID)
	if err != nil {
		return AccountStatus{}, err
	}
	c.mu.Lock()
	if len(c.entries) >= accountStatusCacheLimit {
		c.entries = map[string]cachedAccountStatus{}
	}
	c.entries[userID] = cachedAccountStatus{status: status, fetchedAt: now}
	c.mu.Unlock()
	return status, nil
}

// RequireRecentAuthentication gates changes to credentials and destinations.
// Refreshing a token does not count as signing in.
func RequireRecentAuthentication(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims := ClaimsFrom(r.Context())
		status, ok := AccountStatusFrom(r.Context())
		if !ok || !status.Exists || claims == nil || !claims.IsAppToken() || claims.AuthTime == nil ||
			time.Since(claims.AuthTime.Time) > 10*time.Minute || time.Until(claims.AuthTime.Time) > time.Minute ||
			(status.TOTPVerified && !claims.MFASatisfied) {
			writeErrorCode(w, http.StatusForbidden, "Sign in again and complete two-factor authentication if enabled, then retry within 10 minutes.", "recent_auth_required")
			return
		}
		next.ServeHTTP(w, r)
	})
}
