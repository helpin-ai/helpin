package repository

import (
	"fmt"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupOrgMigrationTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	dbName := fmt.Sprintf("file:org_migration_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dbName), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite db: %v", err)
	}

	stmts := []string{
		`CREATE TABLE organizations (
			id TEXT PRIMARY KEY DEFAULT (lower(hex(randomblob(16)))),
			name TEXT NOT NULL,
			slug TEXT NOT NULL UNIQUE,
			owner_id TEXT NOT NULL
		)`,
		`CREATE TABLE organization_members (
			id TEXT PRIMARY KEY DEFAULT (lower(hex(randomblob(16)))),
			organization_id TEXT NOT NULL,
			user_id TEXT NOT NULL,
			role TEXT NOT NULL DEFAULT 'member',
			UNIQUE (organization_id, user_id)
		)`,
		`CREATE TABLE workspaces (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			slug TEXT NOT NULL,
			owner_id TEXT NOT NULL,
			organization_id TEXT
		)`,
		`CREATE TABLE workspace_members (
			id TEXT PRIMARY KEY,
			workspace_id TEXT NOT NULL,
			user_id TEXT,
			role TEXT NOT NULL DEFAULT 'member',
			status TEXT NOT NULL DEFAULT 'active'
		)`,
	}
	for _, stmt := range stmts {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatalf("create schema: %v", err)
		}
	}

	return db
}

func TestMigrateWorkspacesToOrganizationsSkipsPendingAndRevokedMembers(t *testing.T) {
	db := setupOrgMigrationTestDB(t)

	if err := db.Exec(
		`INSERT INTO workspaces (id, name, slug, owner_id, organization_id) VALUES (?, ?, ?, ?, NULL)`,
		"ws-1", "Acme", "acme", "user-owner",
	).Error; err != nil {
		t.Fatalf("insert workspace: %v", err)
	}

	members := []struct {
		id     string
		userID any
		role   string
		status string
	}{
		{"wm-owner", "user-owner", "owner", "active"},
		{"wm-active", "user-member", "member", "active"},
		{"wm-pending", nil, "member", "pending"},
		{"wm-revoked-null", nil, "member", "revoked"},
		{"wm-revoked-user", "user-revoked", "member", "revoked"},
	}
	for _, m := range members {
		if err := db.Exec(
			`INSERT INTO workspace_members (id, workspace_id, user_id, role, status) VALUES (?, ?, ?, ?, ?)`,
			m.id, "ws-1", m.userID, m.role, m.status,
		).Error; err != nil {
			t.Fatalf("insert member %s: %v", m.id, err)
		}
	}

	if err := MigrateWorkspacesToOrganizations(db); err != nil {
		t.Fatalf("MigrateWorkspacesToOrganizations() error = %v", err)
	}

	var orgID string
	if err := db.Raw(`SELECT organization_id FROM workspaces WHERE id = ?`, "ws-1").Scan(&orgID).Error; err != nil {
		t.Fatalf("read workspace organization_id: %v", err)
	}
	if orgID == "" {
		t.Fatalf("expected workspace organization_id to be populated")
	}

	type orgMember struct {
		UserID string
		Role   string
	}
	var got []orgMember
	if err := db.Raw(
		`SELECT user_id, role FROM organization_members WHERE organization_id = ? ORDER BY user_id`,
		orgID,
	).Scan(&got).Error; err != nil {
		t.Fatalf("read organization_members: %v", err)
	}

	want := []orgMember{
		{UserID: "user-member", Role: "member"},
		{UserID: "user-owner", Role: "owner"},
	}
	if len(got) != len(want) {
		t.Fatalf("organization_members = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("organization_members[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}

	// Re-running must be a no-op.
	if err := MigrateWorkspacesToOrganizations(db); err != nil {
		t.Fatalf("second MigrateWorkspacesToOrganizations() error = %v", err)
	}
}

func TestMigrateWorkspacesToOrganizationsAddsOwnerEvenWithoutMemberRow(t *testing.T) {
	db := setupOrgMigrationTestDB(t)

	if err := db.Exec(
		`INSERT INTO workspaces (id, name, slug, owner_id, organization_id) VALUES (?, ?, ?, ?, NULL)`,
		"ws-2", "Solo", "solo", "user-solo-owner",
	).Error; err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	if err := db.Exec(
		`INSERT INTO workspace_members (id, workspace_id, user_id, role, status) VALUES (?, ?, NULL, 'member', 'pending')`,
		"wm-only-pending", "ws-2",
	).Error; err != nil {
		t.Fatalf("insert pending member: %v", err)
	}

	if err := MigrateWorkspacesToOrganizations(db); err != nil {
		t.Fatalf("MigrateWorkspacesToOrganizations() error = %v", err)
	}

	var role string
	if err := db.Raw(
		`SELECT om.role FROM organization_members om
		 JOIN workspaces w ON w.organization_id = om.organization_id
		 WHERE w.id = ? AND om.user_id = ?`,
		"ws-2", "user-solo-owner",
	).Scan(&role).Error; err != nil {
		t.Fatalf("query org owner role: %v", err)
	}
	if role != "owner" {
		t.Fatalf("org owner role = %q, want %q", role, "owner")
	}
}
