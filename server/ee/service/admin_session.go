//go:build ee

package service

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/helpin-ai/helpin/server/internal/auth"
	appcrypto "github.com/helpin-ai/helpin/server/internal/crypto"
	"github.com/helpin-ai/helpin/server/internal/model"
	apptotp "github.com/helpin-ai/helpin/server/internal/totp"
)

var (
	// ErrAdminInvalidCredentials covers a wrong email, password or code and a
	// caller who is not a platform admin, so sign-in reveals none of them.
	ErrAdminInvalidCredentials = errors.New("invalid email, password or authentication code")
	// ErrAdminTOTPNotEnrolled is returned only after a correct password from a
	// platform admin who has not turned on two-factor authentication.
	ErrAdminTOTPNotEnrolled = errors.New("turn on two-factor authentication in Helpin before signing in to the admin console")
	// ErrAdminSessionInvalid rejects a missing, expired or revoked admin session.
	ErrAdminSessionInvalid = errors.New("admin session is invalid or expired")
	// ErrAdminTOTPReused rejects a code that was already used.
	ErrAdminTOTPReused = errors.New("that code was already used; wait for the next one")
	// ErrAdminTOTPUnavailable means the server cannot read TOTP secrets.
	ErrAdminTOTPUnavailable = errors.New("two-factor authentication is not available on this server")
)

// adminTOTPWindow accepts the current code and one step either side.
const (
	adminTOTPWindow = 1
	totpStep        = 30 * time.Second
)

type adminUserStore interface {
	GetByEmail(ctx context.Context, email string) (*model.User, error)
	GetByID(ctx context.Context, id string) (*model.User, error)
}

// AdminSession is a freshly issued admin token pair.
type AdminSession struct {
	AccessToken  string
	RefreshToken string
	User         *model.User
	AuthTime     time.Time
	ExpiresAt    time.Time
}

// adminSessionStore records admin sign-outs and used TOTP steps.
type adminSessionStore interface {
	RevokeAdminSessions(ctx context.Context, userID string, at time.Time) error
	ClaimAdminTOTPStep(ctx context.Context, userID string, step int64) (bool, error)
}

// AdminSessionService signs platform admins in to the admin console with
// password + TOTP and checks their sessions on every request.
type AdminSessionService struct {
	users   adminUserStore
	store   adminSessionStore
	jwt     *auth.JWTManager
	totpKey []byte
	now     func() time.Time

	dummyOnce sync.Once
	dummyHash string
}

// NewAdminSessionService creates an AdminSessionService. totpKey must be the
// 32-byte key that encrypts TOTP secrets.
func NewAdminSessionService(users adminUserStore, jwt *auth.JWTManager, totpKey []byte, now func() time.Time) *AdminSessionService {
	if now == nil {
		now = time.Now
	}
	return &AdminSessionService{users: users, jwt: jwt, totpKey: append([]byte(nil), totpKey...), now: now}
}

// SetStore enables sign-out revocation and TOTP replay protection. The
// console must not run without it.
func (s *AdminSessionService) SetStore(store adminSessionStore) { s.store = store }

// SignOut revokes every admin session of the user a signed admin token
// belongs to. The user's account state doesn't matter: revoking is always
// safe. With no valid admin token there is nothing to revoke. A failed
// revocation is an error, so the console can say so and let the operator
// retry instead of leaving a copied refresh token usable.
func (s *AdminSessionService) SignOut(ctx context.Context, accessToken, refreshToken string) error {
	userID := ""
	for _, candidate := range []struct{ token, use string }{{accessToken, auth.TokenUseAccess}, {refreshToken, auth.TokenUseRefresh}} {
		if strings.TrimSpace(candidate.token) == "" {
			continue
		}
		if claims, err := s.jwt.ValidateToken(candidate.token); err == nil && claims.IsAdmin() && claims.TokenUse == candidate.use {
			userID = claims.UserID
			break
		}
	}
	if userID == "" {
		return nil
	}
	if s.store == nil {
		return errors.New("admin sign-out: no session store to revoke against")
	}
	return s.store.RevokeAdminSessions(ctx, userID, s.now().UTC())
}

// SignIn checks email, password and a TOTP code and issues an admin session.
// Recovery codes are not accepted here.
func (s *AdminSessionService) SignIn(ctx context.Context, email, password, code string) (*AdminSession, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || password == "" || strings.TrimSpace(code) == "" {
		return nil, ErrAdminInvalidCredentials
	}
	user, err := s.users.GetByEmail(ctx, email)
	if err != nil {
		return nil, fmt.Errorf("find admin user: %w", err)
	}
	if user == nil {
		// Spend the same bcrypt time as a real check so timing does not
		// reveal which addresses have accounts.
		_ = auth.CheckPassword(password, s.dummyPasswordHash())
		return nil, ErrAdminInvalidCredentials
	}
	if err := auth.CheckPassword(password, user.PasswordHash); err != nil || !user.IsPlatformAdmin || user.SuspendedAt != nil || user.EmailVerifiedAt == nil {
		slog.InfoContext(ctx, "admin sign-in rejected", "user_id", user.ID, "platform_admin", user.IsPlatformAdmin)
		return nil, ErrAdminInvalidCredentials
	}
	if !user.TOTPVerified || user.TOTPSecretEncrypted == nil || strings.TrimSpace(*user.TOTPSecretEncrypted) == "" {
		return nil, ErrAdminTOTPNotEnrolled
	}
	if err := s.checkTOTP(ctx, user, code); err != nil {
		slog.InfoContext(ctx, "admin sign-in rejected: bad code", "user_id", user.ID)
		return nil, err
	}
	now := s.now()
	session, err := s.issue(user, now, now.Add(auth.AdminSessionTTL))
	if err != nil {
		return nil, err
	}
	slog.InfoContext(ctx, "admin signed in", "user_id", user.ID)
	return session, nil
}

// Refresh rotates an admin session. The session keeps its original expiry
// and step-up time, so refreshing never extends it.
func (s *AdminSessionService) Refresh(ctx context.Context, refreshToken string) (*AdminSession, error) {
	claims, user, err := s.verify(ctx, refreshToken, auth.TokenUseRefresh)
	if err != nil {
		return nil, err
	}
	return s.issue(user, claims.AuthTime.Time, claims.ExpiresAt.Time)
}

// StepUp re-checks a TOTP code for the signed-in admin and issues tokens with
// a fresh step-up time and the same session expiry.
func (s *AdminSessionService) StepUp(ctx context.Context, claims *auth.Claims, code string) (*AdminSession, error) {
	if claims == nil || claims.SessionExpiresAt == nil {
		return nil, ErrAdminSessionInvalid
	}
	user, err := s.users.GetByID(ctx, claims.UserID)
	if err != nil {
		return nil, fmt.Errorf("load admin user: %w", err)
	}
	if err := s.checkUser(user, claims); err != nil {
		return nil, err
	}
	if err := s.checkTOTP(ctx, user, code); err != nil {
		return nil, err
	}
	return s.issue(user, s.now(), claims.SessionExpiresAt.Time)
}

// Authenticate validates an admin access token and re-reads the account, so a
// removed admin flag, a turned-off 2FA or a revocation takes effect at once.
func (s *AdminSessionService) Authenticate(ctx context.Context, accessToken string) (*auth.Claims, *model.User, error) {
	return s.verify(ctx, accessToken, auth.TokenUseAccess)
}

func (s *AdminSessionService) verify(ctx context.Context, token, tokenUse string) (*auth.Claims, *model.User, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, nil, ErrAdminSessionInvalid
	}
	claims, err := s.jwt.ValidateToken(token)
	if err != nil || !claims.IsAdmin() || claims.TokenUse != tokenUse || claims.AuthTime == nil ||
		claims.ExpiresAt == nil || claims.SessionExpiresAt == nil {
		return nil, nil, ErrAdminSessionInvalid
	}
	user, err := s.users.GetByID(ctx, claims.UserID)
	if err != nil {
		return nil, nil, fmt.Errorf("load admin user: %w", err)
	}
	if err := s.checkUser(user, claims); err != nil {
		return nil, nil, err
	}
	return claims, user, nil
}

func (s *AdminSessionService) checkUser(user *model.User, claims *auth.Claims) error {
	if user == nil || !user.IsPlatformAdmin || !user.TOTPVerified || user.SuspendedAt != nil || user.EmailVerifiedAt == nil {
		return ErrAdminSessionInvalid
	}
	if claims.AdminVersions != nil {
		if *claims.AdminVersions != adminVersions(user) {
			return ErrAdminSessionInvalid
		}
		return nil
	}
	if claims.RevokedBy(user.SessionsRevokedAt) || claims.RevokedBy(user.AdminSessionsRevokedAt) {
		return ErrAdminSessionInvalid
	}
	return nil
}

// checkTOTP accepts a code for the current time step or one either side, and
// each step only once, so a captured code can't be replayed.
func (s *AdminSessionService) checkTOTP(ctx context.Context, user *model.User, code string) error {
	if len(s.totpKey) != 32 {
		return ErrAdminTOTPUnavailable
	}
	if user.TOTPSecretEncrypted == nil {
		return ErrAdminInvalidCredentials
	}
	secret, err := appcrypto.DecryptString(*user.TOTPSecretEncrypted, s.totpKey)
	if err != nil {
		return fmt.Errorf("decrypt totp secret: %w", err)
	}
	code = strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(code))
	now := s.now()
	matched := int64(-1)
	for offset := -adminTOTPWindow; offset <= adminTOTPWindow; offset++ {
		at := now.Add(time.Duration(offset) * totpStep)
		expected, err := apptotp.GenerateCode(secret, at)
		if err != nil {
			return fmt.Errorf("generate totp code: %w", err)
		}
		if subtle.ConstantTimeCompare([]byte(expected), []byte(code)) == 1 {
			matched = at.Unix() / int64(totpStep.Seconds())
		}
	}
	if matched < 0 {
		return ErrAdminInvalidCredentials
	}
	if s.store == nil {
		return nil
	}
	fresh, err := s.store.ClaimAdminTOTPStep(ctx, user.ID, matched)
	if err != nil {
		return err
	}
	if !fresh {
		return ErrAdminTOTPReused
	}
	return nil
}

func adminVersions(user *model.User) auth.AdminSessionVersions {
	versions := auth.AdminSessionVersions{Account: user.SessionVersion()}
	if user.AdminSessionsRevokedAt != nil {
		versions.Console = user.AdminSessionsRevokedAt.UnixMicro()
	}
	return versions
}

func (s *AdminSessionService) issue(user *model.User, authTime, expiresAt time.Time) (*AdminSession, error) {
	access, refresh, err := s.jwt.GenerateAdminTokenPair(user.ID, user.Email, authTime, expiresAt, adminVersions(user))
	if err != nil {
		if !expiresAt.After(s.now()) {
			return nil, ErrAdminSessionInvalid
		}
		return nil, fmt.Errorf("issue admin session: %w", err)
	}
	return &AdminSession{AccessToken: access, RefreshToken: refresh, User: user, AuthTime: authTime, ExpiresAt: expiresAt}, nil
}

func (s *AdminSessionService) dummyPasswordHash() string {
	s.dummyOnce.Do(func() {
		s.dummyHash, _ = auth.HashPassword("helpin-admin-timing-equalizer")
	})
	return s.dummyHash
}
