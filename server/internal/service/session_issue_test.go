package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/auth"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func suspendForTest(t *testing.T, userRepo *repository.UserRepository, email string) *model.User {
	t.Helper()
	ctx := context.Background()
	user, err := userRepo.GetByEmail(ctx, email)
	if err != nil || user == nil {
		t.Fatalf("load %s: %v", email, err)
	}
	if err := userRepo.WithTx(ctx, func(_ *repository.UserRepository, tx *gorm.DB) error {
		return tx.Model(&model.User{}).Where("id = ?", user.ID).Update("suspended_at", time.Now()).Error
	}); err != nil {
		t.Fatalf("suspend: %v", err)
	}
	return user
}

func TestSuspendedAccountIsRefusedOnEverySignInPath(t *testing.T) {
	svc, userRepo := newAuthService(t)
	ctx := context.Background()
	signup, err := svc.Signup(ctx, model.SignupRequest{Email: "held@example.com", Password: "password123", FullName: "Held"})
	if err != nil {
		t.Fatalf("signup: %v", err)
	}
	suspendForTest(t, userRepo, "held@example.com")

	if _, err := svc.Signin(ctx, model.SigninRequest{Email: "held@example.com", Password: "password123"}); !errors.Is(err, ErrAccountSuspended) {
		t.Errorf("password sign-in: %v, want ErrAccountSuspended", err)
	}
	if _, err := svc.Signin(ctx, model.SigninRequest{Email: "held@example.com", Password: "wrong-password"}); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("wrong password must not reveal the suspension: %v", err)
	}
	if _, err := svc.RefreshToken(ctx, signup.RefreshToken); !errors.Is(err, ErrAccountSuspended) {
		t.Errorf("refresh: %v, want ErrAccountSuspended", err)
	}
	if _, err := svc.SignInWithGoogle(ctx, GoogleIdentity{Subject: "g-held", Email: "held@example.com", EmailVerified: true, FullName: "Held"}); !errors.Is(err, ErrAccountSuspended) {
		t.Errorf("google sign-in: %v, want ErrAccountSuspended", err)
	}
}

func TestIssueUserSessionRefusesSuspendedAndMissingUsers(t *testing.T) {
	jwt := auth.NewJWTManager("test-secret")
	now := time.Now()
	if _, _, err := issueUserSession(jwt, nil, false, false); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("nil user: %v", err)
	}
	if _, _, err := issueUserSession(jwt, &model.User{ID: "u1", SuspendedAt: &now}, false, false); !errors.Is(err, ErrAccountSuspended) {
		t.Errorf("suspended user: %v", err)
	}
	operator, support := model.PlatformRoleOperator, model.PlatformRoleSupport
	access, _, err := issueUserSession(jwt, &model.User{ID: "u1", Email: "a@example.com", IsPlatformAdmin: true, PlatformRole: &operator}, false, true)
	if err != nil {
		t.Fatalf("active user: %v", err)
	}
	claims, err := jwt.ValidateToken(access)
	if err != nil || !claims.IsPlatformAdmin || !claims.MFASatisfied || claims.IsAdmin() || claims.IsImpersonation() {
		t.Fatalf("claims = %+v, %v", claims, err)
	}
	// Support staff are platform admins in the console only: their app token
	// must not pass the legacy operator gate.
	for _, user := range []*model.User{
		{ID: "u2", Email: "s@example.com", IsPlatformAdmin: true, PlatformRole: &support},
		{ID: "u3", Email: "n@example.com", IsPlatformAdmin: true},
	} {
		access, _, err := issueUserSession(jwt, user, false, true)
		if err != nil {
			t.Fatalf("issueUserSession(%s): %v", user.ID, err)
		}
		if claims, err := jwt.ValidateToken(access); err != nil || claims.IsPlatformAdmin {
			t.Fatalf("%s claims = %+v, %v; want no platform admin claim", user.ID, claims, err)
		}
	}
}

type cliTestUsers struct{ user *model.User }

func (u *cliTestUsers) GetByID(context.Context, string) (*model.User, error) { return u.user, nil }

func TestCLITokensStopForSuspendedOrSignedOutUsers(t *testing.T) {
	s, _, _, _ := setupCLIService(t)
	users := &cliTestUsers{user: &model.User{ID: "user-1"}}
	s.SetUserReader(users)
	connection, tokens := cliTestLogin(t, s)
	ctx := context.Background()

	earlier := connection.CreatedAt.Add(-time.Hour)
	users.user.SessionsRevokedAt = &earlier
	if _, err := s.Authenticate(ctx, tokens.AccessToken); err != nil {
		t.Fatalf("sign-out before the CLI login must not affect it: %v", err)
	}
	later := connection.CreatedAt.Add(2 * time.Second)
	users.user.SessionsRevokedAt = &later
	if _, err := s.Authenticate(ctx, tokens.AccessToken); !errors.Is(err, ErrCLIUnauthorized) {
		t.Fatalf("after sign out everywhere: %v, want ErrCLIUnauthorized", err)
	}
	users.user.SessionsRevokedAt = nil
	now := time.Now()
	users.user.SuspendedAt = &now
	if _, err := s.Authenticate(ctx, tokens.AccessToken); !errors.Is(err, ErrCLIUnauthorized) {
		t.Fatalf("suspended: %v, want ErrCLIUnauthorized", err)
	}
	if _, err := s.Exchange(ctx, "refresh_token", tokens.RefreshToken, cliClientID, s.resource(), "", ""); !errors.Is(err, ErrCLIUnauthorized) {
		t.Fatalf("suspended refresh: %v, want ErrCLIUnauthorized", err)
	}
}

func TestMCPConnectionStopsForSuspendedOrSignedOutUsers(t *testing.T) {
	_, userRepo := newAuthService(t)
	ctx := context.Background()
	user, err := userRepo.CreateUser(ctx, &model.User{Email: "mcp@example.com", FullName: "MCP"})
	if err != nil {
		t.Fatal(err)
	}
	s := &MCPService{userRepo: userRepo}
	connection := &model.MCPConnection{UserID: user.ID, CreatedAt: time.Now().Add(-time.Hour)}
	if err := s.connectionUserActive(ctx, connection); err != nil {
		t.Fatalf("active user: %v", err)
	}
	revokeAt := time.Now()
	if err := userRepo.WithTx(ctx, func(_ *repository.UserRepository, tx *gorm.DB) error {
		return tx.Model(&model.User{}).Where("id = ?", user.ID).Update("sessions_revoked_at", revokeAt).Error
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.connectionUserActive(ctx, connection); !errors.Is(err, ErrMCPUnauthorized) {
		t.Fatalf("connection older than sign-out: %v", err)
	}
	if err := s.connectionUserActive(ctx, &model.MCPConnection{UserID: user.ID, CreatedAt: revokeAt.Add(2 * time.Second)}); err != nil {
		t.Fatalf("connection made after sign-out: %v", err)
	}
	suspendForTest(t, userRepo, "mcp@example.com")
	if err := s.connectionUserActive(ctx, &model.MCPConnection{UserID: user.ID, CreatedAt: time.Now()}); !errors.Is(err, ErrMCPUnauthorized) {
		t.Fatalf("suspended: %v", err)
	}
}
