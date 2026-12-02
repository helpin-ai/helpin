package repository

import (
	"context"
	"fmt"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
)

func setupUserTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	dbName := fmt.Sprintf("file:user_repo_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dbName), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite db: %v", err)
	}
	if err := db.Exec(`
		CREATE TABLE users (
			id TEXT PRIMARY KEY DEFAULT (lower(hex(randomblob(16)))),
			email TEXT NOT NULL,
			password_hash TEXT NOT NULL DEFAULT '',
			full_name TEXT NOT NULL DEFAULT '',
			email_verified_at DATETIME,
			google_subject TEXT,
			avatar_url TEXT,
			avatar_style TEXT,
			avatar_seed TEXT,
			avatar_background_mode TEXT,
			avatar_background_color TEXT,
			default_workspace_id TEXT,
			totp_secret_encrypted TEXT,
			totp_verified BOOLEAN NOT NULL DEFAULT 0,
			recovery_codes_encrypted TEXT,
			is_platform_admin BOOLEAN NOT NULL DEFAULT 0,
			is_server_admin BOOLEAN NOT NULL DEFAULT 0,
			sessions_revoked_at DATETIME,
			platform_role TEXT,
			suspended_at DATETIME,
			admin_sessions_revoked_at DATETIME,
			admin_totp_last_step INTEGER,
			signup_verification_pending BOOLEAN NOT NULL DEFAULT 0,
			created_at DATETIME,
			updated_at DATETIME
		)
	`).Error; err != nil {
		t.Fatalf("create table: %v", err)
	}
	return db
}

// TestUserRepository_GetByEmail_CaseInsensitive proves that a stored email
// with different casing than the (already normalized/lowercased) query email
// is still found. This is the defect that forked duplicate accounts in prod:
// callers normalize the lookup email to lowercase, but the row was stored with
// mixed case, so a case-sensitive lookup missed it and auth minted a new user.
func TestUserRepository_GetByEmail_CaseInsensitive(t *testing.T) {
	db := setupUserTestDB(t)
	repo := NewUserRepository(db)
	ctx := context.Background()

	// Row stored with mixed-case email (legacy / invited casing).
	if _, err := repo.CreateUser(ctx, &model.User{
		Email:    "Mixed.Case@example.com",
		FullName: "Mixed Case",
	}); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	// Auth normalizes the input to lowercase before looking up.
	user, err := repo.GetByEmail(ctx, "mixed.case@example.com")
	if err != nil {
		t.Fatalf("GetByEmail: %v", err)
	}
	if user == nil {
		t.Fatal("GetByEmail returned nil for a case-variant of an existing email; this forks duplicate accounts")
	}
	if user.FullName != "Mixed Case" {
		t.Fatalf("full_name = %q, want the existing user", user.FullName)
	}
}

func TestUserRepository_SyncPlatformAdmins(t *testing.T) {
	db := setupUserTestDB(t)
	repo := NewUserRepository(db)
	ctx := context.Background()
	for _, spec := range []struct {
		email string
		admin bool
	}{
		{"keep@example.com", true},
		{"Grant@Example.com", false},
		{"former@example.com", true},
		{"member@example.com", false},
		{"support@example.com", false},
		{"both@example.com", false},
	} {
		verified := time.Now()
		if _, err := repo.CreateUser(ctx, &model.User{Email: spec.email, FullName: spec.email, IsPlatformAdmin: spec.admin, EmailVerifiedAt: &verified}); err != nil {
			t.Fatalf("CreateUser: %v", err)
		}
	}

	changed, revoked, err := repo.SyncPlatformAdmins(ctx,
		[]string{" KEEP@example.com", "grant@example.com", "grant@example.com", "both@example.com"},
		[]string{"support@example.com", "BOTH@example.com"})
	if err != nil {
		t.Fatalf("SyncPlatformAdmins: %v", err)
	}
	if changed != 4 || revoked != 1 {
		t.Fatalf("changed %d revoked %d, want 4 and 1", changed, revoked)
	}
	roles := map[string]string{}
	var rows []struct {
		Email           string
		IsPlatformAdmin bool
		PlatformRole    *string
	}
	db.Model(&model.User{}).Select("lower(email) AS email, is_platform_admin, platform_role").Scan(&rows)
	for _, row := range rows {
		role := "-"
		if row.PlatformRole != nil {
			role = *row.PlatformRole
		}
		roles[row.Email] = fmt.Sprintf("%v/%s", row.IsPlatformAdmin, role)
	}
	want := map[string]string{
		"keep@example.com": "true/operator", "grant@example.com": "true/operator", "both@example.com": "true/operator",
		"support@example.com": "true/support", "former@example.com": "false/-", "member@example.com": "false/-",
	}
	if fmt.Sprint(roles) != fmt.Sprint(want) {
		t.Fatalf("roles = %v\nwant    %v", roles, want)
	}

	// Moving someone from operator to support changes their role.
	if changed, _, err := repo.SyncPlatformAdmins(ctx, []string{"keep@example.com", "both@example.com"}, []string{"grant@example.com", "support@example.com"}); err != nil || changed != 1 {
		t.Fatalf("demotion: changed %d err %v, want 1", changed, err)
	}
	var role string
	db.Model(&model.User{}).Where("lower(email) = ?", "grant@example.com").Pluck("platform_role", &role)
	if role != model.PlatformRoleSupport {
		t.Fatalf("grant@example.com role = %q, want support", role)
	}

	// Clearing both lists removes even the last grants.
	if changed, revoked, err := repo.SyncPlatformAdmins(ctx, nil, nil); err != nil || changed != 0 || revoked != 4 {
		t.Fatalf("empty lists changed admins: changed %d revoked %d err %v", changed, revoked, err)
	}
	var count int64
	db.Model(&model.User{}).Where("is_platform_admin = ?", true).Count(&count)
	if count != 0 {
		t.Fatalf("admins after empty sync = %d, want 0", count)
	}
}

func TestUserRepository_SyncPlatformAdminsRequiresVerifiedEmail(t *testing.T) {
	db := setupUserTestDB(t)
	repo := NewUserRepository(db)
	ctx := context.Background()
	verified := time.Now()
	for _, spec := range []struct {
		email    string
		admin    bool
		verified bool
	}{
		{"claimed@example.com", false, true},
		{"squatter@example.com", false, false}, // signed up with a listed address, never verified
		{"stale@example.com", true, false},     // an admin whose address is unverified
	} {
		user := &model.User{Email: spec.email, FullName: spec.email, IsPlatformAdmin: spec.admin}
		if spec.verified {
			user.EmailVerifiedAt = &verified
		}
		if _, err := repo.CreateUser(ctx, user); err != nil {
			t.Fatalf("CreateUser: %v", err)
		}
	}
	if _, _, err := repo.SyncPlatformAdmins(ctx, []string{"claimed@example.com", "squatter@example.com", "stale@example.com"}, nil); err != nil {
		t.Fatalf("SyncPlatformAdmins: %v", err)
	}
	var admins []string
	db.Model(&model.User{}).Where("is_platform_admin = ?", true).Pluck("email", &admins)
	if fmt.Sprint(admins) != "[claimed@example.com]" {
		t.Fatalf("admins = %v, want only the verified address", admins)
	}
}
