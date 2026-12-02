//go:build ee

package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	eerepository "github.com/helpin-ai/helpin/server/ee/repository"
	"github.com/helpin-ai/helpin/server/internal/auth"
	appcrypto "github.com/helpin-ai/helpin/server/internal/crypto"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	apptotp "github.com/helpin-ai/helpin/server/internal/totp"
)

var adminTestTOTPKey = []byte("0123456789abcdef0123456789abcdef")

const adminTestPassword = "correct horse battery"

func setupAdminTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:admin_%s?mode=memory&cache=shared", uuid.NewString())), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite db: %v", err)
	}
	for _, stmt := range []string{
		`CREATE TABLE users (
			id TEXT PRIMARY KEY DEFAULT (lower(hex(randomblob(16)))),
			email TEXT NOT NULL UNIQUE, password_hash TEXT NOT NULL, full_name TEXT NOT NULL,
			email_verified_at DATETIME, google_subject TEXT UNIQUE, avatar_url TEXT, avatar_style TEXT,
			avatar_seed TEXT, avatar_background_mode TEXT, avatar_background_color TEXT, default_workspace_id TEXT,
			totp_secret_encrypted TEXT, totp_verified BOOLEAN NOT NULL DEFAULT 0, recovery_codes_encrypted TEXT,
			is_platform_admin BOOLEAN NOT NULL DEFAULT 0, is_server_admin BOOLEAN NOT NULL DEFAULT 0,
			signup_verification_pending BOOLEAN NOT NULL DEFAULT 0, sessions_revoked_at DATETIME, platform_role TEXT, suspended_at DATETIME, admin_sessions_revoked_at DATETIME, admin_totp_last_step INTEGER,
			created_at DATETIME, updated_at DATETIME)`,
		`CREATE TABLE user_passkeys (id TEXT PRIMARY KEY, user_id TEXT NOT NULL)`,
		`CREATE TABLE organizations (id TEXT PRIMARY KEY, name TEXT NOT NULL, slug TEXT NOT NULL, owner_id TEXT NOT NULL, logo_url TEXT, created_at DATETIME, updated_at DATETIME)`,
		`CREATE TABLE organization_members (id TEXT PRIMARY KEY, organization_id TEXT NOT NULL, user_id TEXT NOT NULL, role TEXT NOT NULL, created_at DATETIME, updated_at DATETIME)`,
		`CREATE TABLE workspaces (id TEXT PRIMARY KEY, name TEXT NOT NULL, slug TEXT NOT NULL, workspace_key TEXT NOT NULL, owner_id TEXT NOT NULL, organization_id TEXT, created_at DATETIME, updated_at DATETIME)`,
		`CREATE TABLE workspace_members (id TEXT PRIMARY KEY, workspace_id TEXT NOT NULL, user_id TEXT, email TEXT NOT NULL, display_name TEXT NOT NULL, role TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'active', created_at DATETIME, updated_at DATETIME)`,
		`CREATE TABLE workspace_billing (id TEXT PRIMARY KEY, workspace_id TEXT NOT NULL UNIQUE, plan TEXT NOT NULL DEFAULT 'growth', status TEXT NOT NULL DEFAULT 'active', stripe_customer_id TEXT, stripe_subscription_id TEXT, trial_ends_at DATETIME, current_period_end DATETIME)`,
		`CREATE TABLE organization_billing (id TEXT PRIMARY KEY, organization_id TEXT NOT NULL UNIQUE, stripe_customer_id TEXT, default_payment_method_id TEXT, founder_plan_enabled BOOLEAN NOT NULL DEFAULT 0, created_at DATETIME, updated_at DATETIME)`,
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
	return db
}

type adminTestUser struct {
	email        string
	admin        bool
	role         string // overrides the default operator role for admins
	unverified   bool   // keeps an admin's email unverified
	totp         bool
	googleLinked bool
	verified     bool
	createdAt    time.Time
}

// createAdminTestUser inserts a user and returns it with its TOTP secret.
func createAdminTestUser(t *testing.T, db *gorm.DB, spec adminTestUser) (*model.User, string) {
	t.Helper()
	hash, err := auth.HashPassword(adminTestPassword)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	user := &model.User{ID: uuid.NewString(), Email: spec.email, PasswordHash: hash, FullName: "User " + spec.email, IsPlatformAdmin: spec.admin || spec.role != ""}
	if spec.role != "" {
		user.PlatformRole = &spec.role
	} else if spec.admin {
		role := model.PlatformRoleOperator
		user.PlatformRole = &role
	}
	if !spec.createdAt.IsZero() {
		user.CreatedAt = spec.createdAt
	}
	if spec.verified || (user.IsPlatformAdmin && !spec.unverified) {
		now := time.Now().UTC()
		user.EmailVerifiedAt = &now
	}
	if spec.googleLinked {
		subject := "google-" + user.ID
		user.GoogleSubject = &subject
	}
	secret := ""
	if spec.totp {
		secret, err = apptotp.GenerateSecret()
		if err != nil {
			t.Fatalf("generate secret: %v", err)
		}
		encrypted, err := appcrypto.EncryptString(secret, adminTestTOTPKey)
		if err != nil {
			t.Fatalf("encrypt secret: %v", err)
		}
		user.TOTPSecretEncrypted = &encrypted
		user.TOTPVerified = true
	}
	if err := db.Create(user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	return user, secret
}

func totpCode(t *testing.T, secret string) string {
	t.Helper()
	code, err := apptotp.GenerateCode(secret, time.Now())
	if err != nil {
		t.Fatalf("generate code: %v", err)
	}
	return code
}

func reloadUser(t *testing.T, db *gorm.DB, id string) *model.User {
	t.Helper()
	var user model.User
	if err := db.Where("id = ?", id).First(&user).Error; err != nil {
		t.Fatalf("reload user: %v", err)
	}
	return &user
}

func newTestSessions(db *gorm.DB) *AdminSessionService {
	return NewAdminSessionService(repository.NewUserRepository(db), auth.NewJWTManager("test-secret"), adminTestTOTPKey, nil)
}

func TestAdminSessionSignIn(t *testing.T) {
	db := setupAdminTestDB(t)
	admin, secret := createAdminTestUser(t, db, adminTestUser{email: "ops@helpin.test", admin: true, totp: true})
	_, memberSecret := createAdminTestUser(t, db, adminTestUser{email: "member@helpin.test", totp: true})
	createAdminTestUser(t, db, adminTestUser{email: "no2fa@helpin.test", admin: true})
	_, unverifiedSecret := createAdminTestUser(t, db, adminTestUser{email: "unverified@helpin.test", admin: true, totp: true, unverified: true})
	sessions := newTestSessions(db)
	ctx := context.Background()

	tests := []struct {
		name     string
		email    string
		password string
		code     func() string
		wantErr  error
	}{
		{"valid", "OPS@helpin.test", adminTestPassword, func() string { return totpCode(t, secret) }, nil},
		{"wrong password", "ops@helpin.test", "nope", func() string { return totpCode(t, secret) }, ErrAdminInvalidCredentials},
		{"unknown email", "ghost@helpin.test", adminTestPassword, func() string { return "123456" }, ErrAdminInvalidCredentials},
		{"not a platform admin", "member@helpin.test", adminTestPassword, func() string { return totpCode(t, memberSecret) }, ErrAdminInvalidCredentials},
		{"admin without 2FA", "no2fa@helpin.test", adminTestPassword, func() string { return "123456" }, ErrAdminTOTPNotEnrolled},
		{"admin with unverified email", "unverified@helpin.test", adminTestPassword, func() string { return totpCode(t, unverifiedSecret) }, ErrAdminInvalidCredentials},
		{"wrong code", "ops@helpin.test", adminTestPassword, func() string { return "000000" }, ErrAdminInvalidCredentials},
		{"missing code", "ops@helpin.test", adminTestPassword, func() string { return "" }, ErrAdminInvalidCredentials},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			session, err := sessions.SignIn(ctx, tt.email, tt.password, tt.code())
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("SignIn() error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				return
			}
			claims, user, err := sessions.Authenticate(ctx, session.AccessToken)
			if err != nil {
				t.Fatalf("Authenticate() error = %v", err)
			}
			if user.ID != admin.ID || !claims.IsAdmin() || claims.AuthTime == nil {
				t.Fatalf("unexpected session: user %s admin %v", user.ID, claims.IsAdmin())
			}
			if got := time.Until(session.ExpiresAt); got > auth.AdminSessionTTL || got < auth.AdminSessionTTL-time.Minute {
				t.Fatalf("session lifetime %v, want about %v", got, auth.AdminSessionTTL)
			}
		})
	}
}

func TestAdminSessionSignInWithoutTOTPKey(t *testing.T) {
	db := setupAdminTestDB(t)
	_, secret := createAdminTestUser(t, db, adminTestUser{email: "ops@helpin.test", admin: true, totp: true})
	sessions := NewAdminSessionService(repository.NewUserRepository(db), auth.NewJWTManager("test-secret"), nil, nil)
	if _, err := sessions.SignIn(context.Background(), "ops@helpin.test", adminTestPassword, totpCode(t, secret)); !errors.Is(err, ErrAdminTOTPUnavailable) {
		t.Fatalf("SignIn() error = %v, want ErrAdminTOTPUnavailable", err)
	}
}

func TestAdminSessionIssuedAfterConcurrentSignOut(t *testing.T) {
	db := setupAdminTestDB(t)
	admin, _ := createAdminTestUser(t, db, adminTestUser{email: "ops@helpin.test", admin: true, totp: true})
	sessions := newTestSessions(db)
	// The request finished validating credentials before this revocation committed.
	if err := eerepository.NewAdminRepository(db).RevokeAdminSessions(t.Context(), admin.ID, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	session, err := sessions.issue(admin, time.Now(), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = sessions.Authenticate(t.Context(), session.AccessToken); !errors.Is(err, ErrAdminSessionInvalid) {
		t.Fatalf("stale issuance accepted: %v", err)
	}
	if _, err = sessions.Refresh(t.Context(), session.RefreshToken); !errors.Is(err, ErrAdminSessionInvalid) {
		t.Fatalf("stale refresh accepted: %v", err)
	}
}

func TestAdminSessionAuthenticateRejects(t *testing.T) {
	db := setupAdminTestDB(t)
	admin, secret := createAdminTestUser(t, db, adminTestUser{email: "ops@helpin.test", admin: true, totp: true})
	sessions := newTestSessions(db)
	ctx := context.Background()
	session, err := sessions.SignIn(ctx, admin.Email, adminTestPassword, totpCode(t, secret))
	if err != nil {
		t.Fatalf("SignIn() error = %v", err)
	}
	appAccess, _, err := auth.NewJWTManager("test-secret").GenerateTokenPair(admin.ID, admin.Email, false, auth.WithPlatformAdmin(true), auth.WithMFASatisfied(true))
	if err != nil {
		t.Fatalf("generate app token: %v", err)
	}

	tests := []struct {
		name   string
		token  string
		mutate func()
	}{
		{"app session token", appAccess, nil},
		{"refresh token used as access", session.RefreshToken, nil},
		{"empty token", "", nil},
		{"sessions revoked", session.AccessToken, func() {
			db.Model(&model.User{}).Where("id = ?", admin.ID).Update("sessions_revoked_at", time.Now().Add(2*time.Second))
		}},
		{"admin flag removed", session.AccessToken, func() {
			db.Model(&model.User{}).Where("id = ?", admin.ID).Updates(map[string]any{"is_platform_admin": false, "sessions_revoked_at": nil})
		}},
		{"2FA turned off", session.AccessToken, func() {
			db.Model(&model.User{}).Where("id = ?", admin.ID).Updates(map[string]any{"is_platform_admin": true, "totp_verified": false})
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.mutate != nil {
				tt.mutate()
			}
			if _, _, err := sessions.Authenticate(ctx, tt.token); !errors.Is(err, ErrAdminSessionInvalid) {
				t.Fatalf("Authenticate() error = %v, want ErrAdminSessionInvalid", err)
			}
		})
	}
}

func TestAdminSessionRefreshKeepsExpiryAndStepUpRenewsAuthTime(t *testing.T) {
	db := setupAdminTestDB(t)
	admin, secret := createAdminTestUser(t, db, adminTestUser{email: "ops@helpin.test", admin: true, totp: true})
	sessions := newTestSessions(db)
	ctx := context.Background()
	signedIn, err := sessions.SignIn(ctx, admin.Email, adminTestPassword, totpCode(t, secret))
	if err != nil {
		t.Fatalf("SignIn() error = %v", err)
	}

	refreshed, err := sessions.Refresh(ctx, signedIn.RefreshToken)
	if err != nil {
		t.Fatalf("Refresh() error = %v", err)
	}
	if !refreshed.ExpiresAt.Equal(signedIn.ExpiresAt.Truncate(time.Second)) || !refreshed.AuthTime.Equal(signedIn.AuthTime.Truncate(time.Second)) {
		t.Fatalf("refresh changed the session: expires %v -> %v, auth %v -> %v", signedIn.ExpiresAt, refreshed.ExpiresAt, signedIn.AuthTime, refreshed.AuthTime)
	}
	if _, err := sessions.Refresh(ctx, signedIn.AccessToken); !errors.Is(err, ErrAdminSessionInvalid) {
		t.Fatalf("Refresh(access token) error = %v, want ErrAdminSessionInvalid", err)
	}

	claims, _, err := sessions.Authenticate(ctx, refreshed.AccessToken)
	if err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}
	if _, err := sessions.StepUp(ctx, claims, "000000"); !errors.Is(err, ErrAdminInvalidCredentials) {
		t.Fatalf("StepUp(wrong code) error = %v", err)
	}
	time.Sleep(1100 * time.Millisecond) // JWT times have whole-second precision.
	stepped, err := sessions.StepUp(ctx, claims, totpCode(t, secret))
	if err != nil {
		t.Fatalf("StepUp() error = %v", err)
	}
	if !stepped.AuthTime.After(signedIn.AuthTime) {
		t.Fatalf("step-up auth time %v, want after %v", stepped.AuthTime, signedIn.AuthTime)
	}
	if !stepped.ExpiresAt.Equal(claims.SessionExpiresAt.Time) {
		t.Fatalf("step-up changed session expiry: %v -> %v", claims.SessionExpiresAt.Time, stepped.ExpiresAt)
	}
}

type fakeAdminAuth struct {
	resetEmails   []string
	verifications []string
	resetErr      error
}

func (f *fakeAdminAuth) SendPasswordResetForUser(_ context.Context, _, email string) error {
	if f.resetErr != nil {
		return f.resetErr
	}
	f.resetEmails = append(f.resetEmails, email)
	return nil
}

func (f *fakeAdminAuth) ResendEmailVerification(_ context.Context, userID string) error {
	f.verifications = append(f.verifications, userID)
	return nil
}

type fakeAdminBilling struct {
	calls   [][3]string
	results []BillingEmailSyncResult
}

func (f *fakeAdminBilling) SyncUserBillingEmail(_ context.Context, _ *eerepository.BillingRepository, userID, newEmail string, sources func(string) []string) ([]BillingEmailSyncResult, error) {
	f.calls = append(f.calls, [3]string{userID, strings.Join(sources(""), ","), newEmail})
	return f.results, nil
}

type fakeAdminMailer struct{ to []string }

func (f *fakeAdminMailer) SendEmail(to, _, _, _ string) error {
	f.to = append(f.to, to)
	return nil
}

type fakeAdminIdentity struct{ synced []string }

func (f *fakeAdminIdentity) SyncUser(_ context.Context, user *model.User) {
	f.synced = append(f.synced, user.Email)
}

type adminUserFixture struct {
	db       *gorm.DB
	svc      *AdminUserService
	auth     *fakeAdminAuth
	billing  *fakeAdminBilling
	mailer   *fakeAdminMailer
	identity *fakeAdminIdentity
	actor    AdminActor
}

func newAdminUserFixture(t *testing.T) *adminUserFixture {
	t.Helper()
	db := setupAdminTestDB(t)
	operator, _ := createAdminTestUser(t, db, adminTestUser{email: "ops@helpin.test", admin: true, totp: true})
	f := &adminUserFixture{
		db: db, auth: &fakeAdminAuth{}, mailer: &fakeAdminMailer{}, identity: &fakeAdminIdentity{},
		billing: &fakeAdminBilling{results: []BillingEmailSyncResult{{CustomerID: "cus_1", Status: BillingEmailSyncUpdated}, {CustomerID: "cus_2", Status: BillingEmailSyncFailed, Detail: "stripe down"}}},
		actor:   AdminActor{UserID: operator.ID, Email: operator.Email, RequestID: "req-1", IP: "203.0.113.9", UserAgent: "test"},
	}
	f.svc = NewAdminUserService(eerepository.NewAdminRepository(db), f.auth, f.billing, f.mailer, nil)
	f.svc.SetIdentitySync(f.identity)
	return f
}

func (f *adminUserFixture) auditActions(t *testing.T, userID string) []string {
	t.Helper()
	var actions []string
	if err := f.db.Model(&eerepository.AdminAuditEvent{}).Where("target_id = ?", userID).Order("created_at ASC").Pluck("action", &actions).Error; err != nil {
		t.Fatalf("list audit: %v", err)
	}
	return actions
}

func TestAdminChangeEmail(t *testing.T) {
	f := newAdminUserFixture(t)
	user, _ := createAdminTestUser(t, f.db, adminTestUser{email: "old@customer.test", googleLinked: true, verified: true})
	if err := f.db.Exec(`INSERT INTO workspace_members (id, workspace_id, user_id, email, display_name, role) VALUES (?, ?, ?, ?, ?, ?)`,
		uuid.NewString(), uuid.NewString(), user.ID, "old@customer.test", "Old", "owner").Error; err != nil {
		t.Fatalf("insert member: %v", err)
	}

	result, err := f.svc.ChangeEmail(context.Background(), f.actor, user.ID, AdminEmailChangeRequest{Email: "  New@Customer.test ", Reason: "Ticket 4411"})
	if err != nil {
		t.Fatalf("ChangeEmail() error = %v", err)
	}

	stored := reloadUser(t, f.db, user.ID)
	if stored.Email != "new@customer.test" || stored.EmailVerifiedAt != nil || stored.GoogleSubject != nil || stored.SessionsRevokedAt == nil {
		t.Fatalf("stored user = email %q verified %v google %v revoked %v", stored.Email, stored.EmailVerifiedAt, stored.GoogleSubject, stored.SessionsRevokedAt)
	}
	var memberEmail string
	f.db.Raw(`SELECT email FROM workspace_members WHERE user_id = ?`, user.ID).Scan(&memberEmail)
	if memberEmail != "new@customer.test" {
		t.Fatalf("workspace member email = %q", memberEmail)
	}
	if strings.Join(f.mailer.to, ",") != "old@customer.test,new@customer.test" || result.Notifications != adminDeliverySent {
		t.Fatalf("notices sent to %v (%s)", f.mailer.to, result.Notifications)
	}
	if len(f.auth.verifications) != 1 || result.VerificationEmail != adminDeliverySent {
		t.Fatalf("verification emails %v (%s)", f.auth.verifications, result.VerificationEmail)
	}
	if len(f.billing.calls) != 1 || f.billing.calls[0] != [3]string{user.ID, "old@customer.test", "new@customer.test"} {
		t.Fatalf("billing sync calls %v", f.billing.calls)
	}
	if len(f.identity.synced) != 1 || f.identity.synced[0] != "new@customer.test" {
		t.Fatalf("customer.io synced %v", f.identity.synced)
	}
	if got := strings.Join(f.auditActions(t, user.ID), ","); got != AdminActionEmailChange+","+AdminActionBillingEmailSync {
		t.Fatalf("audit actions = %s", got)
	}
	var change eerepository.AdminAuditEvent
	f.db.Where("target_id = ? AND action = ?", user.ID, AdminActionEmailChange).First(&change)
	if change.Reason != "Ticket 4411" || change.ActorUserID != f.actor.UserID || change.IP != "203.0.113.9" || emailChangeFrom(&change) != "old@customer.test" {
		t.Fatalf("audit event = %+v", change)
	}
	if result.User == nil || result.User.Email != "new@customer.test" || result.User.LastBillingEmailSync == nil || !result.User.LastBillingEmailSync.HasFailures {
		t.Fatalf("result user = %+v", result.User)
	}
}

func TestAdminChangeEmailMarkVerified(t *testing.T) {
	f := newAdminUserFixture(t)
	user, _ := createAdminTestUser(t, f.db, adminTestUser{email: "old@customer.test"})
	result, err := f.svc.ChangeEmail(context.Background(), f.actor, user.ID, AdminEmailChangeRequest{Email: "new@customer.test", Reason: "verified by phone", MarkVerified: true})
	if err != nil {
		t.Fatalf("ChangeEmail() error = %v", err)
	}
	if reloadUser(t, f.db, user.ID).EmailVerifiedAt == nil {
		t.Fatal("expected the new address to be marked verified")
	}
	if len(f.auth.verifications) != 0 || result.VerificationEmail != adminDeliveryNone {
		t.Fatalf("verification emails %v (%s), want none", f.auth.verifications, result.VerificationEmail)
	}
}

func TestAdminChangeEmailRejects(t *testing.T) {
	f := newAdminUserFixture(t)
	user, _ := createAdminTestUser(t, f.db, adminTestUser{email: "old@customer.test"})
	createAdminTestUser(t, f.db, adminTestUser{email: "taken@customer.test"})

	tests := []struct {
		name    string
		userID  string
		req     AdminEmailChangeRequest
		wantErr error
	}{
		{"address taken, other case", user.ID, AdminEmailChangeRequest{Email: "TAKEN@customer.test", Reason: "r"}, eerepository.ErrAdminEmailTaken},
		{"same address", user.ID, AdminEmailChangeRequest{Email: "OLD@customer.test", Reason: "r"}, eerepository.ErrAdminEmailUnchanged},
		{"display name form", user.ID, AdminEmailChangeRequest{Email: "Bob <bob@customer.test>", Reason: "r"}, ErrAdminInvalidEmail},
		{"no domain dot", user.ID, AdminEmailChangeRequest{Email: "bob@localhost", Reason: "r"}, ErrAdminInvalidEmail},
		{"not an email", user.ID, AdminEmailChangeRequest{Email: "bob", Reason: "r"}, ErrAdminInvalidEmail},
		{"missing reason", user.ID, AdminEmailChangeRequest{Email: "new@customer.test", Reason: "  "}, ErrAdminReasonRequired},
		{"reason too long", user.ID, AdminEmailChangeRequest{Email: "new@customer.test", Reason: strings.Repeat("x", 501)}, ErrAdminReasonTooLong},
		{"own account", f.actor.UserID, AdminEmailChangeRequest{Email: "new@customer.test", Reason: "r"}, ErrAdminSelfAction},
		{"unknown user", uuid.NewString(), AdminEmailChangeRequest{Email: "new@customer.test", Reason: "r"}, eerepository.ErrAdminNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := f.svc.ChangeEmail(context.Background(), f.actor, tt.userID, tt.req); !errors.Is(err, tt.wantErr) {
				t.Fatalf("ChangeEmail() error = %v, want %v", err, tt.wantErr)
			}
		})
	}
	if stored := reloadUser(t, f.db, user.ID); stored.Email != "old@customer.test" || stored.SessionsRevokedAt != nil {
		t.Fatalf("rejected changes modified the user: %+v", stored)
	}
	if actions := f.auditActions(t, user.ID); len(actions) != 0 {
		t.Fatalf("rejected changes wrote audit events: %v", actions)
	}
}

func TestAdminRetryBillingEmailSync(t *testing.T) {
	f := newAdminUserFixture(t)
	user, _ := createAdminTestUser(t, f.db, adminTestUser{email: "old@customer.test"})
	ctx := context.Background()
	if _, err := f.svc.RetryBillingEmailSync(ctx, f.actor, user.ID, "retry"); !errors.Is(err, ErrAdminNothingToSync) {
		t.Fatalf("RetryBillingEmailSync() before any change error = %v", err)
	}
	if _, err := f.svc.ChangeEmail(ctx, f.actor, user.ID, AdminEmailChangeRequest{Email: "new@customer.test", Reason: "ticket"}); err != nil {
		t.Fatalf("ChangeEmail() error = %v", err)
	}
	if _, err := f.svc.RetryBillingEmailSync(ctx, f.actor, user.ID, ""); !errors.Is(err, ErrAdminReasonRequired) {
		t.Fatalf("RetryBillingEmailSync() without reason error = %v", err)
	}
	results, err := f.svc.RetryBillingEmailSync(ctx, f.actor, user.ID, "stripe was down")
	if err != nil {
		t.Fatalf("RetryBillingEmailSync() error = %v", err)
	}
	if len(results) != 2 || len(f.billing.calls) != 2 || f.billing.calls[1] != [3]string{user.ID, "old@customer.test", "new@customer.test"} {
		t.Fatalf("retry results %v calls %v", results, f.billing.calls)
	}
}

func TestAdminRevokeSessionsAndResetTwoFactor(t *testing.T) {
	f := newAdminUserFixture(t)
	user, _ := createAdminTestUser(t, f.db, adminTestUser{email: "customer@customer.test", totp: true})
	ctx := context.Background()

	if err := f.svc.RevokeSessions(ctx, f.actor, f.actor.UserID, "r"); !errors.Is(err, ErrAdminSelfAction) {
		t.Fatalf("RevokeSessions(self) error = %v", err)
	}
	if err := f.svc.RevokeSessions(ctx, f.actor, uuid.NewString(), "r"); !errors.Is(err, eerepository.ErrAdminNotFound) {
		t.Fatalf("RevokeSessions(unknown) error = %v", err)
	}
	if err := f.svc.RevokeSessions(ctx, f.actor, user.ID, "lost laptop"); err != nil {
		t.Fatalf("RevokeSessions() error = %v", err)
	}
	if reloadUser(t, f.db, user.ID).SessionsRevokedAt == nil {
		t.Fatal("expected sessions_revoked_at to be set")
	}
	if err := f.svc.ResetTwoFactor(ctx, f.actor, user.ID, "lost phone"); err != nil {
		t.Fatalf("ResetTwoFactor() error = %v", err)
	}
	stored := reloadUser(t, f.db, user.ID)
	if stored.TOTPVerified || stored.TOTPSecretEncrypted != nil || stored.RecoveryCodesEncrypted != nil {
		t.Fatalf("2FA still present: %+v", stored)
	}
	if got := strings.Join(f.auditActions(t, user.ID), ","); got != AdminActionSessionsRevoke+","+AdminActionTwoFactorReset {
		t.Fatalf("audit actions = %s", got)
	}
}

func TestAdminSendPasswordReset(t *testing.T) {
	f := newAdminUserFixture(t)
	user, _ := createAdminTestUser(t, f.db, adminTestUser{email: "customer@customer.test"})
	ctx := context.Background()
	if err := f.svc.SendPasswordReset(ctx, f.actor, user.ID, "locked out"); err != nil {
		t.Fatalf("SendPasswordReset() error = %v", err)
	}
	if len(f.auth.resetEmails) != 1 || f.auth.resetEmails[0] != "customer@customer.test" {
		t.Fatalf("reset emails = %v", f.auth.resetEmails)
	}
	f.auth.resetErr = errors.New("application email is not configured")
	if err := f.svc.SendPasswordReset(ctx, f.actor, user.ID, "again"); !errors.Is(err, ErrAdminEmailDelivery) {
		t.Fatalf("SendPasswordReset() with mail down error = %v", err)
	}
	if actions := f.auditActions(t, user.ID); strings.Join(actions, ",") != "user.password_reset.request,"+AdminActionPasswordReset+",user.password_reset.request,user.password_reset.failed" {
		t.Fatalf("unexpected request and outcome events: %v", actions)
	}
	f.auth.resetErr = nil
	if err := f.db.Exec("CREATE TRIGGER reject_reset_request BEFORE INSERT ON admin_audit_events BEGIN SELECT RAISE(ABORT,'audit unavailable'); END").Error; err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SendPasswordReset(ctx, f.actor, user.ID, "audit down"); err == nil || len(f.auth.resetEmails) != 1 {
		t.Fatal("delivery proceeded without a durable request")
	}
}

func TestAdminSearchUsersPaging(t *testing.T) {
	f := newAdminUserFixture(t)
	base := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	for i, email := range []string{"ana@acme.test", "ben@acme.test", "cara@other.test", "100%_real@odd.test"} {
		createAdminTestUser(t, f.db, adminTestUser{email: email, createdAt: base.Add(time.Duration(i) * time.Hour)})
	}
	ctx := context.Background()

	first, err := f.svc.SearchUsers(ctx, "acme", "", "", 1)
	if err != nil {
		t.Fatalf("SearchUsers() error = %v", err)
	}
	if len(first.Data) != 1 || first.Data[0].Email != "ben@acme.test" || first.NextCursor == "" {
		t.Fatalf("first page = %+v", first)
	}
	second, err := f.svc.SearchUsers(ctx, "acme", "", first.NextCursor, 1)
	if err != nil {
		t.Fatalf("SearchUsers(page 2) error = %v", err)
	}
	if len(second.Data) != 1 || second.Data[0].Email != "ana@acme.test" || second.NextCursor != "" {
		t.Fatalf("second page = %+v", second)
	}
	wildcard, err := f.svc.SearchUsers(ctx, "%_", "", "", 10)
	if err != nil {
		t.Fatalf("SearchUsers(wildcards) error = %v", err)
	}
	if len(wildcard.Data) != 1 || wildcard.Data[0].Email != "100%_real@odd.test" {
		t.Fatalf("wildcards were not escaped: %+v", wildcard.Data)
	}
	if _, err := f.svc.SearchUsers(ctx, "", "", "not-a-cursor!", 10); !errors.Is(err, eerepository.ErrAdminCursorInvalid) {
		t.Fatalf("SearchUsers(bad cursor) error = %v", err)
	}
}

func TestBillingSyncUserBillingEmail(t *testing.T) {
	db := setupAdminTestDB(t)
	owner, _ := createAdminTestUser(t, db, adminTestUser{email: "old@customer.test"})
	other, _ := createAdminTestUser(t, db, adminTestUser{email: "other@customer.test"})
	orgID, ownedWS, orgRoleWS, foreignWS := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO organizations (id, name, slug, owner_id) VALUES (?, 'Org', 'org', ?)`, []any{orgID, other.ID}},
		{`INSERT INTO organization_members (id, organization_id, user_id, role) VALUES (?, ?, ?, 'owner')`, []any{uuid.NewString(), orgID, owner.ID}},
		{`INSERT INTO workspaces (id, name, slug, workspace_key, owner_id) VALUES (?, 'Owned', 'owned', 'OWN', ?)`, []any{ownedWS, owner.ID}},
		{`INSERT INTO workspaces (id, name, slug, workspace_key, owner_id, organization_id) VALUES (?, 'Org WS', 'orgws', 'ORG', ?, ?)`, []any{orgRoleWS, other.ID, orgID}},
		{`INSERT INTO workspaces (id, name, slug, workspace_key, owner_id) VALUES (?, 'Foreign', 'foreign', 'FOR', ?)`, []any{foreignWS, other.ID}},
		{`INSERT INTO workspace_billing (id, workspace_id, stripe_customer_id) VALUES (?, ?, 'cus_owned')`, []any{uuid.NewString(), ownedWS}},
		{`INSERT INTO workspace_billing (id, workspace_id, stripe_customer_id) VALUES (?, ?, 'cus_orgrole')`, []any{uuid.NewString(), orgRoleWS}},
		{`INSERT INTO workspace_billing (id, workspace_id, stripe_customer_id) VALUES (?, ?, 'cus_foreign')`, []any{uuid.NewString(), foreignWS}},
		{`INSERT INTO organization_billing (id, organization_id, stripe_customer_id) VALUES (?, ?, 'cus_org')`, []any{uuid.NewString(), orgID}},
	} {
		if err := db.Exec(stmt.sql, stmt.args...).Error; err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	gateway := &fakeBillingGateway{
		customerEmails:   map[string]string{"cus_owned": "OLD@customer.test", "cus_orgrole": "billing@customer.test", "cus_org": "old@customer.test", "cus_foreign": "old@customer.test"},
		customerEmailErr: map[string]error{"cus_org": errors.New("stripe unavailable")},
	}
	billing := NewBillingService(eerepository.NewBillingRepository(db), gateway, nil)

	results, err := billing.SyncUserBillingEmail(context.Background(), eerepository.NewBillingRepository(db), owner.ID, "new@customer.test", func(string) []string { return []string{"old@customer.test"} })
	if err != nil {
		t.Fatalf("SyncUserBillingEmail() error = %v", err)
	}
	got := map[string]string{}
	for _, r := range results {
		got[r.CustomerID] = r.Status
	}
	want := map[string]string{"cus_owned": BillingEmailSyncUpdated, "cus_orgrole": BillingEmailSyncSkipped, "cus_org": BillingEmailSyncFailed}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("results = %v, want %v", got, want)
	}
	if gateway.customerEmails["cus_owned"] != "new@customer.test" || gateway.customerEmails["cus_foreign"] != "old@customer.test" {
		t.Fatalf("stripe emails after sync = %v", gateway.customerEmails)
	}
	users := NewAdminUserService(eerepository.NewAdminRepository(db), &fakeAdminAuth{}, billing, nil, nil)
	gateway.customerEmails["cus_owned"] = owner.Email
	actor := AdminActor{UserID: other.ID, Email: other.Email}
	if _, err := users.ChangeEmail(t.Context(), actor, owner.ID, AdminEmailChangeRequest{Email: "middle@customer.test", MarkVerified: true, Reason: "first change"}); err != nil {
		t.Fatal(err)
	}
	delete(gateway.customerEmailErr, "cus_org")
	if _, err := users.ChangeEmail(t.Context(), actor, owner.ID, AdminEmailChangeRequest{Email: "final@customer.test", MarkVerified: true, Reason: "second change"}); err != nil {
		t.Fatal(err)
	}
	if gateway.customerEmails["cus_org"] != "final@customer.test" || gateway.customerEmails["cus_owned"] != "final@customer.test" || gateway.customerEmails["cus_orgrole"] != "billing@customer.test" {
		t.Fatalf("after reconciliation: %v", gateway.customerEmails)
	}

}

func TestAdminDirectoryDetails(t *testing.T) {
	db := setupAdminTestDB(t)
	owner, _ := createAdminTestUser(t, db, adminTestUser{email: "owner@customer.test"})
	orgID, wsID := uuid.NewString(), uuid.NewString()
	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO organizations (id, name, slug, owner_id, created_at) VALUES (?, 'Acme', 'acme', ?, ?)`, []any{orgID, owner.ID, time.Now().UTC()}},
		{`INSERT INTO organization_members (id, organization_id, user_id, role) VALUES (?, ?, ?, 'owner')`, []any{uuid.NewString(), orgID, owner.ID}},
		{`INSERT INTO workspaces (id, name, slug, workspace_key, owner_id, organization_id, created_at) VALUES (?, 'Support', 'support', 'SUP', ?, ?, ?)`, []any{wsID, owner.ID, orgID, time.Now().UTC()}},
		{`INSERT INTO workspace_members (id, workspace_id, user_id, email, display_name, role) VALUES (?, ?, ?, 'owner@customer.test', 'Owner', 'owner')`, []any{uuid.NewString(), wsID, owner.ID}},
		{`INSERT INTO workspace_billing (id, workspace_id, plan, status, stripe_customer_id, stripe_subscription_id) VALUES (?, ?, 'growth', 'active', 'cus_ws', 'sub_ws')`, []any{uuid.NewString(), wsID}},
		{`INSERT INTO organization_billing (id, organization_id, stripe_customer_id) VALUES (?, ?, 'cus_org')`, []any{uuid.NewString(), orgID}},
	} {
		if err := db.Exec(stmt.sql, stmt.args...).Error; err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	directory := NewAdminDirectoryService(eerepository.NewAdminRepository(db))
	ctx := context.Background()

	org, err := directory.GetOrganization(ctx, orgID)
	if err != nil {
		t.Fatalf("GetOrganization() error = %v", err)
	}
	if org.OwnerEmail != owner.Email || org.MemberCount != 1 || org.WorkspaceCount != 1 || len(org.Members) != 1 || len(org.Workspaces) != 1 ||
		org.StripeCustomerID == nil || *org.StripeCustomerID != "cus_org" {
		t.Fatalf("organization = %+v", org)
	}
	ws, err := directory.GetWorkspace(ctx, wsID)
	if err != nil {
		t.Fatalf("GetWorkspace() error = %v", err)
	}
	if ws.OrganizationName == nil || *ws.OrganizationName != "Acme" || ws.MemberCount != 1 || ws.Plan == nil || *ws.Plan != "growth" ||
		ws.StripeSubscriptionID == nil || *ws.StripeSubscriptionID != "sub_ws" || len(ws.Members) != 1 {
		t.Fatalf("workspace = %+v", ws)
	}
	if _, err := directory.GetWorkspace(ctx, uuid.NewString()); !errors.Is(err, eerepository.ErrAdminNotFound) {
		t.Fatalf("GetWorkspace(unknown) error = %v", err)
	}
	page, err := directory.ListWorkspaces(ctx, "sup", "", 10)
	if err != nil || len(page.Data) != 1 {
		t.Fatalf("ListWorkspaces() = %+v, %v", page, err)
	}
	for _, query := range []string{"acm", orgID} {
		if page, err := directory.ListWorkspaces(ctx, query, "", 10); err != nil || len(page.Data) != 1 {
			t.Fatalf("ListWorkspaces(by organization %q) = %+v, %v", query, page, err)
		}
	}
	orgs, err := directory.ListOrganizations(ctx, "owner@customer", "", 10)
	if err != nil || len(orgs.Data) != 1 {
		t.Fatalf("ListOrganizations(by owner email) = %+v, %v", orgs, err)
	}
	user, err := NewAdminUserService(eerepository.NewAdminRepository(db), &fakeAdminAuth{}, nil, nil, nil).GetUser(ctx, owner.ID)
	if err != nil || len(user.Organizations) != 1 || len(user.Workspaces) != 1 || user.Workspaces[0].WorkspaceKey != "SUP" {
		t.Fatalf("GetUser() = %+v, %v", user, err)
	}
}

func TestAdminTOTPCodeCannotBeReplayed(t *testing.T) {
	db := setupAdminTestDB(t)
	admin, secret := createAdminTestUser(t, db, adminTestUser{email: "ops@helpin.test", admin: true, totp: true})
	sessions := newTestSessions(db)
	sessions.SetStore(eerepository.NewAdminRepository(db))
	ctx := context.Background()
	code := totpCode(t, secret)
	signedIn, err := sessions.SignIn(ctx, admin.Email, adminTestPassword, code)
	if err != nil {
		t.Fatalf("first sign-in: %v", err)
	}
	if _, err := sessions.SignIn(ctx, admin.Email, adminTestPassword, code); !errors.Is(err, ErrAdminTOTPReused) {
		t.Fatalf("replayed sign-in: %v, want ErrAdminTOTPReused", err)
	}
	claims, _, err := sessions.Authenticate(ctx, signedIn.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sessions.StepUp(ctx, claims, code); !errors.Is(err, ErrAdminTOTPReused) {
		t.Fatalf("replayed step-up: %v, want ErrAdminTOTPReused", err)
	}
}

func TestAdminActionsExpireOutstandingLinks(t *testing.T) {
	f := newAdminUserFixture(t)
	ctx := context.Background()
	actions := map[string]func(userID string) error{
		"email change": func(id string) error {
			_, err := f.svc.ChangeEmail(ctx, f.actor, id, AdminEmailChangeRequest{Email: "moved-" + id[:8] + "@customer.test", Reason: "r"})
			return err
		},
		"sign out everywhere": func(id string) error { return f.svc.RevokeSessions(ctx, f.actor, id, "r") },
		"2FA reset":           func(id string) error { return f.svc.ResetTwoFactor(ctx, f.actor, id, "r") },
		"suspend":             func(id string) error { return f.svc.Suspend(ctx, f.actor, id, "r") },
	}
	for name, act := range actions {
		t.Run(name, func(t *testing.T) {
			user, _ := createAdminTestUser(t, f.db, adminTestUser{email: uuid.NewString()[:8] + "@customer.test"})
			for _, table := range []string{"password_reset_tokens", "email_verification_tokens"} {
				f.db.Exec("INSERT INTO "+table+" (id, user_id, token_hash, expires_at) VALUES (?, ?, ?, ?)", uuid.NewString(), user.ID, uuid.NewString(), time.Now().Add(time.Hour))
			}
			if err := act(user.ID); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			for _, table := range []string{"password_reset_tokens", "email_verification_tokens"} {
				var open int64
				f.db.Table(table).Where("user_id = ? AND used_at IS NULL", user.ID).Count(&open)
				if open != 0 {
					t.Fatalf("%s left %d usable %s", name, open, table)
				}
			}
		})
	}
}

func TestImpersonationEndsWhenTheOperatorSignsOut(t *testing.T) {
	db := setupAdminTestDB(t)
	operator, _ := createAdminTestUser(t, db, adminTestUser{email: "ops@helpin.test", admin: true, totp: true})
	customer, _ := createAdminTestUser(t, db, adminTestUser{email: "c@customer.test"})
	repo := eerepository.NewAdminRepository(db)
	svc := NewAdminImpersonationService(repo, repository.NewUserRepository(db), auth.NewJWTManager("test-secret"), "https://app.helpin.test", nil)
	ctx := context.Background()
	start, err := svc.Start(ctx, AdminActor{UserID: operator.ID, Email: operator.Email}, customer.ID, "r", 0)
	if err != nil {
		t.Fatal(err)
	}
	token, err := svc.Exchange(ctx, start.AppURL[strings.Index(start.AppURL, "code=")+5:])
	if err != nil {
		t.Fatal(err)
	}
	claims, err := auth.NewJWTManager("test-secret").ValidateToken(token.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Refresh(ctx, claims); err != nil {
		t.Fatalf("refresh before sign-out: %v", err)
	}
	if err := repo.RevokeAdminSessions(ctx, operator.ID, time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Refresh(ctx, claims); !errors.Is(err, ErrImpersonationInvalid) {
		t.Fatalf("refresh after the operator signed out: %v", err)
	}
}

func TestAdminMutationsRecheckProtectedTarget(t *testing.T) {
	f := newAdminUserFixture(t)
	target, _ := createAdminTestUser(t, f.db, adminTestUser{email: "target@customer.test"})
	if err := f.svc.checkTarget(t.Context(), f.actor, target.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(target).Update("is_platform_admin", true).Error; err != nil {
		t.Fatal(err)
	}
	repo := f.svc.repo
	_, _, err := repo.ChangeUserEmail(t.Context(), eerepository.AdminEmailChange{UserID: target.ID, NewEmail: "replacement@customer.test"})
	if !errors.Is(err, ErrAdminProtectedUser) {
		t.Fatalf("email change: %v", err)
	}
	if err := repo.ResetUserTwoFactor(t.Context(), target.ID, time.Now(), nil); !errors.Is(err, ErrAdminProtectedUser) {
		t.Fatalf("2FA reset: %v", err)
	}
	if _, err := repo.RemoveUserPasskeys(t.Context(), target.ID, nil); !errors.Is(err, ErrAdminProtectedUser) {
		t.Fatalf("passkey removal: %v", err)
	}
}

func TestAdminRemovePasskeys(t *testing.T) {
	f := newAdminUserFixture(t)
	user, _ := createAdminTestUser(t, f.db, adminTestUser{email: "keys@customer.test"})
	for i := 0; i < 2; i++ {
		f.db.Exec("INSERT INTO user_passkeys (id, user_id) VALUES (?, ?)", uuid.NewString(), user.ID)
	}
	if err := f.svc.RemovePasskeys(context.Background(), f.actor, user.ID, "attacker added one"); err != nil {
		t.Fatal(err)
	}
	var left int64
	f.db.Table("user_passkeys").Where("user_id = ?", user.ID).Count(&left)
	var event eerepository.AdminAuditEvent
	f.db.Where("target_id = ? AND action = ?", user.ID, AdminActionPasskeysRemove).First(&event)
	if left != 0 || fmt.Sprint(event.Changes["passkeys_removed"]) != "2" {
		t.Fatalf("passkeys left %d, audit %+v", left, event.Changes)
	}
}

type failingAdminStore struct{ revokes int }

func (f *failingAdminStore) RevokeAdminSessions(context.Context, string, time.Time) error {
	f.revokes++
	return errors.New("database unavailable")
}
func (f *failingAdminStore) ClaimAdminTOTPStep(context.Context, string, int64) (bool, error) {
	return true, nil
}

// Sign-out must report a failed revocation instead of pretending it worked,
// and must revoke from either token even when the account lookup would fail.
func TestAdminSignOutReportsFailedRevocation(t *testing.T) {
	jwt := auth.NewJWTManager("test-secret")
	access, refresh, err := jwt.GenerateAdminTokenPair("admin-1", "ops@helpin.test", time.Now(), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	store := &failingAdminStore{}
	sessions := NewAdminSessionService(nil, jwt, make([]byte, 32), nil)
	sessions.SetStore(store)
	if err := sessions.SignOut(context.Background(), access, ""); err == nil {
		t.Fatal("SignOut(access) with a failing store = nil, want an error")
	}
	if err := sessions.SignOut(context.Background(), "", refresh); err == nil {
		t.Fatal("SignOut(refresh) with a failing store = nil, want an error")
	}
	appToken, _, _ := jwt.GenerateTokenPair("admin-1", "ops@helpin.test", false)
	if err := sessions.SignOut(context.Background(), appToken, "garbage"); err != nil {
		t.Fatalf("SignOut without an admin token = %v, want nil", err)
	}
	if store.revokes != 2 {
		t.Fatalf("revocations attempted = %d, want 2", store.revokes)
	}
	unconfigured := NewAdminSessionService(nil, jwt, make([]byte, 32), nil)
	if err := unconfigured.SignOut(context.Background(), access, refresh); err == nil {
		t.Fatal("SignOut without a store = nil, want an error")
	}
}

func TestBillingEmailSourcesLegacyOutOfOrder(t *testing.T) {
	change := func(from, to string) eerepository.AdminAuditEvent {
		return eerepository.AdminAuditEvent{Action: AdminActionEmailChange, Changes: map[string]any{"email": map[string]any{"from": from, "to": to}}}
	}
	delivered := eerepository.AdminAuditEvent{Action: AdminActionBillingEmailSync, Changes: map[string]any{"from": "old", "to": "middle", "results": []any{map[string]any{"customer_id": "customer", "status": "updated"}, map[string]any{"customer_id": "separate", "status": "skipped"}}}}
	events := []eerepository.AdminAuditEvent{change("old", "middle"), change("old", "final"), delivered}
	if got := billingEmailSources(events, "customer"); strings.Join(got, ",") != "middle" {
		t.Fatalf("expected known destination, got %v", got)
	}
	if got := billingEmailSources(events, "separate"); len(got) != 0 {
		t.Fatalf("would change separate billing address: %v", got)
	}
}
