package middleware

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/helpin-ai/helpin/server/internal/auth"
	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestRequireAuth_ValidToken(t *testing.T) {
	jwtMgr := auth.NewJWTManager("test-secret")
	accessToken, _, err := jwtMgr.GenerateTokenPair("user-abc", "alice@example.com", false)
	if err != nil {
		t.Fatalf("GenerateTokenPair() error: %v", err)
	}

	var capturedUserID, capturedEmail string
	var capturedClaims *auth.Claims
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedUserID = GetUserID(r.Context())
		capturedEmail = GetUserEmail(r.Context())
		capturedClaims = ClaimsFrom(r.Context())
		w.WriteHeader(http.StatusOK)
	})

	handler := RequireAuth(jwtMgr)(inner)

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer "+accessToken)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if capturedUserID != "user-abc" {
		t.Errorf("UserID = %q, want %q", capturedUserID, "user-abc")
	}
	if capturedEmail != "alice@example.com" {
		t.Errorf("Email = %q, want %q", capturedEmail, "alice@example.com")
	}
	if capturedClaims == nil || capturedClaims.TokenUse != auth.TokenUseAccess {
		t.Fatalf("expected access claims in context, got %+v", capturedClaims)
	}
}

func TestRequireAuth_ValidTokenCookie(t *testing.T) {
	jwtMgr := auth.NewJWTManager("test-secret")
	accessToken, _, err := jwtMgr.GenerateTokenPair("user-cookie", "cookie@example.com", false)
	if err != nil {
		t.Fatalf("GenerateTokenPair() error: %v", err)
	}

	var capturedUserID, capturedEmail string
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedUserID = GetUserID(r.Context())
		capturedEmail = GetUserEmail(r.Context())
		w.WriteHeader(http.StatusOK)
	})

	handler := RequireAuth(jwtMgr)(inner)

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.AddCookie(&http.Cookie{Name: accessTokenCookieName, Value: accessToken})
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if capturedUserID != "user-cookie" {
		t.Errorf("UserID = %q, want %q", capturedUserID, "user-cookie")
	}
	if capturedEmail != "cookie@example.com" {
		t.Errorf("Email = %q, want %q", capturedEmail, "cookie@example.com")
	}
}

func TestRequireAuth_RejectsRefreshToken(t *testing.T) {
	jwtMgr := auth.NewJWTManager("test-secret")
	_, refreshToken, err := jwtMgr.GenerateTokenPair("user-abc", "alice@example.com", false)
	if err != nil {
		t.Fatalf("GenerateTokenPair() error: %v", err)
	}

	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("inner handler should not be called")
	})
	handler := RequireAuth(jwtMgr)(inner)

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer "+refreshToken)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestRequireAuth_RejectsAdminConsoleToken(t *testing.T) {
	jwtMgr := auth.NewJWTManager("test-secret")
	accessToken, _, err := jwtMgr.GenerateAdminTokenPair("admin-1", "ops@example.com", time.Now(), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatalf("GenerateAdminTokenPair() error: %v", err)
	}
	handler := RequireAuth(jwtMgr)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("inner handler should not be called")
	}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer "+accessToken)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestRequireAuth_MissingAuthorizationHeader(t *testing.T) {
	jwtMgr := auth.NewJWTManager("test-secret")
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("inner handler should not be called")
	})

	handler := RequireAuth(jwtMgr)(inner)

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}

	var apiErr model.APIError
	if err := json.NewDecoder(rec.Body).Decode(&apiErr); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if apiErr.Error == "" {
		t.Error("expected non-empty error message")
	}
}

func TestRequireAuth_InvalidHeaderFormat(t *testing.T) {
	jwtMgr := auth.NewJWTManager("test-secret")
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("inner handler should not be called")
	})

	handler := RequireAuth(jwtMgr)(inner)

	tests := []struct {
		name   string
		header string
	}{
		{"no Bearer prefix", "Token some-token"},
		{"just the token", "some-token-without-prefix"},
		{"empty Bearer value", "Bearer"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			req.Header.Set("Authorization", tt.header)
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Errorf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
			}

			var apiErr model.APIError
			if err := json.NewDecoder(rec.Body).Decode(&apiErr); err != nil {
				t.Fatalf("failed to decode response: %v", err)
			}
			if apiErr.Error == "" {
				t.Error("expected non-empty error message")
			}
		})
	}
}

func TestRequireAuth_ExpiredToken(t *testing.T) {
	secret := "test-secret"
	jwtMgr := auth.NewJWTManager(secret)

	// Create a token that expired 1 hour ago
	claims := &auth.Claims{
		UserID: "user-expired",
		Email:  "expired@example.com",
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(-1 * time.Hour)),
			IssuedAt:  jwt.NewNumericDate(time.Now().Add(-2 * time.Hour)),
			Subject:   "user-expired",
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenString, err := token.SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("failed to sign expired token: %v", err)
	}

	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("inner handler should not be called")
	})

	handler := RequireAuth(jwtMgr)(inner)

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer "+tokenString)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}

	var apiErr model.APIError
	if err := json.NewDecoder(rec.Body).Decode(&apiErr); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if apiErr.Error == "" {
		t.Error("expected non-empty error message")
	}
}

func TestRequireAuth_WrongSecret(t *testing.T) {
	// Generate token with one secret
	otherMgr := auth.NewJWTManager("other-secret")
	accessToken, _, err := otherMgr.GenerateTokenPair("user-xyz", "xyz@example.com", false)
	if err != nil {
		t.Fatalf("GenerateTokenPair() error: %v", err)
	}

	// Validate with a different secret
	jwtMgr := auth.NewJWTManager("test-secret")
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("inner handler should not be called")
	})

	handler := RequireAuth(jwtMgr)(inner)

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer "+accessToken)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}

	var apiErr model.APIError
	if err := json.NewDecoder(rec.Body).Decode(&apiErr); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if apiErr.Error == "" {
		t.Error("expected non-empty error message")
	}
}

func TestRequireAuth_ViewAsUserTokenIsReadOnly(t *testing.T) {
	jwtMgr := auth.NewJWTManager("test-secret")
	token, _, err := jwtMgr.GenerateImpersonationToken("user-1", "user@example.com", "session-1", "admin-1", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	SetImpersonationSessionCheck(func(context.Context, *auth.Claims) (bool, error) { return true, nil })
	t.Cleanup(func() { SetImpersonationSessionCheck(nil) })
	var sawImpersonation ImpersonationInfo
	var sawUser string
	handler := RequireAuth(jwtMgr)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawImpersonation, _ = ImpersonationFrom(r.Context())
		sawUser = GetUserID(r.Context())
		w.WriteHeader(http.StatusOK)
	}))
	tests := []struct {
		method, path string
		status       int
		code         string
	}{
		{http.MethodGet, "/api/support/inbox/conversations/c1", http.StatusOK, ""},
		{http.MethodGet, "/api/docs/redirects/targets", http.StatusOK, ""},
		{http.MethodGet, "/api/docs/redirects/imports", http.StatusOK, ""},
		{http.MethodGet, "/api/docs/redirects/imports/batch-1", http.StatusForbidden, "impersonation_forbidden"},
		{http.MethodGet, "/api/docs/redirects/imports/batch-1/", http.StatusForbidden, "impersonation_forbidden"},
		{http.MethodPost, "/api/pm/tasks", http.StatusForbidden, "impersonation_read_only"},
		{http.MethodDelete, "/api/pm/tasks/t1", http.StatusForbidden, "impersonation_read_only"},
		{http.MethodGet, "/api/invitations", http.StatusForbidden, "impersonation_forbidden"},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			sawUser = ""
			req := httptest.NewRequest(tt.method, tt.path, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			var body model.APIError
			_ = json.NewDecoder(rec.Body).Decode(&body)
			if rec.Code != tt.status || body.Code != tt.code {
				t.Fatalf("status %d code %q, want %d %q", rec.Code, body.Code, tt.status, tt.code)
			}
			if tt.status == http.StatusOK && (sawUser != "user-1" || sawImpersonation.SessionID != "session-1" || sawImpersonation.ActorID != "admin-1") {
				t.Fatalf("handler saw user %q impersonation %+v", sawUser, sawImpersonation)
			}
			if tt.status != http.StatusOK && sawUser != "" {
				t.Fatal("handler ran for a refused request")
			}
		})
	}
}

// Every view-as request rechecks its session: an ended session's token stops
// at once, a failed check fails closed, and no registered check refuses all.
func TestRequireAuth_ViewAsUserTokenStopsWhenTheSessionEnds(t *testing.T) {
	jwtMgr := auth.NewJWTManager("test-secret")
	token, _, err := jwtMgr.GenerateImpersonationToken("user-1", "user@example.com", "session-1", "admin-1", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { SetImpersonationSessionCheck(nil) })
	handler := RequireAuth(jwtMgr)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	var gotSession string
	for _, tc := range []struct {
		name   string
		check  ImpersonationSessionCheck
		status int
	}{
		{"active", func(_ context.Context, c *auth.Claims) (bool, error) {
			gotSession = c.ImpersonationID
			return true, nil
		}, http.StatusOK},
		{"ended", func(context.Context, *auth.Claims) (bool, error) { return false, nil }, http.StatusUnauthorized},
		{"check failed", func(context.Context, *auth.Claims) (bool, error) { return false, errors.New("db down") }, http.StatusServiceUnavailable},
		{"no check registered", nil, http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			SetImpersonationSessionCheck(tc.check)
			req := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status %d, want %d", rec.Code, tc.status)
			}
		})
	}
	if gotSession != "session-1" {
		t.Fatalf("check saw session %q", gotSession)
	}
}

func TestRequireAuth_RefusesUnknownAudience(t *testing.T) {
	secret := "test-secret"
	claims := auth.Claims{UserID: "user-1", TokenUse: auth.TokenUseAccess, RegisteredClaims: jwt.RegisteredClaims{
		Audience: jwt.ClaimStrings{"some-future-token"}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute)),
	}}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	handler := RequireAuth(auth.NewJWTManager(secret))(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("inner handler should not be called")
	}))
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestRequireActiveAccount(t *testing.T) {
	jwtMgr := auth.NewJWTManager("test-secret")
	token, _, err := jwtMgr.GenerateTokenPair("user-1", "user@example.com", false)
	if err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(5 * time.Second)
	earlier := time.Now().Add(-time.Hour)
	tests := []struct {
		name   string
		status AccountStatus
		err    error
		want   int
		code   string
	}{
		{"active", AccountStatus{Exists: true}, nil, http.StatusOK, ""},
		{"signed out before this token", AccountStatus{Exists: true, SessionsRevokedAt: &earlier}, nil, http.StatusOK, ""},
		{"suspended", AccountStatus{Exists: true, SuspendedAt: &earlier}, nil, http.StatusForbidden, "account_suspended"},
		{"signed out after this token", AccountStatus{Exists: true, SessionsRevokedAt: &later}, nil, http.StatusUnauthorized, "session_revoked"},
		{"deleted", AccountStatus{}, nil, http.StatusUnauthorized, "session_invalid"},
		{"lookup failed", AccountStatus{}, errors.New("db down"), http.StatusServiceUnavailable, "session_check_failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lookups := 0
			active := RequireActiveAccount(func(context.Context, string) (AccountStatus, error) {
				lookups++
				return tt.status, tt.err
			}, time.Minute)
			handler := RequireAuth(jwtMgr)(active(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })))
			for i := 0; i < 2; i++ {
				req := httptest.NewRequest(http.MethodGet, "/test", nil)
				req.Header.Set("Authorization", "Bearer "+token)
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, req)
				var body model.APIError
				_ = json.NewDecoder(rec.Body).Decode(&body)
				if rec.Code != tt.want || body.Code != tt.code {
					t.Fatalf("request %d: status %d code %q, want %d %q", i, rec.Code, body.Code, tt.want, tt.code)
				}
			}
			if tt.err == nil && lookups != 1 {
				t.Fatalf("lookups = %d, want 1 (cached)", lookups)
			}
		})
	}
}
