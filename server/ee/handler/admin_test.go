//go:build ee

package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	eerepository "github.com/helpin-ai/helpin/server/ee/repository"
	eeservice "github.com/helpin-ai/helpin/server/ee/service"
	"github.com/helpin-ai/helpin/server/internal/auth"
	appcrypto "github.com/helpin-ai/helpin/server/internal/crypto"
	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/router"
	apptotp "github.com/helpin-ai/helpin/server/internal/totp"
)

const (
	adminTestHost   = "admin.helpin.test"
	adminTestOrigin = "https://admin.helpin.test"
	appTestOrigin   = "https://app.helpin.test"
)

var adminTestPassword = uuid.NewString()

var adminTestKey = []byte("0123456789abcdef0123456789abcdef")

// The test admin origin is https, so the cookies carry the __Host- prefix.
var (
	adminAccessCookie  = auth.AdminSecureCookiePrefix + auth.AdminAccessCookieName
	adminRefreshCookie = auth.AdminSecureCookiePrefix + auth.AdminRefreshCookieName
)

type noopAdminAuth struct{}

func (noopAdminAuth) SendPasswordResetForUser(context.Context, string, string) error { return nil }
func (noopAdminAuth) ResendEmailVerification(context.Context, string) error          { return nil }

type adminServer struct {
	t        *testing.T
	db       *gorm.DB
	jwt      *auth.JWTManager
	router   http.Handler
	operator *model.User
	secret   string
	customer *model.User
	// recoverCalls records bodies the shared recover handler received.
	recoverCalls *[]map[string]any
}

func newAdminServer(t *testing.T) *adminServer {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:adminh_%s?mode=memory&cache=shared", uuid.NewString())), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite db: %v", err)
	}
	for _, stmt := range []string{
		`CREATE TABLE users (
			id TEXT PRIMARY KEY, email TEXT NOT NULL UNIQUE, password_hash TEXT NOT NULL, full_name TEXT NOT NULL,
			email_verified_at DATETIME, google_subject TEXT UNIQUE, avatar_url TEXT, avatar_style TEXT, avatar_seed TEXT,
			avatar_background_mode TEXT, avatar_background_color TEXT, default_workspace_id TEXT, totp_secret_encrypted TEXT,
			totp_verified BOOLEAN NOT NULL DEFAULT 0, recovery_codes_encrypted TEXT, is_platform_admin BOOLEAN NOT NULL DEFAULT 0,
			is_server_admin BOOLEAN NOT NULL DEFAULT 0, signup_verification_pending BOOLEAN NOT NULL DEFAULT 0,
			sessions_revoked_at DATETIME, platform_role TEXT, suspended_at DATETIME, admin_sessions_revoked_at DATETIME, admin_totp_last_step INTEGER, created_at DATETIME, updated_at DATETIME)`,
		`CREATE TABLE user_passkeys (id TEXT PRIMARY KEY, user_id TEXT NOT NULL)`,
		`CREATE TABLE organizations (id TEXT PRIMARY KEY, name TEXT, slug TEXT, owner_id TEXT, created_at DATETIME)`,
		`CREATE TABLE organization_members (id TEXT PRIMARY KEY, organization_id TEXT, user_id TEXT, role TEXT)`,
		`CREATE TABLE workspaces (id TEXT PRIMARY KEY, name TEXT, slug TEXT, workspace_key TEXT, owner_id TEXT, organization_id TEXT, created_at DATETIME)`,
		`CREATE TABLE workspace_members (id TEXT PRIMARY KEY, workspace_id TEXT, user_id TEXT, email TEXT, display_name TEXT, role TEXT, status TEXT DEFAULT 'active', updated_at DATETIME)`,
		`CREATE TABLE workspace_billing (id TEXT PRIMARY KEY, workspace_id TEXT, plan TEXT, status TEXT, stripe_customer_id TEXT, stripe_subscription_id TEXT, trial_ends_at DATETIME, current_period_end DATETIME)`,
		`CREATE TABLE organization_billing (id TEXT PRIMARY KEY, organization_id TEXT, stripe_customer_id TEXT, founder_plan_enabled BOOLEAN DEFAULT 0)`,
		`CREATE TABLE password_reset_tokens (id TEXT PRIMARY KEY, user_id TEXT NOT NULL, token_hash TEXT, account_version INTEGER NOT NULL DEFAULT 0, expires_at DATETIME, used_at DATETIME, created_at DATETIME, updated_at DATETIME)`,
		`CREATE TABLE email_verification_tokens (id TEXT PRIMARY KEY, user_id TEXT NOT NULL, token_hash TEXT, account_version INTEGER NOT NULL DEFAULT 0, expires_at DATETIME, used_at DATETIME, created_at DATETIME, updated_at DATETIME)`,
		`CREATE TABLE impersonation_sessions (
			id TEXT PRIMARY KEY, actor_user_id TEXT NOT NULL, target_user_id TEXT NOT NULL, reason TEXT NOT NULL,
			code_hash TEXT NOT NULL UNIQUE, code_expires_at DATETIME NOT NULL, code_used_at DATETIME,
			expires_at DATETIME NOT NULL, ended_at DATETIME, ended_by TEXT, created_at DATETIME)`,
		`CREATE TABLE admin_audit_events (
			id TEXT PRIMARY KEY DEFAULT (lower(hex(randomblob(16)))), actor_user_id TEXT NOT NULL, actor_email TEXT NOT NULL,
			action TEXT NOT NULL, target_type TEXT NOT NULL, target_id TEXT NOT NULL, reason TEXT NOT NULL,
			changes TEXT NOT NULL DEFAULT '{}', request_id TEXT NOT NULL DEFAULT '', ip TEXT NOT NULL DEFAULT '',
			user_agent TEXT NOT NULL DEFAULT '', created_at DATETIME)`,
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatalf("create schema: %v", err)
		}
	}
	recoverCalls := []map[string]any{}
	s := &adminServer{t: t, db: db, jwt: auth.NewJWTManager("test-secret"), recoverCalls: &recoverCalls}
	s.operator, s.secret = s.createUser("ops@helpin.test", model.PlatformRoleOperator, true)
	s.customer, _ = s.createUser("old@customer.test", "", false)

	repo := eerepository.NewAdminRepository(db)
	sessions := eeservice.NewAdminSessionService(repository.NewUserRepository(db), s.jwt, adminTestKey, nil)
	sessions.SetStore(repo)
	gate, err := NewAdminGate(sessions, adminTestOrigin)
	if err != nil {
		t.Fatalf("NewAdminGate: %v", err)
	}
	directory := eeservice.NewAdminDirectoryService(repo)
	impersonation := eeservice.NewAdminImpersonationService(repo, repository.NewUserRepository(db), s.jwt, "https://app.helpin.test", nil)
	middleware.SetImpersonationSessionCheck(impersonation.Active)
	t.Cleanup(func() { middleware.SetImpersonationSessionCheck(nil) })
	routes := NewRoutes(nil, nil, nil)
	routes.SetAdmin(&AdminRoutes{
		Gate:             gate,
		Sessions:         NewAdminSessionHandler(sessions, gate),
		Console:          NewAdminConsoleHandler(eeservice.NewAdminUserService(repo, noopAdminAuth{}, nil, nil, nil), directory),
		Ops:              NewAdminOpsHandler(directory, nil, nil, impersonation),
		ImpersonationApp: NewImpersonationAppHandler(impersonation, s.jwt),
	})
	r := chi.NewRouter()
	r.Route("/api", func(r chi.Router) {
		routes.RegisterPublic(r)
		// A stand-in for an app route behind the normal auth middleware.
		r.With(middleware.RequireAuth(s.jwt)).Get("/auth/me", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, map[string]any{"user_id": middleware.GetUserID(r.Context()), "impersonating": middleware.IsImpersonating(r.Context())})
		})
		r.With(middleware.RequireAuth(s.jwt)).Post("/tasks", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusCreated) })
	})
	r.Route("/api/admin", func(r chi.Router) {
		r.Use(middleware.AdminAuditLogger(s.jwt))
		if !routes.RegisterAdmin(r, router.AdminSharedRoutes{
			Playground: func(r chi.Router) {
				r.Get("/workspaces", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
			},
			EmailOpsRead: func(r chi.Router) {
				r.Get("/email-queue", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
			},
			RestoreEmailSending: func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				recoverCalls = append(recoverCalls, body)
				w.WriteHeader(http.StatusOK)
			},
			ReactivateBounce: func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				recoverCalls = append(recoverCalls, body)
				w.WriteHeader(http.StatusOK)
			},
			RecoverInbound: func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				recoverCalls = append(recoverCalls, body)
				w.WriteHeader(http.StatusAccepted)
			},
		}) {
			t.Fatal("RegisterAdmin returned false with the console configured")
		}
	})
	s.router = r
	return s
}

// createUser adds a user; a non-empty role makes them a platform admin.
func (s *adminServer) createUser(email, role string, withTOTP bool) (*model.User, string) {
	s.t.Helper()
	hash, err := auth.HashPassword(adminTestPassword)
	if err != nil {
		s.t.Fatalf("hash: %v", err)
	}
	user := &model.User{ID: uuid.NewString(), Email: email, PasswordHash: hash, FullName: email, IsPlatformAdmin: role != ""}
	if role != "" {
		user.PlatformRole = &role
		verified := time.Now().UTC()
		user.EmailVerifiedAt = &verified
	}
	secret := ""
	if withTOTP {
		secret, _ = apptotp.GenerateSecret()
		encrypted, err := appcrypto.EncryptString(secret, adminTestKey)
		if err != nil {
			s.t.Fatalf("encrypt: %v", err)
		}
		user.TOTPSecretEncrypted, user.TOTPVerified = &encrypted, true
	}
	if err := s.db.Create(user).Error; err != nil {
		s.t.Fatalf("create user: %v", err)
	}
	return user, secret
}

type adminRequest struct {
	method, path, body string
	host, origin       string
	contentType        string
	cookies            []*http.Cookie
	bearer             string
}

func (s *adminServer) do(req adminRequest) *httptest.ResponseRecorder {
	s.t.Helper()
	httpReq := httptest.NewRequest(req.method, req.path, strings.NewReader(req.body))
	httpReq.Host = adminTestHost
	if req.host != "" {
		httpReq.Host = req.host
	}
	origin := req.origin
	if origin == "" && req.method != http.MethodGet {
		origin = adminTestOrigin
	}
	if origin != "-" && origin != "" {
		httpReq.Header.Set("Origin", origin)
	}
	contentType := req.contentType
	if contentType == "" && req.method != http.MethodGet {
		contentType = "application/json"
	}
	if contentType != "" {
		httpReq.Header.Set("Content-Type", contentType)
	}
	httpReq.Header.Set("X-Forwarded-Proto", "https")
	if req.bearer != "" {
		httpReq.Header.Set("Authorization", "Bearer "+req.bearer)
	}
	for _, cookie := range req.cookies {
		httpReq.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	s.router.ServeHTTP(rec, httpReq)
	return rec
}

func (s *adminServer) signIn() []*http.Cookie {
	s.t.Helper()
	code, _ := apptotp.GenerateCode(s.secret, time.Now())
	rec := s.do(adminRequest{method: http.MethodPost, path: "/api/admin/auth/signin",
		body: fmt.Sprintf(`{"email":%q,"password":%q,"totp_code":%q}`, s.operator.Email, adminTestPassword, code)})
	if rec.Code != http.StatusOK {
		s.t.Fatalf("sign-in status %d: %s", rec.Code, rec.Body)
	}
	return rec.Result().Cookies()
}

func cookieNamed(cookies []*http.Cookie, name string) *http.Cookie {
	for _, cookie := range cookies {
		if cookie.Name == name {
			return cookie
		}
	}
	return nil
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body model.APIError
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return body.Code
}

func TestAdminGateRejectsRequestsFromOutsideTheAdminHost(t *testing.T) {
	s := newAdminServer(t)
	signIn := `{"email":"ops@helpin.test","password":"x","totp_code":"1"}`
	tests := []struct {
		name     string
		req      adminRequest
		status   int
		wantCode string
	}{
		{"app host", adminRequest{method: http.MethodPost, path: "/api/admin/auth/signin", body: signIn, host: "app.helpin.test"}, http.StatusNotFound, "not_found"},
		{"page on the app origin", adminRequest{method: http.MethodPost, path: "/api/admin/auth/signin", body: signIn, origin: appTestOrigin}, http.StatusForbidden, "origin_not_allowed"},
		{"write without Origin", adminRequest{method: http.MethodPost, path: "/api/admin/auth/signin", body: signIn, origin: "-"}, http.StatusForbidden, "origin_not_allowed"},
		{"form post", adminRequest{method: http.MethodPost, path: "/api/admin/auth/signin", body: "email=x", contentType: "application/x-www-form-urlencoded"}, http.StatusUnsupportedMediaType, "json_required"},
		{"cross-origin read", adminRequest{method: http.MethodGet, path: "/api/admin/users", origin: appTestOrigin}, http.StatusForbidden, "origin_not_allowed"},
		{"no session", adminRequest{method: http.MethodGet, path: "/api/admin/users"}, http.StatusUnauthorized, "admin_session_required"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := s.do(tt.req)
			if rec.Code != tt.status || errorCode(t, rec) != tt.wantCode {
				t.Fatalf("status %d code %q, want %d %q (%s)", rec.Code, errorCode(t, rec), tt.status, tt.wantCode, rec.Body)
			}
		})
	}
}

func TestAdminConsoleSignInChangeEmailAndSignOut(t *testing.T) {
	s := newAdminServer(t)
	cookies := s.signIn()

	access := cookieNamed(cookies, adminAccessCookie)
	refresh := cookieNamed(cookies, adminRefreshCookie)
	if access == nil || refresh == nil {
		t.Fatalf("sign-in cookies = %v", cookies)
	}
	for _, c := range []struct {
		cookie *http.Cookie
		path   string
	}{{access, "/"}, {refresh, "/"}} {
		if c.cookie.Path != c.path || !c.cookie.HttpOnly || !c.cookie.Secure || c.cookie.SameSite != http.SameSiteStrictMode || c.cookie.Domain != "" {
			t.Fatalf("cookie %s = %+v", c.cookie.Name, c.cookie)
		}
	}

	if rec := s.do(adminRequest{method: http.MethodGet, path: "/api/admin/me", cookies: []*http.Cookie{access}}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"admin.users.write"`) {
		t.Fatalf("me status %d: %s", rec.Code, rec.Body)
	}
	if rec := s.do(adminRequest{method: http.MethodGet, path: "/api/admin/users?q=customer", cookies: []*http.Cookie{access}}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "old@customer.test") {
		t.Fatalf("users status %d: %s", rec.Code, rec.Body)
	}
	if rec := s.do(adminRequest{method: http.MethodGet, path: "/api/admin/email-queue", cookies: []*http.Cookie{access}}); rec.Code != http.StatusNoContent {
		t.Fatalf("email ops status %d: %s", rec.Code, rec.Body)
	}

	appToken, _, _ := s.jwt.GenerateTokenPair(s.operator.ID, s.operator.Email, false, auth.WithPlatformAdmin(true), auth.WithMFASatisfied(true))
	if rec := s.do(adminRequest{method: http.MethodGet, path: "/api/admin/users", bearer: appToken}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("app session on admin API status %d", rec.Code)
	}

	rec := s.do(adminRequest{method: http.MethodPatch, path: "/api/admin/users/" + s.customer.ID + "/email",
		body: `{"email":"new@customer.test","reason":"Ticket 99"}`, cookies: []*http.Cookie{access}})
	if rec.Code != http.StatusOK {
		t.Fatalf("change email status %d: %s", rec.Code, rec.Body)
	}
	var stored model.User
	s.db.Where("id = ?", s.customer.ID).First(&stored)
	if stored.Email != "new@customer.test" {
		t.Fatalf("stored email = %q", stored.Email)
	}
	if rec := s.do(adminRequest{method: http.MethodPatch, path: "/api/admin/users/" + s.operator.ID + "/email",
		body: `{"email":"me@helpin.test","reason":"x"}`, cookies: []*http.Cookie{access}}); rec.Code != http.StatusForbidden || errorCode(t, rec) != "self_action_forbidden" {
		t.Fatalf("self change status %d: %s", rec.Code, rec.Body)
	}
	if rec := s.do(adminRequest{method: http.MethodGet, path: "/api/admin/audit-events?target_id=" + s.customer.ID, cookies: []*http.Cookie{access}}); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), eeservice.AdminActionEmailChange) || !strings.Contains(rec.Body.String(), "Ticket 99") {
		t.Fatalf("audit status %d: %s", rec.Code, rec.Body)
	}

	rec = s.do(adminRequest{method: http.MethodPost, path: "/api/admin/auth/refresh", body: `{}`, cookies: []*http.Cookie{refresh}})
	if rec.Code != http.StatusOK || cookieNamed(rec.Result().Cookies(), adminAccessCookie) == nil {
		t.Fatalf("refresh status %d: %s", rec.Code, rec.Body)
	}

	rec = s.do(adminRequest{method: http.MethodPost, path: "/api/admin/auth/signout", body: `{}`, cookies: []*http.Cookie{access}})
	cleared := cookieNamed(rec.Result().Cookies(), adminAccessCookie)
	if rec.Code != http.StatusNoContent || cleared == nil || cleared.MaxAge >= 0 {
		t.Fatalf("sign-out status %d cookie %+v", rec.Code, cleared)
	}
}

func TestAdminRiskyWritesNeedRecentStepUp(t *testing.T) {
	s := newAdminServer(t)
	staleAccess, _, err := s.jwt.GenerateAdminTokenPair(s.operator.ID, s.operator.Email, time.Now().Add(-20*time.Minute), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatalf("generate admin tokens: %v", err)
	}
	stale := []*http.Cookie{{Name: adminAccessCookie, Value: staleAccess}}
	change := adminRequest{method: http.MethodPatch, path: "/api/admin/users/" + s.customer.ID + "/email", body: `{"email":"new@customer.test","reason":"r"}`, cookies: stale}

	if rec := s.do(change); rec.Code != http.StatusForbidden || errorCode(t, rec) != "reauth_required" {
		t.Fatalf("stale change status %d: %s", rec.Code, rec.Body)
	}
	reactivate := adminRequest{method: http.MethodPost, path: "/api/admin/webhook-events/b1/reactivate", cookies: stale, body: `{"address":"billing@example.com","reason":"Verified"}`}
	if rec := s.do(reactivate); rec.Code != http.StatusForbidden || errorCode(t, rec) != "reauth_required" || len(*s.recoverCalls) != 0 {
		t.Fatalf("stale reactivation status %d: %s", rec.Code, rec.Body)
	}
	// Reads and the password reset stay available without a fresh code.
	if rec := s.do(adminRequest{method: http.MethodGet, path: "/api/admin/users/" + s.customer.ID, cookies: stale}); rec.Code != http.StatusOK {
		t.Fatalf("stale read status %d: %s", rec.Code, rec.Body)
	}

	code, _ := apptotp.GenerateCode(s.secret, time.Now())
	rec := s.do(adminRequest{method: http.MethodPost, path: "/api/admin/auth/step-up", body: fmt.Sprintf(`{"totp_code":%q}`, code), cookies: stale})
	if rec.Code != http.StatusOK {
		t.Fatalf("step-up status %d: %s", rec.Code, rec.Body)
	}
	change.cookies = []*http.Cookie{cookieNamed(rec.Result().Cookies(), adminAccessCookie)}
	if rec := s.do(change); rec.Code != http.StatusOK {
		t.Fatalf("change after step-up status %d: %s", rec.Code, rec.Body)
	}
}

func TestAdminSignInIsRateLimited(t *testing.T) {
	s := newAdminServer(t)
	body := `{"email":"ops@helpin.test","password":"wrong","totp_code":"000000"}`
	for i := 0; i < adminSignInLimit; i++ {
		if rec := s.do(adminRequest{method: http.MethodPost, path: "/api/admin/auth/signin", body: body}); rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d status %d", i+1, rec.Code)
		}
	}
	if rec := s.do(adminRequest{method: http.MethodPost, path: "/api/admin/auth/signin", body: body}); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("attempt over the limit status %d", rec.Code)
	}
}

func TestAdminRegisterAdminWithoutConsoleKeepsLegacyGate(t *testing.T) {
	if NewRoutes(nil, nil, nil).RegisterAdmin(chi.NewRouter(), router.AdminSharedRoutes{}) {
		t.Fatal("RegisterAdmin must return false when the console is not configured")
	}
}

func TestNewAdminGateRejectsBadOrigin(t *testing.T) {
	for _, value := range []string{"", "admin.helpin.ai", "ftp://admin.helpin.ai"} {
		if _, err := NewAdminGate(nil, value); err == nil {
			t.Errorf("NewAdminGate(%q) accepted an invalid origin", value)
		}
	}
}

// signInAs signs a user in to the admin console and returns the access cookie.
func (s *adminServer) signInAs(user *model.User, secret string) *http.Cookie {
	s.t.Helper()
	code, _ := apptotp.GenerateCode(secret, time.Now())
	rec := s.do(adminRequest{method: http.MethodPost, path: "/api/admin/auth/signin",
		body: fmt.Sprintf(`{"email":%q,"password":%q,"totp_code":%q}`, user.Email, adminTestPassword, code)})
	if rec.Code != http.StatusOK {
		s.t.Fatalf("sign-in as %s: status %d: %s", user.Email, rec.Code, rec.Body)
	}
	return cookieNamed(rec.Result().Cookies(), adminAccessCookie)
}

// appRequest calls the main app API (not the admin host) with a bearer token.
func (s *adminServer) appRequest(method, path, body, bearer string) *httptest.ResponseRecorder {
	s.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = "app.helpin.test"
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	rec := httptest.NewRecorder()
	s.router.ServeHTTP(rec, req)
	return rec
}

func TestAdminSupportRolePermissionsOnEveryRoute(t *testing.T) {
	s := newAdminServer(t)
	support, supportSecret := s.createUser("support@helpin.test", model.PlatformRoleSupport, true)
	noRole, noRoleSecret := s.createUser("norole@helpin.test", "", true)
	s.db.Model(&model.User{}).Where("id = ?", noRole.ID).Updates(map[string]any{"is_platform_admin": true, "email_verified_at": time.Now()})
	supportCookie := s.signInAs(support, supportSecret)
	noRoleCookie := s.signInAs(noRole, noRoleSecret)
	id := s.customer.ID

	// Every console route and what the support role must get from it.
	// 403 = permission refused; anything else means the permission passed.
	routes := []struct {
		method, path   string
		supportAllowed bool
	}{
		{http.MethodGet, "/api/admin/users", true},
		{http.MethodGet, "/api/admin/users/" + id, true},
		{http.MethodPatch, "/api/admin/users/" + id + "/email", false},
		{http.MethodPost, "/api/admin/users/" + id + "/billing-email-sync", false},
		{http.MethodPost, "/api/admin/users/" + id + "/sessions/revoke", false},
		{http.MethodPost, "/api/admin/users/" + id + "/password-reset", true},
		{http.MethodPost, "/api/admin/users/" + id + "/2fa/reset", false},
		{http.MethodPost, "/api/admin/users/" + id + "/suspend", false},
		{http.MethodPost, "/api/admin/users/" + id + "/unsuspend", false},
		{http.MethodPost, "/api/admin/users/" + id + "/impersonation", true},
		{http.MethodGet, "/api/admin/impersonations", true},
		{http.MethodPost, "/api/admin/impersonations/x1/end", true},
		{http.MethodGet, "/api/admin/organizations", true},
		{http.MethodGet, "/api/admin/organizations/x1/billing", true},
		{http.MethodGet, "/api/admin/workspaces", true},
		{http.MethodGet, "/api/admin/workspaces/x1/billing", true},
		{http.MethodGet, "/api/admin/workspaces/x1/usage", true},
		{http.MethodGet, "/api/admin/audit-events", true},
		{http.MethodGet, "/api/admin/demos", true},
		{http.MethodPost, "/api/admin/demos/x1/refresh", false},
		{http.MethodGet, "/api/admin/email-queue", true},
		{http.MethodGet, "/api/admin/playground/workspaces", true},
		{http.MethodPost, "/api/admin/inbound-emails/x1/recover", false},
	}
	for _, route := range routes {
		body := `{"reason":"route check","email":"probe@customer.test"}`
		rec := s.do(adminRequest{method: route.method, path: route.path, body: body, cookies: []*http.Cookie{supportCookie}})
		refused := rec.Code == http.StatusForbidden && errorCode(t, rec) == "admin_permission_required"
		if refused == route.supportAllowed {
			t.Errorf("support %s %s: status %d %s, allowed=%v", route.method, route.path, rec.Code, rec.Body, route.supportAllowed)
		}
		// A platform admin with no role gets nothing.
		rec = s.do(adminRequest{method: route.method, path: route.path, body: body, cookies: []*http.Cookie{noRoleCookie}})
		if rec.Code != http.StatusForbidden || errorCode(t, rec) != "admin_permission_required" {
			t.Errorf("no-role %s %s: status %d, want permission refused", route.method, route.path, rec.Code)
		}
	}
	if stored := reloadAdminTestUser(t, s.db, s.customer.ID); stored.Email != s.customer.Email || stored.SuspendedAt != nil {
		t.Fatalf("support account changed the user: %+v", stored)
	}
}

func reloadAdminTestUser(t *testing.T, db *gorm.DB, id string) *model.User {
	t.Helper()
	var user model.User
	if err := db.Where("id = ?", id).First(&user).Error; err != nil {
		t.Fatal(err)
	}
	return &user
}

func TestAdminSuspendBlocksTheUserAndIsAudited(t *testing.T) {
	s := newAdminServer(t)
	cookie := s.signInAs(s.operator, s.secret)
	other, _ := s.createUser("other-ops@helpin.test", model.PlatformRoleOperator, true)

	// Another platform admin: takeover actions are refused, suspension is the
	// deliberate way to stop a rogue operator.
	for _, takeover := range []adminRequest{
		{method: http.MethodPatch, path: "/api/admin/users/" + other.ID + "/email", body: `{"email":"mine@evil.test","reason":"x","mark_verified":true}`},
		{method: http.MethodPost, path: "/api/admin/users/" + other.ID + "/2fa/reset", body: `{"reason":"x"}`},
		{method: http.MethodPost, path: "/api/admin/users/" + other.ID + "/passkeys/remove", body: `{"reason":"x"}`},
	} {
		takeover.cookies = []*http.Cookie{cookie}
		if rec := s.do(takeover); rec.Code != http.StatusForbidden || errorCode(t, rec) != "protected_user" {
			t.Fatalf("%s %s on a platform admin: status %d %s", takeover.method, takeover.path, rec.Code, rec.Body)
		}
	}
	// The operator's own ID in another spelling is still the operator.
	// (SQLite finds no row for it; Postgres finds the row and refuses it as a
	// self-action. Either way nothing may change.)
	if rec := s.do(adminRequest{method: http.MethodPost, path: "/api/admin/users/" + strings.ToUpper(s.operator.ID) + "/sessions/revoke", body: `{"reason":"x"}`, cookies: []*http.Cookie{cookie}}); rec.Code == http.StatusOK || reloadAdminTestUser(t, s.db, s.operator.ID).SessionsRevokedAt != nil {
		t.Fatalf("self action with an uppercase id went through: status %d %s", rec.Code, rec.Body)
	}
	rec := s.do(adminRequest{method: http.MethodPost, path: "/api/admin/users/" + other.ID + "/suspend", body: `{"reason":"rogue operator"}`, cookies: []*http.Cookie{cookie}})
	if rec.Code != http.StatusOK {
		t.Fatalf("suspend platform admin: status %d %s", rec.Code, rec.Body)
	}
	s.db.Model(&model.User{}).Where("id = ?", other.ID).Update("suspended_at", nil)
	rec = s.do(adminRequest{method: http.MethodPost, path: "/api/admin/users/" + s.customer.ID + "/suspend", body: `{"reason":"abuse report 7"}`, cookies: []*http.Cookie{cookie}})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"suspended_at":"`) {
		t.Fatalf("suspend: status %d %s", rec.Code, rec.Body)
	}
	stored := reloadAdminTestUser(t, s.db, s.customer.ID)
	if stored.SuspendedAt == nil || stored.SessionsRevokedAt == nil {
		t.Fatalf("suspend did not take: %+v", stored)
	}
	rec = s.do(adminRequest{method: http.MethodGet, path: "/api/admin/users?status=suspended", cookies: []*http.Cookie{cookie}})
	if !strings.Contains(rec.Body.String(), s.customer.ID) || strings.Contains(rec.Body.String(), s.operator.ID) {
		t.Fatalf("suspended filter: %s", rec.Body)
	}
	rec = s.do(adminRequest{method: http.MethodPost, path: "/api/admin/users/" + s.customer.ID + "/unsuspend", body: `{"reason":"appeal accepted"}`, cookies: []*http.Cookie{cookie}})
	if rec.Code != http.StatusOK || reloadAdminTestUser(t, s.db, s.customer.ID).SuspendedAt != nil {
		t.Fatalf("unsuspend: status %d %s", rec.Code, rec.Body)
	}
	var actions []string
	s.db.Model(&eerepository.AdminAuditEvent{}).Where("target_id = ?", s.customer.ID).Order("created_at").Pluck("action", &actions)
	if strings.Join(actions, ",") != "user.suspend,user.unsuspend" {
		t.Fatalf("audit actions = %v", actions)
	}
}

func TestAdminEmailRestoreIsPrivilegedAndAudited(t *testing.T) {
	s := newAdminServer(t)
	req := adminRequest{method: http.MethodPost, path: "/api/admin/email-pauses/p1/restore", cookies: []*http.Cookie{s.signInAs(s.operator, s.secret)}, body: "{}"}
	if rec := s.do(req); rec.Code != http.StatusBadRequest || len(*s.recoverCalls) != 0 {
		t.Fatalf("missing reason: %d", rec.Code)
	}
	req.body = `{"reason":"Verified sender protection"}`
	if rec := s.do(req); rec.Code != http.StatusOK || len(*s.recoverCalls) != 1 {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}
	var event eerepository.AdminAuditEvent
	if err := s.db.Where("action = ? AND target_id = ?", "email.sending.restore", "p1").First(&event).Error; err != nil || event.Reason != "Verified sender protection" {
		t.Fatalf("audit: %+v %v", event, err)
	}
	limited, secret := s.createUser("limited@helpin.test", model.PlatformRoleSupport, true)
	req.cookies = []*http.Cookie{s.signInAs(limited, secret)}
	if rec := s.do(req); rec.Code != http.StatusForbidden || len(*s.recoverCalls) != 1 {
		t.Fatalf("read-only access: %d", rec.Code)
	}
}

func TestAdminReactivateBounceIsPrivilegedAndAudited(t *testing.T) {
	s := newAdminServer(t)
	cookie := s.signInAs(s.operator, s.secret)
	req := adminRequest{method: http.MethodPost, path: "/api/admin/webhook-events/b1/reactivate", cookies: []*http.Cookie{cookie}, body: `{"address":"billing@example.com"}`}
	if rec := s.do(req); rec.Code != http.StatusBadRequest || errorCode(t, rec) != "reason_required" || len(*s.recoverCalls) != 0 {
		t.Fatalf("missing reason: %d %s", rec.Code, rec.Body)
	}
	req.body = `{"address":"billing@example.com","reason":"Recipient confirmed mailbox restored"}`
	if rec := s.do(req); rec.Code != http.StatusOK || len(*s.recoverCalls) != 1 || (*s.recoverCalls)[0]["address"] != "billing@example.com" {
		t.Fatalf("reactivate: %d %s", rec.Code, rec.Body)
	}
	var event eerepository.AdminAuditEvent
	if err := s.db.Where("action = ? AND target_id = ?", "email.bounce.reactivate", "b1").First(&event).Error; err != nil || event.Reason != "Recipient confirmed mailbox restored" {
		t.Fatalf("audit: %+v %v", event, err)
	}
	limited, secret := s.createUser("limited@helpin.test", model.PlatformRoleSupport, true)
	req.cookies = []*http.Cookie{s.signInAs(limited, secret)}
	if rec := s.do(req); rec.Code != http.StatusForbidden || len(*s.recoverCalls) != 1 {
		t.Fatalf("read-only operator: %d %s", rec.Code, rec.Body)
	}
}

func TestAdminRecoverInboundIsAuditedBeforeItRuns(t *testing.T) {
	s := newAdminServer(t)
	cookie := s.signInAs(s.operator, s.secret)
	recover := adminRequest{method: http.MethodPost, path: "/api/admin/inbound-emails/in1/recover", cookies: []*http.Cookie{cookie}}

	recover.body = `{"conversation_id":"c9"}`
	if rec := s.do(recover); rec.Code != http.StatusBadRequest || errorCode(t, rec) != "reason_required" || len(*s.recoverCalls) != 0 {
		t.Fatalf("recover without reason: status %d calls %d", rec.Code, len(*s.recoverCalls))
	}
	recover.body = `{"conversation_id":"c9","reason":"stuck since Monday"}`
	if rec := s.do(recover); rec.Code != http.StatusAccepted {
		t.Fatalf("recover: status %d %s", rec.Code, rec.Body)
	}
	if len(*s.recoverCalls) != 1 || (*s.recoverCalls)[0]["conversation_id"] != "c9" {
		t.Fatalf("shared handler got %v, want the original body", *s.recoverCalls)
	}
	var event eerepository.AdminAuditEvent
	if err := s.db.Where("action = ? AND target_id = ?", "email.inbound.recover", "in1").First(&event).Error; err != nil || event.Reason != "stuck since Monday" {
		t.Fatalf("recover audit = %+v, %v", event, err)
	}
}

func TestImpersonationEndToEnd(t *testing.T) {
	s := newAdminServer(t)
	cookie := s.signInAs(s.operator, s.secret)

	// Refused targets: yourself and other platform admins.
	other, _ := s.createUser("ops2@helpin.test", model.PlatformRoleSupport, true)
	for _, target := range []string{s.operator.ID, other.ID} {
		rec := s.do(adminRequest{method: http.MethodPost, path: "/api/admin/users/" + target + "/impersonation", body: `{"reason":"x"}`, cookies: []*http.Cookie{cookie}})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("impersonate %s: status %d %s", target, rec.Code, rec.Body)
		}
	}

	rec := s.do(adminRequest{method: http.MethodPost, path: "/api/admin/users/" + s.customer.ID + "/impersonation", body: `{"reason":"Ticket 12: can't see invoices"}`, cookies: []*http.Cookie{cookie}})
	if rec.Code != http.StatusCreated {
		t.Fatalf("start: status %d %s", rec.Code, rec.Body)
	}
	var start eeservice.ImpersonationStart
	_ = json.Unmarshal(rec.Body.Bytes(), &start)
	prefix := "https://app.helpin.test/impersonate#code="
	if !strings.HasPrefix(start.AppURL, prefix) || time.Until(start.ExpiresAt) > eeservice.ImpersonationMaxDuration {
		t.Fatalf("start = %+v", start)
	}
	code := strings.TrimPrefix(start.AppURL, prefix)
	var stored eerepository.ImpersonationSession
	s.db.Where("id = ?", start.SessionID).First(&stored)
	if stored.CodeHash == "" || strings.Contains(stored.CodeHash, code) {
		t.Fatalf("code must be stored hashed: %+v", stored)
	}

	exchange := func(c string) *httptest.ResponseRecorder {
		return s.appRequest(http.MethodPost, "/api/auth/impersonation/exchange", fmt.Sprintf(`{"code":%q}`, c), "")
	}
	rec = exchange(code)
	if rec.Code != http.StatusOK {
		t.Fatalf("exchange: status %d %s", rec.Code, rec.Body)
	}
	if rec.Result().Header.Get("Set-Cookie") != "" {
		t.Fatal("exchange must not set cookies")
	}
	var token eeservice.ImpersonationToken
	_ = json.Unmarshal(rec.Body.Bytes(), &token)
	if token.User.ID != s.customer.ID || token.OperatorEmail != s.operator.Email || time.Until(token.ExpiresAt) > auth.ImpersonationTokenTTL {
		t.Fatalf("token = %+v", token)
	}
	if rec := exchange(code); rec.Code != http.StatusUnauthorized {
		t.Fatalf("second exchange of the same code: status %d, want 401", rec.Code)
	}

	// Reads work as the user; writes are refused.
	rec = s.appRequest(http.MethodGet, "/api/auth/me", "", token.AccessToken)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), s.customer.ID) || !strings.Contains(rec.Body.String(), `"impersonating":true`) {
		t.Fatalf("read as user: status %d %s", rec.Code, rec.Body)
	}
	if rec := s.appRequest(http.MethodPost, "/api/tasks", `{}`, token.AccessToken); rec.Code != http.StatusForbidden || errorCode(t, rec) != "impersonation_read_only" {
		t.Fatalf("write as user: status %d %s", rec.Code, rec.Body)
	}
	// The token is useless on the admin API.
	if rec := s.do(adminRequest{method: http.MethodGet, path: "/api/admin/users", bearer: token.AccessToken}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("impersonation token on admin API: status %d", rec.Code)
	}

	rec = s.appRequest(http.MethodPost, "/api/auth/impersonation/refresh", `{}`, token.AccessToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("refresh: status %d %s", rec.Code, rec.Body)
	}
	var renewed eeservice.ImpersonationToken
	_ = json.Unmarshal(rec.Body.Bytes(), &renewed)

	// Demoting the operator ends renewals at once.
	s.db.Model(&model.User{}).Where("id = ?", s.operator.ID).Update("platform_role", nil)
	if rec := s.appRequest(http.MethodPost, "/api/auth/impersonation/refresh", `{}`, renewed.AccessToken); rec.Code != http.StatusUnauthorized {
		t.Fatalf("refresh after demotion: status %d", rec.Code)
	}
	s.db.Model(&model.User{}).Where("id = ?", s.operator.ID).Update("platform_role", model.PlatformRoleOperator)

	// Demotion also stops ordinary reads with tokens already issued.
	s.db.Model(&model.User{}).Where("id = ?", s.operator.ID).Update("platform_role", nil)
	if rec := s.appRequest(http.MethodGet, "/api/auth/me", "", renewed.AccessToken); rec.Code != http.StatusUnauthorized {
		t.Fatalf("read after demotion: status %d", rec.Code)
	}
	s.db.Model(&model.User{}).Where("id = ?", s.operator.ID).Update("platform_role", model.PlatformRoleOperator)
	if rec := s.appRequest(http.MethodGet, "/api/auth/me", "", renewed.AccessToken); rec.Code != http.StatusOK {
		t.Fatalf("read before end: status %d %s", rec.Code, rec.Body)
	}

	if rec := s.appRequest(http.MethodPost, "/api/auth/impersonation/end", `{}`, renewed.AccessToken); rec.Code != http.StatusNoContent {
		t.Fatalf("end: status %d %s", rec.Code, rec.Body)
	}
	if rec := s.appRequest(http.MethodPost, "/api/auth/impersonation/end", `{}`, renewed.AccessToken); rec.Code != http.StatusNoContent {
		t.Fatalf("retry ending the same session: %d", rec.Code)
	}
	// Both tokens issued for the session stop working for ordinary reads at once.
	for _, issued := range []string{token.AccessToken, renewed.AccessToken} {
		if rec := s.appRequest(http.MethodGet, "/api/auth/me", "", issued); rec.Code != http.StatusUnauthorized || errorCode(t, rec) != "impersonation_ended" {
			t.Fatalf("read after end: status %d %s", rec.Code, rec.Body)
		}
	}
	if rec := s.appRequest(http.MethodPost, "/api/auth/impersonation/refresh", `{}`, renewed.AccessToken); rec.Code != http.StatusUnauthorized {
		t.Fatalf("refresh after end: status %d", rec.Code)
	}
	var actions []string
	s.db.Model(&eerepository.AdminAuditEvent{}).Where("target_id = ?", s.customer.ID).Order("created_at").Pluck("action", &actions)
	if strings.Join(actions, ",") != "user.impersonation.start,user.impersonation.end" {
		t.Fatalf("audit actions = %v", actions)
	}

	// Refresh and end refuse cookies and non-impersonation tokens.
	appToken, _, _ := s.jwt.GenerateTokenPair(s.customer.ID, s.customer.Email, false)
	if rec := s.appRequest(http.MethodPost, "/api/auth/impersonation/refresh", `{}`, appToken); rec.Code != http.StatusUnauthorized {
		t.Fatalf("refresh with an app token: status %d", rec.Code)
	}
}

func TestImpersonationRefusesSuspendedTargetAndExpiredCode(t *testing.T) {
	s := newAdminServer(t)
	cookie := s.signInAs(s.operator, s.secret)
	start := func() eeservice.ImpersonationStart {
		rec := s.do(adminRequest{method: http.MethodPost, path: "/api/admin/users/" + s.customer.ID + "/impersonation", body: `{"reason":"r","duration_minutes":90}`, cookies: []*http.Cookie{cookie}})
		var out eeservice.ImpersonationStart
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	first := start()
	if d := time.Until(first.ExpiresAt); d > eeservice.ImpersonationMaxDuration || d < eeservice.ImpersonationMaxDuration-time.Minute {
		t.Fatalf("requested 90 minutes, session lasts %v; want capped at 30", d)
	}
	// An expired code is refused.
	if result := s.db.Model(&eerepository.ImpersonationSession{}).Where("id = ?", first.SessionID).Update("code_expires_at", time.Now().UTC().Add(-time.Second)); result.Error != nil || result.RowsAffected != 1 {
		t.Fatalf("expire code: rows=%d err=%v", result.RowsAffected, result.Error)
	}
	code := first.AppURL[strings.Index(first.AppURL, "code=")+5:]
	if rec := s.appRequest(http.MethodPost, "/api/auth/impersonation/exchange", fmt.Sprintf(`{"code":%q}`, code), ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expired code: status %d", rec.Code)
	}
	// Revoking the customer's sessions also invalidates pending exchanges and issued view-as tokens.
	pending := start()
	active := start()
	exchange := func(session eeservice.ImpersonationStart) *httptest.ResponseRecorder {
		_, code, ok := strings.Cut(session.AppURL, "#code=")
		if !ok {
			t.Fatal("missing exchange code")
		}
		return s.appRequest(http.MethodPost, "/api/auth/impersonation/exchange", fmt.Sprintf(`{"code":%q}`, code), "")
	}
	exchanged := exchange(active)
	var issued eeservice.ImpersonationToken
	if exchanged.Code != http.StatusOK || json.Unmarshal(exchanged.Body.Bytes(), &issued) != nil || issued.AccessToken == "" {
		t.Fatal("expected an issued view-as token")
	}
	if rec := s.do(adminRequest{method: http.MethodPost, path: "/api/admin/users/" + s.customer.ID + "/sessions/revoke", body: `{"reason":"account recovery"}`, cookies: []*http.Cookie{cookie}}); rec.Code != http.StatusOK {
		t.Fatalf("revoke customer sessions: %d", rec.Code)
	}
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"exchange": exchange(pending),
		"refresh":  s.appRequest(http.MethodPost, "/api/auth/impersonation/refresh", "{}", issued.AccessToken),
		"read":     s.appRequest(http.MethodGet, "/api/auth/me", "", issued.AccessToken),
	} {
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s after revocation: %d", name, rec.Code)
		}
	}
	// A user suspended after the session started can't be viewed.
	second := start()
	s.db.Model(&model.User{}).Where("id = ?", s.customer.ID).Update("suspended_at", time.Now())
	code = second.AppURL[strings.Index(second.AppURL, "code=")+5:]
	if rec := s.appRequest(http.MethodPost, "/api/auth/impersonation/exchange", fmt.Sprintf(`{"code":%q}`, code), ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("suspended target: status %d", rec.Code)
	}
	if rec := s.do(adminRequest{method: http.MethodPost, path: "/api/admin/users/" + s.customer.ID + "/impersonation", body: `{"reason":"r"}`, cookies: []*http.Cookie{cookie}}); rec.Code != http.StatusConflict {
		t.Fatalf("start on suspended user: status %d", rec.Code)
	}
}

func TestAdminSignOutEndsCopiedSessions(t *testing.T) {
	s := newAdminServer(t)
	cookies := s.signIn()
	refresh := cookieNamed(cookies, adminRefreshCookie)
	access := cookieNamed(cookies, adminAccessCookie)
	time.Sleep(1100 * time.Millisecond) // revocation compares whole seconds
	if rec := s.do(adminRequest{method: http.MethodPost, path: "/api/admin/auth/signout", body: `{}`, cookies: []*http.Cookie{access}}); rec.Code != http.StatusNoContent {
		t.Fatalf("sign-out: status %d", rec.Code)
	}
	if rec := s.do(adminRequest{method: http.MethodPost, path: "/api/admin/auth/refresh", body: `{}`, cookies: []*http.Cookie{refresh}}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("copied refresh token after sign-out: status %d, want 401", rec.Code)
	}
	if rec := s.do(adminRequest{method: http.MethodGet, path: "/api/admin/me", cookies: []*http.Cookie{access}}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("copied access token after sign-out: status %d, want 401", rec.Code)
	}
}

// TestEditionGETRoutesAreClassified walks the EE app routes, which the shared
// router test can't see, and checks the view-as block list against them.
func TestEditionGETRoutesAreClassified(t *testing.T) {
	routes := NewRoutes(&BillingHandler{}, &AIUsageHandler{}, nil)
	r := chi.NewRouter()
	r.Route("/api", func(r chi.Router) {
		routes.RegisterPublic(r)
		routes.RegisterAuthenticated(r)
		r.Route("/workspaces/{id}", routes.RegisterWorkspace)
	})
	want := map[string]bool{ // route -> blocked for view-as sessions
		"/api/ai-pricing":                          false,
		"/api/organizations/{id}/billing":          false,
		"/api/organizations/{id}/billing/cards":    false,
		"/api/organizations/{id}/billing/invoices": true,
		"/api/workspaces/{id}/billing":             false,
		"/api/workspaces/{id}/billing/usage":       false,
	}
	seen := map[string]bool{}
	_ = chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if method != http.MethodGet {
			return nil
		}
		route = strings.ReplaceAll(route, "/*/", "/")
		seen[route] = true
		blocked, known := want[route]
		if !known {
			t.Errorf("unclassified EE GET route %s: check it for view-as safety and add it here", route)
			return nil
		}
		path := strings.NewReplacer("{id}", "x1").Replace(route)
		if got := middleware.ImpersonationDenial(httptest.NewRequest(http.MethodGet, path, nil)) != ""; got != blocked {
			t.Errorf("GET %s: blocked=%v, want %v", route, got, blocked)
		}
		return nil
	})
	for route := range want {
		if !seen[route] {
			t.Errorf("expected EE GET route %s is gone; update this list", route)
		}
	}
}
