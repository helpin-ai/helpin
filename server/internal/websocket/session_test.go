package websocket

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"nhooyr.io/websocket"

	"github.com/helpin-ai/helpin/server/internal/auth"
)

func TestServeHTTPRefusesConsoleAndViewAsUserTokens(t *testing.T) {
	jwt := auth.NewJWTManager("test-secret")
	handler := NewHandler(NewHub(), jwt)
	adminToken, _, err := jwt.GenerateAdminTokenPair("admin-1", "ops@example.com", time.Now(), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	viewToken, _, err := jwt.GenerateImpersonationToken("user-1", "user@example.com", "session-1", "admin-1", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for name, token := range map[string]string{"admin console": adminToken, "view as user": viewToken} {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/ws?workspace_id=ws-1&token="+token, nil))
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status %d, want 403", rec.Code)
			}
		})
	}
}

func TestServeHTTPRefusesEndedSessionAtConnect(t *testing.T) {
	jwt := auth.NewJWTManager("test-secret")
	handler := NewHandler(NewHub(), jwt)
	handler.SetSessionCheck(func(context.Context, *auth.Claims) (bool, error) { return false, nil })
	token, _, err := jwt.GenerateTokenPair("user-1", "user@example.com", false)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/ws?workspace_id=ws-1&token="+token, nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status %d, want 401", rec.Code)
	}
}

func TestOpenConnectionClosesWhenTheSessionEnds(t *testing.T) {
	previous := sessionRecheckInterval
	sessionRecheckInterval = 20 * time.Millisecond
	defer func() { sessionRecheckInterval = previous }()

	jwt := auth.NewJWTManager("test-secret")
	handler := NewHandler(NewHub(), jwt)
	var allowed atomic.Bool
	allowed.Store(true)
	handler.SetSessionCheck(func(context.Context, *auth.Claims) (bool, error) { return allowed.Load(), nil })
	server := httptest.NewServer(handler)
	defer server.Close()
	token, _, err := jwt.GenerateTokenPair("user-1", "user@example.com", false)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/api/ws?workspace_id=ws-1&token="+token, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.CloseNow()

	allowed.Store(false) // the account is suspended or signed out everywhere
	for {
		if _, _, err := conn.Read(ctx); err != nil {
			var closeErr websocket.CloseError
			if !errors.As(err, &closeErr) || closeErr.Code != websocket.StatusPolicyViolation {
				t.Fatalf("connection ended with %v, want a policy-violation close", err)
			}
			return
		}
	}
}
