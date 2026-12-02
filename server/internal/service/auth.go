package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/helpin-ai/helpin/server/internal/auth"
	appcrypto "github.com/helpin-ai/helpin/server/internal/crypto"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/storage"
	apptotp "github.com/helpin-ai/helpin/server/internal/totp"
	"gorm.io/gorm"
)

var (
	ErrBadRequest          = errors.New("bad request")
	ErrInvalidCredentials  = errors.New("invalid credentials")
	ErrInvalidOAuthHandoff = errors.New("oauth handoff is invalid, expired, or already used")
	ErrTwoFAUnavailable    = errors.New("two-factor authentication is not available")
	ErrDemoDisabled        = errors.New("demo login is not enabled")
	// ErrEmailVerificationPending blocks sign-in for a domain-restricted
	// signup until its email is verified.
	ErrEmailVerificationPending = errors.New("Verify your email address to finish signing up. Check your inbox for the link.")
)

// signupGate applies the server's signup policy to self-signup (Community).
type signupGate interface {
	CheckSignup(ctx context.Context, candidate SignupCandidate) error
	CreateAccount(ctx context.Context, candidate SignupCandidate, create func(tx *gorm.DB, admission SignupAdmission) (*model.User, error)) (*model.User, SignupAdmission, error)
	GrantEnvAdminOnVerification(ctx context.Context, user *model.User)
}

const (
	passwordResetTTL      = time.Hour
	emailVerificationTTL  = 24 * time.Hour
	oauthMobileHandoffTTL = 5 * time.Minute
	twoFAIssuer           = "Helpin"
	recoveryCodeCount     = 10
	totpWindow            = 1
	legacyRefreshFloor    = 30 * time.Minute
)

type authEmailSender interface {
	SendPasswordResetEmail(to, fullName, resetURL string) error
	SendVerificationEmail(to, fullName, verificationURL string) error
}

// GoogleIdentity is the normalized user profile returned by Google OAuth.
type GoogleIdentity struct {
	Subject       string
	Email         string
	EmailVerified bool
	FullName      string
}

// AuthService handles authentication business logic.
type AuthService struct {
	requireEmailVerification bool
	userRepo                 *repository.UserRepository
	passwordResetRepo        *repository.PasswordResetTokenRepository
	emailVerificationRepo    *repository.EmailVerificationTokenRepository
	oauthMobileHandoffRepo   *repository.OAuthMobileHandoffRepository
	organizationRepo         *repository.OrganizationRepository
	workspaceRepo            *repository.WorkspaceRepository
	jwtManager               *auth.JWTManager
	s3Client                 *storage.S3Client
	emailClient              authEmailSender
	customerIOIdentity       *CustomerIOIdentityService
	productAnalytics         *ProductAnalyticsService
	appBaseURL               string
	encryptionKey            []byte
	logger                   *slog.Logger
	demo                     DemoConfig
	demoHTTPClient           *http.Client
	signupGate               signupGate
}

// NewAuthService creates a new AuthService.
func NewAuthService(
	userRepo *repository.UserRepository,
	passwordResetRepo *repository.PasswordResetTokenRepository,
	organizationRepo *repository.OrganizationRepository,
	workspaceRepo *repository.WorkspaceRepository,
	emailVerificationRepo *repository.EmailVerificationTokenRepository,
	jwtManager *auth.JWTManager,
	s3Client *storage.S3Client,
	emailClient authEmailSender,
	appBaseURL string,
	encryptionKey []byte,
) *AuthService {
	return &AuthService{
		requireEmailVerification: true,
		userRepo:                 userRepo,
		passwordResetRepo:        passwordResetRepo,
		emailVerificationRepo:    emailVerificationRepo,
		organizationRepo:         organizationRepo,
		workspaceRepo:            workspaceRepo,
		jwtManager:               jwtManager,
		s3Client:                 s3Client,
		emailClient:              emailClient,
		appBaseURL:               strings.TrimRight(strings.TrimSpace(appBaseURL), "/"),
		encryptionKey:            append([]byte(nil), encryptionKey...),
		logger:                   slog.Default().With("service", "auth"),
	}
}

// SetEmailVerificationRequired applies trusted edition/operator policy without
// claiming that an unverified address has been verified.
func (s *AuthService) SetEmailVerificationRequired(required bool) {
	s.requireEmailVerification = required
}
func (s *AuthService) EmailVerificationRequired() bool { return s.requireEmailVerification }
func (s *AuthService) AppEmailConfigured() bool        { return appEmailReady(s.emailClient) }

// SetSignupGate applies a server signup policy to self-signup. Without one
// (Enterprise), anyone may sign up and no account becomes a server admin.
func (s *AuthService) SetSignupGate(gate *InstanceService) {
	if gate == nil {
		s.signupGate = nil
		return
	}
	s.signupGate = gate
}

func (s *AuthService) SetCustomerIOIdentityService(identity *CustomerIOIdentityService) {
	s.customerIOIdentity = identity
}

func (s *AuthService) SetProductAnalyticsService(analytics *ProductAnalyticsService) {
	s.productAnalytics = analytics
}

func (s *AuthService) SetOAuthMobileHandoffRepository(repo *repository.OAuthMobileHandoffRepository) {
	s.oauthMobileHandoffRepo = repo
}

// Signup creates a new user account and returns auth tokens.
func (s *AuthService) Signup(ctx context.Context, req model.SignupRequest) (*model.AuthResponse, error) {
	req.Email = normalizeAuthEmail(req.Email)
	req.FullName = strings.TrimSpace(req.FullName)
	if req.Email == "" || req.Password == "" || req.FullName == "" {
		return nil, fmt.Errorf("email, password, and full_name are required")
	}
	if isDisposableEmailDomain(req.Email) {
		return nil, fmt.Errorf("temporary email addresses are not allowed")
	}
	candidate := SignupCandidate{Email: req.Email}
	if s.signupGate != nil {
		// Reject by policy before revealing whether the address has an account.
		if err := s.signupGate.CheckSignup(ctx, candidate); err != nil {
			return nil, err
		}
	}

	existing, err := s.userRepo.GetByEmail(ctx, req.Email)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to check existing user", "email", req.Email, "error", err)
		return nil, fmt.Errorf("check existing user: %w", err)
	}
	if existing != nil {
		s.logger.InfoContext(ctx, "signup attempted with existing email", "email", req.Email)
		return nil, fmt.Errorf("email already in use")
	}

	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to hash password during signup", "email", req.Email, "error", err)
		return nil, fmt.Errorf("hash password: %w", err)
	}

	user, admission, err := s.createSignupUser(ctx, candidate, &model.User{Email: req.Email, PasswordHash: hash, FullName: req.FullName})
	if err != nil {
		if isSignupPolicyError(err) {
			return nil, err
		}
		s.logger.ErrorContext(ctx, "failed to create user", "email", req.Email, "error", err)
		return nil, fmt.Errorf("create user: %w", err)
	}

	s.logger.InfoContext(ctx, "user signed up", "user_id", user.ID, "email", user.Email)

	if err := s.sendEmailVerification(ctx, user); err != nil {
		s.logger.ErrorContext(ctx, "failed to prepare verification email after signup", "user_id", user.ID, "email", user.Email, "error", err)
	}
	if admission.VerificationRequired {
		// No session until the address is verified; the organization is
		// created now so the first sign-in lands in a working account.
		s.autoCreateOrganization(ctx, user)
		return &model.AuthResponse{User: toUserProfile(user), VerificationRequired: true}, nil
	}

	accessToken, refreshToken, err := s.generateTokenPairForUser(user, false, false)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to generate tokens after signup", "user_id", user.ID, "error", err)
		return nil, fmt.Errorf("generate tokens: %w", err)
	}

	// Auto-create a default organization for the new user.
	s.autoCreateOrganization(ctx, user)
	if s.customerIOIdentity != nil {
		s.customerIOIdentity.SyncUser(ctx, user)
		s.customerIOIdentity.TrackUserSignedUp(ctx, user, "password")
	}
	if s.productAnalytics != nil {
		s.productAnalytics.Track(ctx, ProductAnalyticsEvent{
			SemanticKey: "user:" + user.ID + ":identify", UserID: user.ID, AnonymousID: req.AnonymousID,
			Name: "user_identify", Source: "signup", OccurredAt: user.CreatedAt,
			Attributes: map[string]any{"signup_method": "password"},
		})
		s.productAnalytics.Track(ctx, ProductAnalyticsEvent{
			SemanticKey: "user:" + user.ID + ":signup_completed", UserID: user.ID,
			Name: "signup_completed", Source: "signup", OccurredAt: user.CreatedAt,
			Attributes: map[string]any{"signup_method": "password"},
		})
	}

	return &model.AuthResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		User:         toUserProfile(user),
	}, nil
}

// createSignupUser inserts a self-signup account, through the signup gate
// when one is configured.
func (s *AuthService) createSignupUser(ctx context.Context, candidate SignupCandidate, user *model.User) (*model.User, SignupAdmission, error) {
	if s.signupGate == nil {
		created, err := s.userRepo.CreateUser(ctx, user)
		return created, SignupAdmission{}, err
	}
	return s.signupGate.CreateAccount(ctx, candidate, func(tx *gorm.DB, admission SignupAdmission) (*model.User, error) {
		user.SignupVerificationPending = admission.VerificationRequired
		return repository.NewUserRepository(tx).CreateUser(ctx, user)
	})
}

func isSignupPolicyError(err error) bool {
	return errors.Is(err, ErrSignupInviteOnly) || errors.Is(err, ErrSignupDomainNotAllowed) || errors.Is(err, ErrSignupVerificationUnavailable)
}

// SignInWithGoogle creates or signs in a user from a verified Google OAuth identity.
func (s *AuthService) SignInWithGoogle(ctx context.Context, identity GoogleIdentity) (*model.AuthResponse, error) {
	email := normalizeAuthEmail(identity.Email)
	subject := strings.TrimSpace(identity.Subject)
	fullName := strings.TrimSpace(identity.FullName)
	if email == "" || subject == "" {
		return nil, fmt.Errorf("google account did not return a usable email")
	}
	if !identity.EmailVerified {
		return nil, fmt.Errorf("google account email is not verified")
	}
	if isDisposableEmailDomain(email) {
		return nil, fmt.Errorf("temporary email addresses are not allowed")
	}
	if fullName == "" {
		fullName = email
	}

	now := time.Now().UTC()
	user, err := s.userRepo.GetByEmail(ctx, email)
	if err != nil {
		return nil, fmt.Errorf("get user by email: %w", err)
	}
	if user == nil {
		passwordHash, err := auth.HashPassword(randomOAuthPassword())
		if err != nil {
			return nil, fmt.Errorf("hash oauth password placeholder: %w", err)
		}
		user, _, err = s.createSignupUser(ctx, SignupCandidate{Email: email, EmailVerified: true}, &model.User{
			Email:           email,
			PasswordHash:    passwordHash,
			FullName:        fullName,
			GoogleSubject:   &subject,
			EmailVerifiedAt: &now,
		})
		if err != nil {
			if isSignupPolicyError(err) {
				return nil, err
			}
			return nil, fmt.Errorf("create google user: %w", err)
		}
		s.autoCreateOrganization(ctx, user)
		if s.customerIOIdentity != nil {
			s.customerIOIdentity.SyncUser(ctx, user)
			s.customerIOIdentity.TrackUserSignedUp(ctx, user, "google")
		}
	} else {
		err = s.userRepo.WithTx(ctx, func(repo *repository.UserRepository, _ *gorm.DB) error {
			current, err := repo.GetByIDForUpdate(ctx, user.ID)
			if err != nil {
				return err
			}
			if err := checkUserActive(current); err != nil {
				return err
			}
			if !strings.EqualFold(current.Email, email) {
				return ErrInvalidCredentials
			}
			if current.EmailVerifiedAt == nil {
				return ErrEmailVerificationPending
			}
			if current.GoogleSubject != nil && *current.GoogleSubject != "" {
				if *current.GoogleSubject != subject {
					return ErrInvalidCredentials
				}
				user = current
				return nil
			}
			user, err = repo.LinkGoogleSubject(ctx, current.ID, subject)
			return err
		})
		if err != nil {
			return nil, err
		}
		if s.customerIOIdentity != nil {
			s.customerIOIdentity.SyncUser(ctx, user)
		}
	}

	accessToken, refreshToken, err := s.generateTokenPairForUser(user, true, false)
	if err != nil {
		return nil, fmt.Errorf("generate tokens: %w", err)
	}
	s.logger.InfoContext(ctx, "user signed in with google", "user_id", user.ID, "email", user.Email)
	return &model.AuthResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		User:         toUserProfile(user),
	}, nil
}

// CreateOAuthMobileHandoff creates a short-lived, single-use code for moving
// an authenticated OAuth result from the system browser into the native app.
// Only the raw code leaves the service; the database stores its SHA-256 hash.
func (s *AuthService) CreateOAuthMobileHandoff(ctx context.Context, accessToken string) (string, error) {
	if s.oauthMobileHandoffRepo == nil {
		return "", fmt.Errorf("oauth mobile handoff is not configured")
	}
	claims, err := s.jwtManager.ValidateToken(accessToken)
	if err != nil || !claims.IsAppToken() || claims.TokenUse != auth.TokenUseAccess {
		return "", ErrInvalidOAuthHandoff
	}

	rawCode, codeHash, err := generateOAuthMobileHandoffCode()
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	if err := s.userRepo.WithTx(ctx, func(repo *repository.UserRepository, tx *gorm.DB) error {
		user, err := repo.GetByIDForUpdate(ctx, claims.UserID)
		if err != nil {
			return err
		}
		if user == nil || user.SuspendedAt != nil || claims.RevokedBy(user.SessionsRevokedAt) {
			return ErrInvalidOAuthHandoff
		}
		return repository.NewOAuthMobileHandoffRepository(tx).Create(ctx, &model.OAuthMobileHandoff{
			UserID: user.ID, MFASatisfied: claims.MFASatisfied, CodeHash: codeHash, CreatedAt: now, ExpiresAt: now.Add(oauthMobileHandoffTTL),
		})
	}); err != nil {
		return "", err
	}
	if err := s.oauthMobileHandoffRepo.DeleteExpired(ctx, now); err != nil {
		s.logger.WarnContext(ctx, "failed to prune expired oauth mobile handoffs", "error", err)
	}
	return rawCode, nil
}

// ExchangeOAuthMobileHandoff consumes a native OAuth handoff and issues a
// regular session with the assurance established by the original sign-in.
func (s *AuthService) ExchangeOAuthMobileHandoff(ctx context.Context, rawCode string) (*model.AuthResponse, error) {
	if s.oauthMobileHandoffRepo == nil {
		return nil, fmt.Errorf("oauth mobile handoff is not configured")
	}
	rawCode = strings.TrimSpace(rawCode)
	if rawCode == "" {
		return nil, ErrInvalidOAuthHandoff
	}

	handoff, err := s.oauthMobileHandoffRepo.Consume(ctx, hashOAuthMobileHandoffCode(rawCode), time.Now().UTC())
	if err != nil {
		return nil, err
	}
	if handoff == nil {
		return nil, ErrInvalidOAuthHandoff
	}

	user, err := s.userRepo.GetByID(ctx, handoff.UserID)
	if err != nil {
		return nil, err
	}
	if user == nil || (user.SessionsRevokedAt != nil && !handoff.CreatedAt.After(*user.SessionsRevokedAt)) {
		return nil, ErrInvalidOAuthHandoff
	}

	accessToken, refreshToken, err := s.generateTokenPairForUser(user, true, handoff.MFASatisfied)
	if err != nil {
		return nil, fmt.Errorf("generate oauth mobile session: %w", err)
	}
	s.logger.InfoContext(ctx, "oauth mobile handoff exchanged", "user_id", user.ID)
	return &model.AuthResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		User:         toUserProfile(user),
	}, nil
}

// autoCreateOrganization creates a default organization for a newly registered user.
func (s *AuthService) autoCreateOrganization(ctx context.Context, user *model.User) {
	if s.organizationRepo == nil {
		return
	}
	firstName := strings.SplitN(strings.TrimSpace(user.FullName), " ", 2)[0]
	if firstName == "" {
		firstName = "My"
	}
	orgName := firstName + "'s Organization"
	orgSlug, err := nextAvailableOrganizationSlug(ctx, s.organizationRepo, slugifyOrg(orgName))
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to resolve organization slug", "error", err, "user_id", user.ID)
		return
	}

	org, err := s.organizationRepo.Create(ctx, orgName, orgSlug, user.ID, nil)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to auto-create organization", "error", err, "user_id", user.ID)
		return
	}
	if _, err := s.organizationRepo.AddMember(ctx, org.ID, user.ID, "owner"); err != nil {
		s.logger.ErrorContext(ctx, "failed to add user as org owner", "error", err, "org_id", org.ID, "user_id", user.ID)
	}
	if s.customerIOIdentity != nil {
		s.customerIOIdentity.SyncOrganization(ctx, org.ID, user.ID)
	}
	s.logger.InfoContext(ctx, "auto-created organization", "org_id", org.ID, "org_name", orgName, "user_id", user.ID)
}

// slugifyOrg converts a name to a URL-friendly slug.
func slugifyOrg(name string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

// Signin authenticates a user and returns auth tokens or a 2FA challenge.
func (s *AuthService) Signin(ctx context.Context, req model.SigninRequest) (*model.SigninResponse, error) {
	req.Email = normalizeAuthEmail(req.Email)
	if req.Email == "" || req.Password == "" {
		return nil, fmt.Errorf("%w: email and password are required", ErrBadRequest)
	}

	user, err := s.userRepo.GetByEmail(ctx, req.Email)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to find user during signin", "email", req.Email, "error", err)
		return nil, fmt.Errorf("find user: %w", err)
	}
	if user == nil {
		s.logger.InfoContext(ctx, "signin attempted with unknown email", "email", req.Email)
		return nil, ErrInvalidCredentials
	}

	if err := auth.CheckPassword(req.Password, user.PasswordHash); err != nil {
		s.logger.InfoContext(ctx, "signin failed invalid password", "user_id", user.ID, "email", req.Email)
		return nil, ErrInvalidCredentials
	}
	if err := checkUserActive(user); err != nil {
		s.logger.InfoContext(ctx, "signin refused for suspended account", "user_id", user.ID)
		return nil, err
	}
	if user.SignupVerificationPending && user.EmailVerifiedAt == nil {
		// The password proves this is the account holder, so a fresh link is
		// safe to send.
		if err := s.sendEmailVerification(ctx, user); err != nil {
			s.logger.ErrorContext(ctx, "resend signup verification failed", "user_id", user.ID, "error", err)
		}
		return nil, ErrEmailVerificationPending
	}

	if user.TOTPVerified {
		if len(s.encryptionKey) != 32 {
			s.logger.ErrorContext(ctx, "cannot complete 2fa signin without encryption key", "user_id", user.ID)
			return nil, ErrTwoFAUnavailable
		}
		if user.TOTPSecretEncrypted == nil || strings.TrimSpace(*user.TOTPSecretEncrypted) == "" {
			s.logger.ErrorContext(ctx, "user marked 2fa enabled without secret", "user_id", user.ID)
			return nil, ErrTwoFAUnavailable
		}

		twoFAToken, err := s.jwtManager.Generate2FAToken(user.ID, user.Email, req.RememberMe, user.SessionVersion())
		if err != nil {
			s.logger.ErrorContext(ctx, "failed to generate 2fa token after signin", "user_id", user.ID, "error", err)
			return nil, fmt.Errorf("generate 2fa token: %w", err)
		}

		s.logger.InfoContext(ctx, "signin requires 2fa", "user_id", user.ID, "email", user.Email, "remember_me", req.RememberMe)
		return &model.SigninResponse{
			Requires2FA: true,
			TwoFAToken:  twoFAToken,
		}, nil
	}

	accessToken, refreshToken, err := s.generateTokenPairForUser(user, req.RememberMe, false)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to generate tokens after signin", "user_id", user.ID, "error", err)
		return nil, fmt.Errorf("generate tokens: %w", err)
	}

	s.logger.InfoContext(ctx, "user signed in", "user_id", user.ID, "email", user.Email, "remember_me", req.RememberMe)

	profile := toUserProfile(user)
	return &model.SigninResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		User:         &profile,
	}, nil
}

// VerifyEmail consumes an email verification token and marks the user verified.
func (s *AuthService) VerifyEmail(ctx context.Context, rawToken string) (*model.UserProfile, error) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return nil, fmt.Errorf("verification token is required")
	}
	if s.emailVerificationRepo == nil {
		return nil, fmt.Errorf("email verification is not configured")
	}
	now := time.Now().UTC()
	tokenHash := hashEmailVerificationToken(rawToken)

	var user *model.User
	err := s.emailVerificationRepo.WithTx(ctx, func(txRepo *repository.EmailVerificationTokenRepository, tx *gorm.DB) error {
		tokenRow, err := txRepo.GetActiveByTokenHash(ctx, tokenHash, now)
		if err != nil {
			return err
		}
		if tokenRow == nil {
			return fmt.Errorf("verification link is invalid or has expired")
		}
		txUserRepo := repository.NewUserRepository(tx)
		account, err := txUserRepo.GetByIDForUpdate(ctx, tokenRow.UserID)
		if err != nil {
			return err
		}
		if account == nil || account.SessionVersion() != tokenRow.AccountVersion {
			return fmt.Errorf("verification link is invalid or has expired")
		}
		used, err := txRepo.MarkUsed(ctx, tokenRow.ID, now)
		if err != nil {
			return err
		}
		if !used {
			return fmt.Errorf("verification link is invalid or has expired")
		}
		user, err = txUserRepo.MarkEmailVerified(ctx, tokenRow.UserID, now)
		if err != nil {
			return err
		}
		return txRepo.InvalidateAllForUser(ctx, tokenRow.UserID, tokenRow.AccountVersion, now)
	})
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, fmt.Errorf("user not found")
	}
	if s.signupGate != nil {
		s.signupGate.GrantEnvAdminOnVerification(ctx, user)
	}
	profile := toUserProfile(user)
	return &profile, nil
}

// ResendEmailVerification sends a fresh verification email for an unverified user.
func (s *AuthService) ResendEmailVerification(ctx context.Context, userID string) error {
	if !s.requireEmailVerification {
		return fmt.Errorf("email verification is disabled for this installation")
	}
	if !appEmailReady(s.emailClient) {
		return fmt.Errorf("application email is not configured")
	}
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return err
	}
	if user == nil {
		return fmt.Errorf("user not found")
	}
	if user.EmailVerifiedAt != nil {
		return nil
	}
	return s.sendEmailVerification(ctx, user)
}

// Get2FAStatus returns whether the current user has active TOTP enabled.
func (s *AuthService) Get2FAStatus(ctx context.Context, userID string) (*model.TwoFAStatusResponse, error) {
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get user: %w", err)
	}
	if user == nil {
		return nil, fmt.Errorf("user not found")
	}

	return &model.TwoFAStatusResponse{Enabled: user.TOTPVerified}, nil
}

// Setup2FA creates a pending TOTP setup for the authenticated user.
func (s *AuthService) Setup2FA(ctx context.Context, userID string, req model.TwoFASetupRequest) (*model.TwoFASetupResponse, error) {
	if strings.TrimSpace(req.Password) == "" {
		return nil, fmt.Errorf("password is required")
	}
	if len(s.encryptionKey) != 32 {
		return nil, fmt.Errorf("two-factor authentication is not configured")
	}

	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get user: %w", err)
	}
	if user == nil {
		return nil, fmt.Errorf("user not found")
	}
	if user.TOTPVerified {
		return nil, fmt.Errorf("two-factor authentication is already enabled")
	}
	if err := auth.CheckPassword(req.Password, user.PasswordHash); err != nil {
		return nil, fmt.Errorf("current password is incorrect")
	}

	secret, err := apptotp.GenerateSecret()
	if err != nil {
		return nil, err
	}
	recoveryCodes, err := apptotp.GenerateRecoveryCodes(recoveryCodeCount)
	if err != nil {
		return nil, err
	}

	encryptedSecret, err := appcrypto.EncryptString(secret, s.encryptionKey)
	if err != nil {
		return nil, fmt.Errorf("encrypt totp secret: %w", err)
	}
	encryptedRecoveryCodes, err := s.encryptRecoveryCodeHashes(recoveryCodes)
	if err != nil {
		return nil, err
	}

	if _, err := s.userRepo.UpsertTwoFactor(ctx, userID, &encryptedSecret, false, &encryptedRecoveryCodes); err != nil {
		return nil, err
	}

	s.logger.InfoContext(ctx, "prepared 2fa setup", "user_id", userID)
	return &model.TwoFASetupResponse{
		ProvisioningURI: apptotp.BuildProvisioningURI(secret, user.Email, twoFAIssuer),
		RecoveryCodes:   recoveryCodes,
	}, nil
}

// Verify2FASetup validates the pending TOTP code and activates 2FA.
func (s *AuthService) Verify2FASetup(ctx context.Context, userID string, req model.TwoFAVerifyRequest) error {
	if strings.TrimSpace(req.TOTPCode) == "" {
		return fmt.Errorf("totp_code is required")
	}
	if len(s.encryptionKey) != 32 {
		return fmt.Errorf("two-factor authentication is not configured")
	}

	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return fmt.Errorf("get user: %w", err)
	}
	if user == nil {
		return fmt.Errorf("user not found")
	}
	if user.TOTPSecretEncrypted == nil || strings.TrimSpace(*user.TOTPSecretEncrypted) == "" {
		return fmt.Errorf("two-factor authentication setup has not been started")
	}

	secret, err := appcrypto.DecryptString(*user.TOTPSecretEncrypted, s.encryptionKey)
	if err != nil {
		return fmt.Errorf("decrypt totp secret: %w", err)
	}
	if !apptotp.ValidateOTP(secret, req.TOTPCode, totpWindow) {
		return fmt.Errorf("invalid authentication code")
	}

	if _, err := s.userRepo.MarkTwoFactorVerified(ctx, userID); err != nil {
		return err
	}

	s.logger.InfoContext(ctx, "enabled 2fa", "user_id", userID)
	return nil
}

// Verify2FASetupWithSession activates 2FA and returns a fresh MFA-satisfied session.
func (s *AuthService) Verify2FASetupWithSession(ctx context.Context, userID string, req model.TwoFAVerifyRequest) (*model.AuthResponse, error) {
	if err := s.Verify2FASetup(ctx, userID, req); err != nil {
		return nil, err
	}
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get user: %w", err)
	}
	if user == nil {
		return nil, fmt.Errorf("user not found")
	}
	accessToken, refreshToken, err := s.generateTokenPairForUser(user, false, true)
	if err != nil {
		return nil, fmt.Errorf("generate tokens: %w", err)
	}
	return &model.AuthResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		User:         toUserProfile(user),
	}, nil
}

// Disable2FA clears all stored TOTP state for the authenticated user.
func (s *AuthService) Disable2FA(ctx context.Context, userID string, req model.TwoFADisableRequest) error {
	if strings.TrimSpace(req.Password) == "" {
		return fmt.Errorf("password is required")
	}

	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return fmt.Errorf("get user: %w", err)
	}
	if user == nil {
		return fmt.Errorf("user not found")
	}
	if err := auth.CheckPassword(req.Password, user.PasswordHash); err != nil {
		return fmt.Errorf("current password is incorrect")
	}
	if s.workspaceRepo != nil {
		enforced, err := s.workspaceRepo.UserHasEnforcedWorkspace(ctx, userID)
		if err != nil {
			return err
		}
		if enforced {
			return fmt.Errorf("two-factor authentication is required by one or more workspaces")
		}
	}

	if _, err := s.userRepo.ClearTwoFactor(ctx, userID); err != nil {
		return err
	}

	s.logger.InfoContext(ctx, "disabled 2fa", "user_id", userID)
	return nil
}

// RegenerateRecoveryCodes rotates the stored recovery codes after verifying password and TOTP.
func (s *AuthService) RegenerateRecoveryCodes(ctx context.Context, userID string, req model.TwoFARegenerateRequest) (*model.RecoveryCodesResponse, error) {
	if strings.TrimSpace(req.Password) == "" || strings.TrimSpace(req.TOTPCode) == "" {
		return nil, fmt.Errorf("password and totp_code are required")
	}
	if len(s.encryptionKey) != 32 {
		return nil, fmt.Errorf("two-factor authentication is not configured")
	}

	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get user: %w", err)
	}
	if user == nil {
		return nil, fmt.Errorf("user not found")
	}
	if !user.TOTPVerified || user.TOTPSecretEncrypted == nil || strings.TrimSpace(*user.TOTPSecretEncrypted) == "" {
		return nil, fmt.Errorf("two-factor authentication is not enabled")
	}
	if err := auth.CheckPassword(req.Password, user.PasswordHash); err != nil {
		return nil, fmt.Errorf("current password is incorrect")
	}

	secret, err := appcrypto.DecryptString(*user.TOTPSecretEncrypted, s.encryptionKey)
	if err != nil {
		return nil, fmt.Errorf("decrypt totp secret: %w", err)
	}
	if !apptotp.ValidateOTP(secret, req.TOTPCode, totpWindow) {
		return nil, fmt.Errorf("invalid authentication code")
	}

	recoveryCodes, err := apptotp.GenerateRecoveryCodes(recoveryCodeCount)
	if err != nil {
		return nil, err
	}
	encryptedRecoveryCodes, err := s.encryptRecoveryCodeHashes(recoveryCodes)
	if err != nil {
		return nil, err
	}

	if _, err := s.userRepo.UpdateRecoveryCodes(ctx, userID, &encryptedRecoveryCodes); err != nil {
		return nil, err
	}

	s.logger.InfoContext(ctx, "regenerated recovery codes", "user_id", userID)
	return &model.RecoveryCodesResponse{RecoveryCodes: recoveryCodes}, nil
}

// Verify2FASignin validates a short-lived 2FA challenge and exchanges it for a full auth session.
func (s *AuthService) Verify2FASignin(ctx context.Context, req model.TwoFASigninRequest) (*model.AuthResponse, error) {
	if strings.TrimSpace(req.TwoFAToken) == "" {
		return nil, fmt.Errorf("%w: two_fa_token is required", ErrBadRequest)
	}

	hasTOTPCode := strings.TrimSpace(req.TOTPCode) != ""
	hasRecoveryCode := strings.TrimSpace(req.RecoveryCode) != ""
	switch {
	case hasTOTPCode == hasRecoveryCode:
		return nil, fmt.Errorf("%w: exactly one of totp_code or recovery_code is required", ErrBadRequest)
	case len(s.encryptionKey) != 32:
		return nil, ErrTwoFAUnavailable
	}

	claims, err := s.jwtManager.Validate2FAToken(req.TwoFAToken)
	if err != nil {
		return nil, fmt.Errorf("invalid two-factor token")
	}

	var user *model.User
	if err := s.userRepo.WithTx(ctx, func(txRepo *repository.UserRepository, tx *gorm.DB) error {
		loadedUser, err := txRepo.GetByIDForUpdate(ctx, claims.UserID)
		if err != nil {
			return fmt.Errorf("get user: %w", err)
		}
		if loadedUser == nil || loadedUser.SessionVersion() != claims.SessionVersion || !loadedUser.TOTPVerified || loadedUser.TOTPSecretEncrypted == nil || strings.TrimSpace(*loadedUser.TOTPSecretEncrypted) == "" {
			return fmt.Errorf("invalid two-factor token")
		}

		secret, err := appcrypto.DecryptString(*loadedUser.TOTPSecretEncrypted, s.encryptionKey)
		if err != nil {
			return fmt.Errorf("decrypt totp secret: %w", err)
		}

		if hasTOTPCode {
			if !apptotp.ValidateOTP(secret, req.TOTPCode, totpWindow) {
				return fmt.Errorf("invalid authentication code")
			}
			user = loadedUser
			return nil
		}

		recoveryCodeHashes, err := s.decryptRecoveryCodeHashes(loadedUser.RecoveryCodesEncrypted)
		if err != nil {
			return err
		}

		requestHash := apptotp.HashRecoveryCode(req.RecoveryCode)
		nextHashes := make([]string, 0, len(recoveryCodeHashes))
		matched := false
		for _, hash := range recoveryCodeHashes {
			if !matched && hash == requestHash {
				matched = true
				continue
			}
			nextHashes = append(nextHashes, hash)
		}
		if !matched {
			return fmt.Errorf("invalid recovery code")
		}

		encryptedRecoveryCodes, err := s.encryptRecoveryCodeHashList(nextHashes)
		if err != nil {
			return err
		}
		loadedUser, err = txRepo.UpdateRecoveryCodes(ctx, loadedUser.ID, &encryptedRecoveryCodes)
		if err != nil {
			return err
		}

		user = loadedUser
		return nil
	}); err != nil {
		return nil, err
	}

	accessToken, refreshToken, err := s.generateTokenPairForUser(user, claims.RememberMe, true)
	if err != nil {
		return nil, fmt.Errorf("generate tokens: %w", err)
	}

	s.logger.InfoContext(ctx, "completed 2fa signin", "user_id", user.ID, "used_recovery_code", hasRecoveryCode)
	return &model.AuthResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		User:         toUserProfile(user),
	}, nil
}

// StepUp2FA verifies an already authenticated user and returns a fresh
// MFA-satisfied token pair for workspace policies that require it.
func (s *AuthService) StepUp2FA(ctx context.Context, userID string, req model.TwoFAStepUpRequest) (*model.AuthResponse, error) {
	hasTOTPCode := strings.TrimSpace(req.TOTPCode) != ""
	hasRecoveryCode := strings.TrimSpace(req.RecoveryCode) != ""
	switch {
	case hasTOTPCode == hasRecoveryCode:
		return nil, fmt.Errorf("%w: exactly one of totp_code or recovery_code is required", ErrBadRequest)
	case len(s.encryptionKey) != 32:
		return nil, ErrTwoFAUnavailable
	}

	var user *model.User
	if err := s.userRepo.WithTx(ctx, func(txRepo *repository.UserRepository, tx *gorm.DB) error {
		loadedUser, err := txRepo.GetByID(ctx, userID)
		if err != nil {
			return fmt.Errorf("get user: %w", err)
		}
		if loadedUser == nil || !loadedUser.TOTPVerified || loadedUser.TOTPSecretEncrypted == nil || strings.TrimSpace(*loadedUser.TOTPSecretEncrypted) == "" {
			return fmt.Errorf("two-factor authentication is not enabled")
		}

		secret, err := appcrypto.DecryptString(*loadedUser.TOTPSecretEncrypted, s.encryptionKey)
		if err != nil {
			return fmt.Errorf("decrypt totp secret: %w", err)
		}

		if hasTOTPCode {
			if !apptotp.ValidateOTP(secret, req.TOTPCode, totpWindow) {
				return fmt.Errorf("invalid authentication code")
			}
			user = loadedUser
			return nil
		}

		recoveryCodeHashes, err := s.decryptRecoveryCodeHashes(loadedUser.RecoveryCodesEncrypted)
		if err != nil {
			return err
		}

		requestHash := apptotp.HashRecoveryCode(req.RecoveryCode)
		nextHashes := make([]string, 0, len(recoveryCodeHashes))
		matched := false
		for _, hash := range recoveryCodeHashes {
			if !matched && hash == requestHash {
				matched = true
				continue
			}
			nextHashes = append(nextHashes, hash)
		}
		if !matched {
			return fmt.Errorf("invalid recovery code")
		}

		encryptedRecoveryCodes, err := s.encryptRecoveryCodeHashList(nextHashes)
		if err != nil {
			return err
		}
		loadedUser, err = txRepo.UpdateRecoveryCodes(ctx, loadedUser.ID, &encryptedRecoveryCodes)
		if err != nil {
			return err
		}

		user = loadedUser
		return nil
	}); err != nil {
		return nil, err
	}

	accessToken, refreshToken, err := s.generateTokenPairForUser(user, false, true)
	if err != nil {
		return nil, fmt.Errorf("generate tokens: %w", err)
	}

	s.logger.InfoContext(ctx, "completed 2fa step-up", "user_id", user.ID, "used_recovery_code", hasRecoveryCode)
	return &model.AuthResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		User:         toUserProfile(user),
	}, nil
}

// GetProfile returns the profile for the given user ID.
func (s *AuthService) GetProfile(ctx context.Context, userID string) (*model.UserProfile, error) {
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get user: %w", err)
	}
	if user == nil {
		return nil, fmt.Errorf("user not found")
	}
	profile := toUserProfile(user)
	return &profile, nil
}

// UpdateProfile updates the authenticated user's profile.
func (s *AuthService) UpdateProfile(ctx context.Context, userID string, req model.UpdateProfileRequest) (*model.UserProfile, error) {
	user, err := s.userRepo.Update(ctx, userID, req.FullName, req.AvatarURL, req.AvatarStyle, req.AvatarSeed, req.AvatarBackgroundMode, req.AvatarBackgroundColor, req.DefaultWorkspaceID)
	if err != nil {
		return nil, fmt.Errorf("update profile: %w", err)
	}
	profile := toUserProfile(user)
	return &profile, nil
}

// UploadAvatar uploads a user avatar to S3 and saves the public URL.
func (s *AuthService) UploadAvatar(ctx context.Context, userID string, body io.Reader, size int64, contentType string) (*model.UserProfile, error) {
	if s.s3Client == nil {
		return nil, fmt.Errorf("file storage not configured")
	}

	// Delete old avatar from S3 if it exists.
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("upload avatar: %w", err)
	}
	if user == nil {
		return nil, fmt.Errorf("user not found")
	}
	if user.AvatarURL != nil && *user.AvatarURL != "" {
		oldKey := fmt.Sprintf("users/%s/avatar/%s", userID, filepath.Base(*user.AvatarURL))
		_ = s.s3Client.DeleteObject(ctx, oldKey)
	}

	ext := ".png"
	switch contentType {
	case "image/jpeg":
		ext = ".jpg"
	case "image/webp":
		ext = ".webp"
	case "image/svg+xml":
		ext = ".svg"
	}
	key := fmt.Sprintf("users/%s/avatar/%s%s", userID, uuid.New().String(), ext)

	if err := s.s3Client.PutObject(ctx, key, contentType, size, body, true); err != nil {
		return nil, fmt.Errorf("upload avatar: %w", err)
	}

	avatarURL := s.s3Client.PublicURL(key)
	user, err = s.userRepo.Update(ctx, userID, nil, &avatarURL, nil, nil, nil, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("upload avatar: %w", err)
	}

	s.logger.InfoContext(ctx, "avatar uploaded", "user_id", userID)
	profile := toUserProfile(user)
	return &profile, nil
}

// DeleteAvatar removes the user's avatar.
func (s *AuthService) DeleteAvatar(ctx context.Context, userID string) (*model.UserProfile, error) {
	// Delete old avatar from S3 if it exists.
	existing, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("delete avatar: %w", err)
	}
	if existing != nil && existing.AvatarURL != nil && *existing.AvatarURL != "" && s.s3Client != nil {
		oldKey := fmt.Sprintf("users/%s/avatar/%s", userID, filepath.Base(*existing.AvatarURL))
		_ = s.s3Client.DeleteObject(ctx, oldKey)
	}

	emptyURL := ""
	user, err := s.userRepo.Update(ctx, userID, nil, &emptyURL, nil, nil, nil, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("delete avatar: %w", err)
	}

	s.logger.InfoContext(ctx, "avatar deleted", "user_id", userID)
	profile := toUserProfile(user)
	return &profile, nil
}

// RefreshToken validates a refresh token and issues a fresh token pair.
func (s *AuthService) RefreshToken(ctx context.Context, refreshToken string) (*model.AuthResponse, error) {
	claims, err := s.jwtManager.ValidateToken(refreshToken)
	if err != nil {
		s.logger.ErrorContext(ctx, "invalid refresh token", "error", err)
		return nil, fmt.Errorf("invalid refresh token: %w", err)
	}
	if !claimsUsableForRefresh(claims) || !claims.IsAppToken() {
		s.logger.WarnContext(ctx, "non-refresh token rejected during refresh", "user_id", claims.UserID, "token_use", claims.TokenUse)
		return nil, fmt.Errorf("invalid refresh token")
	}

	user, err := s.userRepo.GetByID(ctx, claims.UserID)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to get user during token refresh", "user_id", claims.UserID, "error", err)
		return nil, fmt.Errorf("get user: %w", err)
	}
	if user == nil {
		s.logger.ErrorContext(ctx, "user not found during token refresh", "user_id", claims.UserID)
		return nil, fmt.Errorf("user not found")
	}
	if claims.RevokedBy(user.SessionsRevokedAt) {
		s.logger.InfoContext(ctx, "revoked refresh token rejected", "user_id", user.ID)
		return nil, fmt.Errorf("invalid refresh token: session was revoked")
	}
	if err := checkUserActive(user); err != nil {
		return nil, err
	}

	// Refresh tokens are stateless JWTs, so issuing a new cookie extends active
	// sessions without invalidating another tab that still has the previous token.
	rememberMe := claims.RememberMe
	if !rememberMe && claims.ExpiresAt != nil && time.Until(claims.ExpiresAt.Time) > auth.RefreshTokenTTL {
		rememberMe = true
	}
	accessToken, newRefresh, err := s.generateTokenPairForUser(user, rememberMe, claims.MFASatisfied)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to generate tokens during refresh", "user_id", user.ID, "error", err)
		return nil, fmt.Errorf("generate tokens: %w", err)
	}

	s.logger.InfoContext(ctx, "token refreshed", "user_id", user.ID)

	return &model.AuthResponse{
		AccessToken:  accessToken,
		RefreshToken: newRefresh,
		User:         toUserProfile(user),
	}, nil
}

// ChangePassword verifies the current password and sets a new one.
func (s *AuthService) ChangePassword(ctx context.Context, userID string, req model.ChangePasswordRequest) error {
	if req.CurrentPassword == "" || req.NewPassword == "" {
		return fmt.Errorf("current_password and new_password are required")
	}
	if len(req.NewPassword) < 8 {
		return fmt.Errorf("new password must be at least 8 characters")
	}

	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to get user during password change", "user_id", userID, "error", err)
		return fmt.Errorf("get user: %w", err)
	}
	if user == nil {
		s.logger.ErrorContext(ctx, "user not found during password change", "user_id", userID)
		return fmt.Errorf("user not found")
	}

	if err := auth.CheckPassword(req.CurrentPassword, user.PasswordHash); err != nil {
		s.logger.InfoContext(ctx, "password change failed invalid current password", "user_id", userID)
		return fmt.Errorf("current password is incorrect")
	}

	hash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to hash new password", "user_id", userID, "error", err)
		return fmt.Errorf("hash password: %w", err)
	}

	if err := s.userRepo.UpdatePassword(ctx, userID, hash); err != nil {
		s.logger.ErrorContext(ctx, "failed to update password", "user_id", userID, "error", err)
		return err
	}
	if s.passwordResetRepo != nil {
		if err := s.passwordResetRepo.InvalidateAllForUser(ctx, userID, time.Now().UTC()); err != nil {
			s.logger.ErrorContext(ctx, "failed to invalidate reset tokens after password change", "user_id", userID, "error", err)
		}
	}

	s.logger.InfoContext(ctx, "password changed", "user_id", userID)
	return nil
}

// ForgotPassword creates a single-use reset token and emails a reset link when the user exists.
func (s *AuthService) ForgotPassword(ctx context.Context, req model.ForgotPasswordRequest) error {
	if !appEmailReady(s.emailClient) {
		return fmt.Errorf("password reset is unavailable: application email is not configured")
	}
	emailAddr := strings.ToLower(strings.TrimSpace(req.Email))
	if emailAddr == "" {
		return fmt.Errorf("email is required")
	}

	user, err := s.userRepo.GetByEmail(ctx, emailAddr)
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to look up user for forgot password", "email", emailAddr, "error", err)
		return fmt.Errorf("lookup user: %w", err)
	}
	if user == nil {
		s.logger.InfoContext(ctx, "forgot password requested for unknown email", "email", emailAddr)
		return nil
	}
	err = s.sendPasswordReset(ctx, user)
	if errors.Is(err, errPasswordResetDelivery) {
		return nil
	} // Public requests must not disclose whether delivery was attempted.
	return err
}

var errPasswordResetDelivery = errors.New("password reset email could not be delivered")

// SendPasswordResetForUser reports delivery errors to an authenticated operator.
func (s *AuthService) SendPasswordResetForUser(ctx context.Context, userID, expectedEmail string) error {
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return err
	}
	if user == nil || !strings.EqualFold(user.Email, expectedEmail) {
		return errPasswordResetDelivery
	}
	return s.sendPasswordReset(ctx, user)
}

func (s *AuthService) sendPasswordReset(ctx context.Context, user *model.User) error {
	emailAddr := user.Email
	if s.passwordResetRepo == nil {
		s.logger.ErrorContext(ctx, "password reset repository not configured", "user_id", user.ID)
		return fmt.Errorf("password reset is not configured")
	}

	rawToken, tokenHash, err := generatePasswordResetToken()
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to generate password reset token", "user_id", user.ID, "error", err)
		return err
	}

	now := time.Now().UTC()
	resetToken := &model.PasswordResetToken{
		AccountVersion: user.SessionVersion(),
		UserID:         user.ID,
		TokenHash:      tokenHash,
		ExpiresAt:      now.Add(passwordResetTTL),
	}

	if !appEmailReady(s.emailClient) {
		return errPasswordResetDelivery
	}

	if err := s.passwordResetRepo.Create(ctx, resetToken); err != nil {
		s.logger.ErrorContext(ctx, "failed to persist password reset token", "user_id", user.ID, "error", err)
		return err
	}

	resetURL := buildPasswordResetURL(s.appBaseURL, rawToken)
	if err := s.emailClient.SendPasswordResetEmail(user.Email, user.FullName, resetURL); err != nil {
		s.logger.ErrorContext(ctx, "failed to send password reset email", "user_id", user.ID, "email", emailAddr, "error", err)
		if used, markErr := s.passwordResetRepo.MarkUsed(ctx, resetToken.ID, now); markErr != nil {
			s.logger.ErrorContext(ctx, "failed to invalidate undelivered reset token", "user_id", user.ID, "token_id", resetToken.ID, "error", markErr)
		} else if !used {
			s.logger.WarnContext(ctx, "undelivered reset token was already inactive", "user_id", user.ID, "token_id", resetToken.ID)
		}
		return errPasswordResetDelivery
	}

	if err := s.passwordResetRepo.InvalidateOtherTokensForUser(ctx, user.ID, resetToken.ID, resetToken.AccountVersion, now); err != nil {
		s.logger.ErrorContext(ctx, "failed to invalidate older reset tokens after email send", "user_id", user.ID, "token_id", resetToken.ID, "error", err)
	}

	s.logger.InfoContext(ctx, "password reset requested", "user_id", user.ID, "email", emailAddr)
	return nil
}

// ResetPassword validates a password reset token and sets a new password.
func (s *AuthService) ResetPassword(ctx context.Context, req model.ResetPasswordRequest) error {
	token := strings.TrimSpace(req.Token)
	if token == "" || req.Password == "" {
		return fmt.Errorf("token and password are required")
	}
	if len(req.Password) < 8 {
		return fmt.Errorf("password must be at least 8 characters")
	}
	if s.passwordResetRepo == nil {
		return fmt.Errorf("password reset is not configured")
	}

	tokenHash := hashPasswordResetToken(token)
	now := time.Now().UTC()

	return s.passwordResetRepo.WithTx(ctx, func(txRepo *repository.PasswordResetTokenRepository, txDB *gorm.DB) error {
		tokenRow, err := txRepo.GetActiveByTokenHash(ctx, tokenHash, now)
		if err != nil {
			return err
		}
		if tokenRow == nil {
			existingToken, lookupErr := txRepo.GetByTokenHash(ctx, tokenHash)
			if lookupErr != nil {
				return lookupErr
			}
			switch {
			case existingToken == nil:
				s.logger.WarnContext(ctx, "password reset rejected token not found")
			case existingToken.UsedAt != nil:
				s.logger.WarnContext(ctx, "password reset rejected token already used",
					"token_id", existingToken.ID,
					"user_id", existingToken.UserID,
					"expires_at", existingToken.ExpiresAt,
					"used_at", existingToken.UsedAt,
				)
			default:
				s.logger.WarnContext(ctx, "password reset rejected token expired",
					"token_id", existingToken.ID,
					"user_id", existingToken.UserID,
					"expires_at", existingToken.ExpiresAt,
					"now", now,
				)
			}
			return fmt.Errorf("password reset link is invalid or has expired")
		}

		userRepo := repository.NewUserRepository(txDB)
		user, err := userRepo.GetByIDForUpdate(ctx, tokenRow.UserID)
		if err != nil {
			return fmt.Errorf("get user: %w", err)
		}
		if user == nil || user.SessionVersion() != tokenRow.AccountVersion {
			return fmt.Errorf("password reset link is invalid or has expired")
		}

		hash, err := auth.HashPassword(req.Password)
		if err != nil {
			return fmt.Errorf("hash password: %w", err)
		}

		used, err := txRepo.MarkUsed(ctx, tokenRow.ID, now)
		if err != nil {
			return err
		}
		if !used {
			s.logger.WarnContext(ctx, "password reset rejected token consumed concurrently",
				"token_id", tokenRow.ID,
				"user_id", tokenRow.UserID,
			)
			return fmt.Errorf("password reset link is invalid or has expired")
		}

		if err := userRepo.ResetPasswordAndRevoke(ctx, user.ID, hash, time.Now().UTC()); err != nil {
			return fmt.Errorf("update password: %w", err)
		}
		if err := txRepo.InvalidateOtherTokensForUser(ctx, user.ID, tokenRow.ID, tokenRow.AccountVersion, now); err != nil {
			return err
		}

		s.logger.InfoContext(ctx, "password reset completed", "user_id", user.ID)
		return nil
	})
}

func toUserProfile(u *model.User) model.UserProfile {
	return model.UserProfile{
		ID:                    u.ID,
		Email:                 u.Email,
		FullName:              u.FullName,
		AvatarURL:             u.AvatarURL,
		AvatarStyle:           u.AvatarStyle,
		AvatarSeed:            u.AvatarSeed,
		AvatarBackgroundMode:  u.AvatarBackgroundMode,
		AvatarBackgroundColor: u.AvatarBackgroundColor,
		DefaultWorkspaceID:    u.DefaultWorkspaceID,
		TwoFAEnabled:          u.TOTPVerified,
		IsPlatformAdmin:       u.IsPlatformAdmin,
		IsServerAdmin:         u.IsServerAdmin,
		EmailVerified:         u.EmailVerifiedAt != nil,
		EmailVerifiedAt:       u.EmailVerifiedAt,
		CreatedAt:             u.CreatedAt,
		UpdatedAt:             u.UpdatedAt,
	}
}

func (s *AuthService) generateTokenPairForUser(user *model.User, rememberMe bool, mfaSatisfied bool) (string, string, error) {
	return issueUserSession(s.jwtManager, user, rememberMe, mfaSatisfied)
}

func claimsUsableForRefresh(claims *auth.Claims) bool {
	if claims == nil {
		return false
	}
	switch claims.TokenUse {
	case auth.TokenUseRefresh:
		return true
	case "":
		return claims.ExpiresAt != nil && time.Until(claims.ExpiresAt.Time) > legacyRefreshFloor
	default:
		return false
	}
}

func (s *AuthService) encryptRecoveryCodeHashes(recoveryCodes []string) (string, error) {
	hashes := make([]string, 0, len(recoveryCodes))
	for _, code := range recoveryCodes {
		hashes = append(hashes, apptotp.HashRecoveryCode(code))
	}
	return s.encryptRecoveryCodeHashList(hashes)
}

func (s *AuthService) encryptRecoveryCodeHashList(hashes []string) (string, error) {
	serialized, err := json.Marshal(hashes)
	if err != nil {
		return "", fmt.Errorf("marshal recovery codes: %w", err)
	}
	encrypted, err := appcrypto.EncryptString(string(serialized), s.encryptionKey)
	if err != nil {
		return "", fmt.Errorf("encrypt recovery codes: %w", err)
	}
	return encrypted, nil
}

func (s *AuthService) decryptRecoveryCodeHashes(encrypted *string) ([]string, error) {
	if encrypted == nil || strings.TrimSpace(*encrypted) == "" {
		return nil, fmt.Errorf("recovery codes are unavailable")
	}
	decrypted, err := appcrypto.DecryptString(*encrypted, s.encryptionKey)
	if err != nil {
		return nil, fmt.Errorf("decrypt recovery codes: %w", err)
	}
	var hashes []string
	if err := json.Unmarshal([]byte(decrypted), &hashes); err != nil {
		return nil, fmt.Errorf("decode recovery codes: %w", err)
	}
	return hashes, nil
}

func generatePasswordResetToken() (string, string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", fmt.Errorf("generate password reset token: %w", err)
	}
	rawToken := hex.EncodeToString(b)
	return rawToken, hashPasswordResetToken(rawToken), nil
}

func generateEmailVerificationToken() (string, string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", fmt.Errorf("generate email verification token: %w", err)
	}
	rawToken := hex.EncodeToString(b)
	return rawToken, hashEmailVerificationToken(rawToken), nil
}

func generateOAuthMobileHandoffCode() (string, string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", fmt.Errorf("generate oauth mobile handoff: %w", err)
	}
	rawCode := hex.EncodeToString(b)
	return rawCode, hashOAuthMobileHandoffCode(rawCode), nil
}

func hashPasswordResetToken(token string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return hex.EncodeToString(sum[:])
}

func hashEmailVerificationToken(token string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return hex.EncodeToString(sum[:])
}

func hashOAuthMobileHandoffCode(code string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(code)))
	return hex.EncodeToString(sum[:])
}

func buildPasswordResetURL(appBaseURL, token string) string {
	base := strings.TrimRight(strings.TrimSpace(appBaseURL), "/")
	if base == "" {
		base = "http://localhost:5173"
	}
	return fmt.Sprintf("%s/reset-password?token=%s", base, url.QueryEscape(token))
}

func buildEmailVerificationURL(appBaseURL, token string) string {
	base := strings.TrimRight(strings.TrimSpace(appBaseURL), "/")
	if base == "" {
		base = "http://localhost:5173"
	}
	return fmt.Sprintf("%s/verify-email?token=%s", base, url.QueryEscape(token))
}

func (s *AuthService) sendEmailVerification(ctx context.Context, user *model.User) error {
	if user == nil || user.EmailVerifiedAt != nil || s.emailVerificationRepo == nil {
		return nil
	}
	if !s.requireEmailVerification && !user.SignupVerificationPending {
		return nil
	}
	rawToken, tokenHash, err := generateEmailVerificationToken()
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if err := s.emailVerificationRepo.InvalidateAllForUser(ctx, user.ID, user.SessionVersion(), now); err != nil {
		return err
	}
	if err := s.emailVerificationRepo.Create(ctx, &model.EmailVerificationToken{
		AccountVersion: user.SessionVersion(),
		UserID:         user.ID,
		TokenHash:      tokenHash,
		ExpiresAt:      now.Add(emailVerificationTTL),
	}); err != nil {
		return err
	}
	if !appEmailReady(s.emailClient) {
		s.logger.WarnContext(ctx, "verification email requested but email client not configured", "user_id", user.ID, "email", user.Email)
		return nil
	}
	return s.emailClient.SendVerificationEmail(user.Email, user.FullName, buildEmailVerificationURL(s.appBaseURL, rawToken))
}

func normalizeAuthEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func isDisposableEmailDomain(email string) bool {
	parts := strings.Split(normalizeAuthEmail(email), "@")
	if len(parts) != 2 {
		return false
	}
	_, blocked := disposableEmailDomains[parts[1]]
	return blocked
}

var disposableEmailDomains = map[string]struct{}{
	"10minutemail.com":  {},
	"guerrillamail.com": {},
	"mailinator.com":    {},
	"sharklasers.com":   {},
	"tempmail.com":      {},
	"temp-mail.org":     {},
	"throwaway.email":   {},
	"yopmail.com":       {},
}

func randomOAuthPassword() string {
	raw, _, err := generatePasswordResetToken()
	if err != nil {
		return uuid.NewString()
	}
	return raw
}
