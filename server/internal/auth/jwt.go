package auth

import (
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	TokenUseAccess  = "access"
	TokenUseRefresh = "refresh"

	AccessTokenTTL            = 15 * time.Minute
	RefreshTokenTTL           = 7 * 24 * time.Hour
	RememberMeRefreshTokenTTL = 30 * 24 * time.Hour

	// AdminAudience marks tokens issued by the admin console sign-in. They are
	// accepted only by the admin API, and app routes reject them.
	AdminAudience = "helpin-admin"
	// AdminSessionTTL is the absolute lifetime of an admin session; refreshing
	// never extends it.
	AdminSessionTTL = 8 * time.Hour

	// ImpersonationAudience marks read-only "view as user" tokens. Auth
	// middleware allows them only safe (GET/HEAD) requests.
	ImpersonationAudience = "helpin-impersonation"
	// ImpersonationTokenTTL bounds one token; the session renews it while it
	// is still active, so ending a session takes effect within this time.
	ImpersonationTokenTTL = 5 * time.Minute

	// AdminAccessCookieName and AdminRefreshCookieName hold admin tokens on the
	// admin host only. On HTTPS they carry the __Host- prefix, which browsers
	// only accept host-only, Secure and on Path=/, so no sibling subdomain can
	// set or shadow them.
	AdminAccessCookieName   = "helpin_admin_access"
	AdminRefreshCookieName  = "helpin_admin_refresh"
	AdminSecureCookiePrefix = "__Host-"
)

// AdminSessionVersions binds a console session to both revocation cutoffs.
type AdminSessionVersions struct {
	Account int64 `json:"account"`
	Console int64 `json:"console"`
}

// Claims represents the JWT claims embedded in each token.
type Claims struct {
	AdminVersions   *AdminSessionVersions `json:"admin_versions,omitempty"`
	SessionVersion  *int64                `json:"sv,omitempty"`
	UserID          string                `json:"user_id"`
	Email           string                `json:"email"`
	TokenUse        string                `json:"tu"`
	RememberMe      bool                  `json:"remember_me,omitempty"`
	MFASatisfied    bool                  `json:"mfa,omitempty"`
	IsPlatformAdmin bool                  `json:"pa,omitempty"`
	// AuthTime records the last sign-in or step-up. Refresh preserves this timestamp.
	AuthTime *jwt.NumericDate `json:"auth_time,omitempty"`
	// SessionExpiresAt is the admin session's absolute end; admin tokens only.
	SessionExpiresAt *jwt.NumericDate `json:"sexp,omitempty"`
	// ImpersonationID and ImpersonatorID identify a "view as user" session and
	// the operator behind it; impersonation tokens only.
	ImpersonationID string `json:"imp,omitempty"`
	ImpersonatorID  string `json:"act,omitempty"`
	jwt.RegisteredClaims
}

// IsAdmin reports whether the token belongs to an admin console session.
func (c *Claims) IsAdmin() bool {
	if c == nil {
		return false
	}
	for _, aud := range c.Audience {
		if aud == AdminAudience {
			return true
		}
	}
	return false
}

// IsImpersonation reports whether the token belongs to a read-only "view as
// user" session: exactly the impersonation audience plus its session and
// operator.
func (c *Claims) IsImpersonation() bool {
	return c != nil && len(c.Audience) == 1 && c.Audience[0] == ImpersonationAudience &&
		c.ImpersonationID != "" && c.ImpersonatorID != ""
}

// IsAppToken reports whether the token is a normal app session token: no
// audience and no impersonation fields. App routes accept only these and
// impersonation tokens, so a future token type can't pass as an app session.
func (c *Claims) IsAppToken() bool {
	return c != nil && len(c.Audience) == 0 && c.ImpersonationID == "" && c.ImpersonatorID == ""
}

// RevokedBy compares the signed account version with the revocation cutoff.
// Legacy tokens use whole-second issue times, including the cutoff second.
func (c *Claims) RevokedBy(t *time.Time) bool {
	if c == nil || t == nil {
		return false
	}
	if c.SessionVersion != nil {
		return *c.SessionVersion < t.UnixMicro()
	}
	if c.IssuedAt == nil {
		return true
	}
	return !c.IssuedAt.Time.After(t.Truncate(time.Second))
}

// TwoFAClaims represents the claims embedded in a short-lived 2FA challenge token.
type TwoFAClaims struct {
	SessionVersion int64  `json:"sv"`
	UserID         string `json:"user_id"`
	Email          string `json:"email"`
	RememberMe     bool   `json:"remember_me"`
	Purpose        string `json:"purpose"`
	jwt.RegisteredClaims
}

// JWTManager handles token generation and validation.
type JWTManager struct {
	secret []byte
}

type tokenPairOptions struct {
	authTime        *jwt.NumericDate
	sessionVersion  *int64
	mfaSatisfied    bool
	isPlatformAdmin bool
}

type TokenPairOption func(*tokenPairOptions)

// WithOriginalAuthTime preserves the sign-in timestamp even on legacy tokens without one.
func WithOriginalAuthTime(t *jwt.NumericDate) TokenPairOption {
	return func(opts *tokenPairOptions) { opts.authTime = t }
}

func WithSessionVersion(version int64) TokenPairOption {
	return func(opts *tokenPairOptions) { opts.sessionVersion = &version }
}

func WithMFASatisfied(mfaSatisfied bool) TokenPairOption {
	return func(opts *tokenPairOptions) {
		opts.mfaSatisfied = mfaSatisfied
	}
}

func WithPlatformAdmin(isPlatformAdmin bool) TokenPairOption {
	return func(opts *tokenPairOptions) {
		opts.isPlatformAdmin = isPlatformAdmin
	}
}

// NewJWTManager creates a new JWTManager with the given secret.
func NewJWTManager(secret string) *JWTManager {
	return &JWTManager{secret: []byte(secret)}
}

// GenerateTokenPair creates a new access token and refresh token.
// When rememberMe is true, the refresh token lasts 30 days; otherwise 7 days.
func (m *JWTManager) GenerateTokenPair(userID, email string, rememberMe bool, options ...TokenPairOption) (accessToken, refreshToken string, err error) {
	now := time.Now()
	opts := tokenPairOptions{authTime: jwt.NewNumericDate(now)}
	for _, option := range options {
		if option != nil {
			option(&opts)
		}
	}

	// Access token: 15 minutes
	accessClaims := Claims{
		UserID:          userID,
		Email:           email,
		TokenUse:        TokenUseAccess,
		RememberMe:      rememberMe,
		MFASatisfied:    opts.mfaSatisfied,
		AuthTime:        opts.authTime,
		IsPlatformAdmin: opts.isPlatformAdmin,
		SessionVersion:  opts.sessionVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(now.Add(AccessTokenTTL)),
			IssuedAt:  jwt.NewNumericDate(now),
			Subject:   userID,
		},
	}
	accessTkn := jwt.NewWithClaims(jwt.SigningMethodHS256, accessClaims)
	accessToken, err = accessTkn.SignedString(m.secret)
	if err != nil {
		return "", "", fmt.Errorf("sign access token: %w", err)
	}

	// Refresh token: 30 days if remember me, 7 days otherwise.
	refreshDuration := RefreshTokenTTL
	if rememberMe {
		refreshDuration = RememberMeRefreshTokenTTL
	}
	refreshClaims := Claims{
		UserID:          userID,
		Email:           email,
		TokenUse:        TokenUseRefresh,
		RememberMe:      rememberMe,
		MFASatisfied:    opts.mfaSatisfied,
		AuthTime:        opts.authTime,
		IsPlatformAdmin: opts.isPlatformAdmin,
		SessionVersion:  opts.sessionVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(now.Add(refreshDuration)),
			IssuedAt:  jwt.NewNumericDate(now),
			Subject:   userID,
		},
	}
	refreshTkn := jwt.NewWithClaims(jwt.SigningMethodHS256, refreshClaims)
	refreshToken, err = refreshTkn.SignedString(m.secret)
	if err != nil {
		return "", "", fmt.Errorf("sign refresh token: %w", err)
	}

	return accessToken, refreshToken, nil
}

// GenerateAdminTokenPair issues an admin console session: a short access token
// and a refresh token that both expire no later than sessionExpiresAt.
// authTime records the last TOTP proof for step-up checks.
func (m *JWTManager) GenerateAdminTokenPair(userID, email string, authTime, sessionExpiresAt time.Time, versions ...AdminSessionVersions) (accessToken, refreshToken string, err error) {
	now := time.Now()
	var version *AdminSessionVersions
	if len(versions) > 0 {
		version = &versions[0]
	}
	if !sessionExpiresAt.After(now) {
		return "", "", fmt.Errorf("admin session has expired")
	}
	accessExpiresAt := now.Add(AccessTokenTTL)
	if accessExpiresAt.After(sessionExpiresAt) {
		accessExpiresAt = sessionExpiresAt
	}
	sign := func(tokenUse string, expiresAt time.Time) (string, error) {
		claims := Claims{
			AdminVersions:    version,
			UserID:           userID,
			Email:            email,
			TokenUse:         tokenUse,
			MFASatisfied:     true,
			IsPlatformAdmin:  true,
			AuthTime:         jwt.NewNumericDate(authTime),
			SessionExpiresAt: jwt.NewNumericDate(sessionExpiresAt),
			RegisteredClaims: jwt.RegisteredClaims{
				Audience:  jwt.ClaimStrings{AdminAudience},
				ExpiresAt: jwt.NewNumericDate(expiresAt),
				IssuedAt:  jwt.NewNumericDate(now),
				Subject:   userID,
			},
		}
		return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(m.secret)
	}
	if accessToken, err = sign(TokenUseAccess, accessExpiresAt); err != nil {
		return "", "", fmt.Errorf("sign admin access token: %w", err)
	}
	if refreshToken, err = sign(TokenUseRefresh, sessionExpiresAt); err != nil {
		return "", "", fmt.Errorf("sign admin refresh token: %w", err)
	}
	return accessToken, refreshToken, nil
}

// GenerateImpersonationToken issues a read-only access token for targetID in
// impersonation session sessionID, started by operator actorID. It lives at
// most ImpersonationTokenTTL and never past sessionExpiresAt. There is no
// refresh token: the session renews it.
func (m *JWTManager) GenerateImpersonationToken(targetID, targetEmail, sessionID, actorID string, sessionExpiresAt time.Time) (string, time.Time, error) {
	now := time.Now()
	if sessionID == "" || actorID == "" || targetID == "" {
		return "", time.Time{}, fmt.Errorf("impersonation token needs a session, operator and user")
	}
	if !sessionExpiresAt.After(now) {
		return "", time.Time{}, fmt.Errorf("impersonation session has expired")
	}
	expiresAt := now.Add(ImpersonationTokenTTL)
	if expiresAt.After(sessionExpiresAt) {
		expiresAt = sessionExpiresAt
	}
	claims := Claims{
		UserID:          targetID,
		Email:           targetEmail,
		TokenUse:        TokenUseAccess,
		ImpersonationID: sessionID,
		ImpersonatorID:  actorID,
		// The operator proved TOTP to start the session, so workspaces that
		// require 2FA can still be viewed. Writes are refused regardless.
		MFASatisfied: true,
		RegisteredClaims: jwt.RegisteredClaims{
			Audience:  jwt.ClaimStrings{ImpersonationAudience},
			ExpiresAt: jwt.NewNumericDate(expiresAt),
			IssuedAt:  jwt.NewNumericDate(now),
			Subject:   targetID,
		},
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(m.secret)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("sign impersonation token: %w", err)
	}
	return signed, expiresAt, nil
}

// ValidateToken parses and validates a JWT string, returning the claims if valid.
func (m *JWTManager) ValidateToken(tokenString string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(token *jwt.Token) (interface{}, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return m.secret, nil
	}, jwt.WithExpirationRequired())
	if err != nil {
		return nil, fmt.Errorf("invalid token: %w", err)
	}

	claims, ok := token.Claims.(*Claims)
	if !ok || !token.Valid {
		return nil, fmt.Errorf("invalid token claims")
	}

	return claims, nil
}

// Generate2FAToken creates a short-lived token that can only be exchanged for a full auth session.
func (m *JWTManager) Generate2FAToken(userID, email string, rememberMe bool, version int64) (string, error) {
	now := time.Now()
	claims := TwoFAClaims{
		SessionVersion: version,
		UserID:         userID,
		Email:          email,
		RememberMe:     rememberMe,
		Purpose:        "signin_2fa",
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(now.Add(5 * time.Minute)),
			IssuedAt:  jwt.NewNumericDate(now),
			Subject:   "2fa:" + userID,
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(m.secret)
	if err != nil {
		return "", fmt.Errorf("sign 2fa token: %w", err)
	}
	return signed, nil
}

// Validate2FAToken validates a short-lived 2FA challenge token.
func (m *JWTManager) Validate2FAToken(tokenString string) (*TwoFAClaims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &TwoFAClaims{}, func(token *jwt.Token) (interface{}, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return m.secret, nil
	}, jwt.WithExpirationRequired())
	if err != nil {
		return nil, fmt.Errorf("invalid 2fa token: %w", err)
	}

	claims, ok := token.Claims.(*TwoFAClaims)
	if !ok || !token.Valid {
		return nil, fmt.Errorf("invalid 2fa token claims")
	}
	if claims.Purpose != "signin_2fa" {
		return nil, fmt.Errorf("invalid 2fa token purpose")
	}

	return claims, nil
}

// PreviewClaims contains claims for a document preview token.
type PreviewClaims struct {
	DocID       string `json:"doc_id"`
	WorkspaceID string `json:"workspace_id"`
	jwt.RegisteredClaims
}

// GeneratePreviewToken creates a short-lived JWT (15 min) for document preview.
func (m *JWTManager) GeneratePreviewToken(docID, workspaceID string) (string, error) {
	claims := PreviewClaims{
		DocID:       docID,
		WorkspaceID: workspaceID,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(15 * time.Minute)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Subject:   "preview:" + docID,
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(m.secret)
}

// ValidatePreviewToken validates a preview JWT and returns its claims.
func (m *JWTManager) ValidatePreviewToken(tokenString string) (*PreviewClaims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &PreviewClaims{}, func(token *jwt.Token) (interface{}, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return m.secret, nil
	}, jwt.WithExpirationRequired())
	if err != nil {
		return nil, fmt.Errorf("invalid preview token: %w", err)
	}
	claims, ok := token.Claims.(*PreviewClaims)
	if !ok || !token.Valid {
		return nil, fmt.Errorf("invalid preview token claims")
	}
	return claims, nil
}
