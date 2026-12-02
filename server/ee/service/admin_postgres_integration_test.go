//go:build ee

package service

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	eerepository "github.com/helpin-ai/helpin/server/ee/repository"
	"github.com/helpin-ai/helpin/server/internal/auth"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

// openAdminPostgres opens a transaction on a migrated disposable database and
// rolls it back when the test ends.
func openAdminPostgres(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("SUPPORT_OPS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SUPPORT_OPS_TEST_DATABASE_URL to a disposable PostgreSQL database migrated with the ee build to run this test")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	t.Cleanup(func() {
		tx.Rollback()
		_ = sqlDB.Close()
	})
	return tx
}

// TestAdminConsolePostgres runs the admin queries against the real schema:
// uuid comparisons, LIKE escaping, jsonb audit changes and timestamptz checks.
func TestAdminConsolePostgres(t *testing.T) {
	db := openAdminPostgres(t)
	ctx := context.Background()
	suffix := strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	operator, secret := createAdminTestUser(t, db, adminTestUser{email: "ops-" + suffix + "@helpin.test", admin: true, totp: true})
	customer, _ := createAdminTestUser(t, db, adminTestUser{email: "old-" + suffix + "@customer.test", googleLinked: true, verified: true})
	createAdminTestUser(t, db, adminTestUser{email: "100%_" + suffix + "@odd.test"})

	orgID, wsID := uuid.NewString(), uuid.NewString()
	key := strings.ToUpper(strings.NewReplacer("0", "A", "1", "B", "2", "C", "3", "D", "4", "E", "5", "F", "6", "G", "7", "H", "8", "I", "9", "J").Replace(suffix[:4]))
	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO organizations (id, name, slug, owner_id) VALUES (?, 'Acme', ?, ?)`, []any{orgID, "acme-" + suffix, customer.ID}},
		{`INSERT INTO organization_members (id, organization_id, user_id, role) VALUES (?, ?, ?, 'owner')`, []any{uuid.NewString(), orgID, customer.ID}},
		{`INSERT INTO workspaces (id, name, slug, workspace_key, owner_id, organization_id) VALUES (?, 'Support', ?, ?, ?, ?)`, []any{wsID, "support-" + suffix, key, customer.ID, orgID}},
		{`INSERT INTO workspace_members (id, workspace_id, user_id, email, display_name, role, status) VALUES (?, ?, ?, ?, 'Customer', 'owner', 'active')`, []any{uuid.NewString(), wsID, customer.ID, customer.Email}},
		{`INSERT INTO workspace_billing (id, workspace_id, plan, status, stripe_customer_id, current_period_start, current_period_end) VALUES (?, ?, 'growth', 'active', ?, now(), now() + interval '30 days')`, []any{uuid.NewString(), wsID, "cus_ws_" + suffix}},
		{`INSERT INTO organization_billing (id, organization_id, stripe_customer_id) VALUES (?, ?, ?)`, []any{uuid.NewString(), orgID, "cus_org_" + suffix}},
	} {
		if err := db.Exec(stmt.sql, stmt.args...).Error; err != nil {
			t.Fatalf("seed: %v", err)
		}
	}

	repo := eerepository.NewAdminRepository(db)
	gateway := &fakeBillingGateway{customerEmails: map[string]string{"cus_ws_" + suffix: customer.Email, "cus_org_" + suffix: "billing@customer.test"}}
	billing := NewBillingService(eerepository.NewBillingRepository(db), gateway, nil)
	users := NewAdminUserService(repo, &fakeAdminAuth{}, billing, &fakeAdminMailer{}, nil)
	directory := NewAdminDirectoryService(repo)
	actor := AdminActor{UserID: operator.ID, Email: operator.Email, IP: "203.0.113.9"}

	// Search by id, by escaped wildcard, and page with a cursor.
	if page, err := users.SearchUsers(ctx, customer.ID, "", "", 10); err != nil || len(page.Data) != 1 || page.Data[0].ID != customer.ID || !page.Data[0].GoogleLinked {
		t.Fatalf("SearchUsers(id) = %+v, %v", page, err)
	}
	if page, err := users.SearchUsers(ctx, "100%_"+suffix, "", "", 10); err != nil || len(page.Data) != 1 {
		t.Fatalf("SearchUsers(wildcards) = %+v, %v", page, err)
	}
	first, err := users.SearchUsers(ctx, suffix, "", "", 1)
	if err != nil || len(first.Data) != 1 || first.NextCursor == "" {
		t.Fatalf("SearchUsers(page 1) = %+v, %v", first, err)
	}
	if second, err := users.SearchUsers(ctx, suffix, "", first.NextCursor, 1); err != nil || len(second.Data) != 1 || second.Data[0].ID == first.Data[0].ID {
		t.Fatalf("SearchUsers(page 2) = %+v, %v", second, err)
	}

	// The full email change, including the Stripe sync and jsonb audit.
	newEmail := "new-" + suffix + "@customer.test"
	result, err := users.ChangeEmail(ctx, actor, customer.ID, AdminEmailChangeRequest{Email: strings.ToUpper(newEmail), Reason: "Ticket 1"})
	if err != nil {
		t.Fatalf("ChangeEmail() error = %v", err)
	}
	stored := reloadUser(t, db, customer.ID)
	if stored.Email != newEmail || stored.GoogleSubject != nil || stored.EmailVerifiedAt != nil || stored.SessionsRevokedAt == nil {
		t.Fatalf("stored user = %+v", stored)
	}
	var memberEmail string
	db.Raw(`SELECT email FROM workspace_members WHERE user_id = ?`, customer.ID).Scan(&memberEmail)
	if memberEmail != newEmail {
		t.Fatalf("workspace member email = %q", memberEmail)
	}
	statuses := map[string]string{}
	for _, r := range result.BillingEmailSync {
		statuses[r.CustomerID] = r.Status
	}
	if statuses["cus_ws_"+suffix] != BillingEmailSyncUpdated || statuses["cus_org_"+suffix] != BillingEmailSyncSkipped {
		t.Fatalf("billing sync = %v", result.BillingEmailSync)
	}
	if result.User.LastBillingEmailSync == nil || len(result.User.LastBillingEmailSync.Results) != 2 || len(result.User.Organizations) != 1 || len(result.User.Workspaces) != 1 {
		t.Fatalf("result user = %+v", result.User)
	}
	if _, err := users.ChangeEmail(ctx, actor, customer.ID, AdminEmailChangeRequest{Email: operator.Email, Reason: "x"}); err != eerepository.ErrAdminEmailTaken {
		t.Fatalf("ChangeEmail(taken) error = %v", err)
	}
	retry, err := users.RetryBillingEmailSync(ctx, actor, customer.ID, "retry")
	if err != nil || len(retry) != 2 {
		t.Fatalf("RetryBillingEmailSync() = %v, %v", retry, err)
	}
	audit, err := directory.ListAuditEvents(ctx, eerepository.AdminAuditFilter{TargetType: "user", TargetID: customer.ID}, "", 10)
	if err != nil || len(audit.Data) != 3 || audit.Data[0].Action != AdminActionBillingEmailSync {
		t.Fatalf("audit = %+v, %v", audit, err)
	}

	// Directory reads with uuid parameters.
	if org, err := directory.GetOrganization(ctx, orgID); err != nil || org.MemberCount != 1 || org.StripeCustomerID == nil {
		t.Fatalf("GetOrganization() = %+v, %v", org, err)
	}
	if ws, err := directory.GetWorkspace(ctx, wsID); err != nil || ws.Plan == nil || len(ws.Members) != 1 {
		t.Fatalf("GetWorkspace() = %+v, %v", ws, err)
	}
	if page, err := directory.ListWorkspaces(ctx, strings.ToLower(key), "", 10); err != nil || len(page.Data) != 1 {
		t.Fatalf("ListWorkspaces(key) = %+v, %v", page, err)
	}

	// Revocation against timestamptz: an admin session issued before it dies.
	sessions := NewAdminSessionService(repository.NewUserRepository(db), auth.NewJWTManager("test-secret"), adminTestTOTPKey, nil)
	session, err := sessions.SignIn(ctx, operator.Email, adminTestPassword, totpCode(t, secret))
	if err != nil {
		t.Fatalf("SignIn() error = %v", err)
	}
	if _, _, err := sessions.Authenticate(ctx, session.AccessToken); err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}
	if err := db.Exec(`UPDATE users SET sessions_revoked_at = ? WHERE id = ?`, time.Now().Add(2*time.Second), operator.ID).Error; err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if _, _, err := sessions.Authenticate(ctx, session.AccessToken); err != ErrAdminSessionInvalid {
		t.Fatalf("Authenticate(revoked) error = %v", err)
	}
	if err := users.ResetTwoFactor(ctx, actor, customer.ID, "lost phone"); err != nil {
		t.Fatalf("ResetTwoFactor() error = %v", err)
	}
}

// TestImpersonationCodeIsSingleUseUnderConcurrencyPostgres races many exchanges
// of one code on real Postgres; exactly one may win.
func TestImpersonationCodeIsSingleUseUnderConcurrencyPostgres(t *testing.T) {
	dsn := os.Getenv("SUPPORT_OPS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SUPPORT_OPS_TEST_DATABASE_URL to a disposable PostgreSQL database migrated with the ee build to run this test")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	suffix := uuid.NewString()[:8]
	operator, _ := createAdminTestUser(t, db, adminTestUser{email: "race-ops-" + suffix + "@helpin.test", admin: true, totp: true})
	customer, _ := createAdminTestUser(t, db, adminTestUser{email: "race-" + suffix + "@customer.test"})
	t.Cleanup(func() {
		db.Exec(`DELETE FROM impersonation_sessions WHERE actor_user_id = ?`, operator.ID)
		db.Exec(`DELETE FROM admin_audit_events WHERE actor_user_id = ?`, operator.ID)
		db.Exec(`DELETE FROM users WHERE id IN (?, ?)`, operator.ID, customer.ID)
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	svc := NewAdminImpersonationService(eerepository.NewAdminRepository(db), repository.NewUserRepository(db), auth.NewJWTManager("test-secret"), "https://app.helpin.test", nil)
	start, err := svc.Start(ctx, AdminActor{UserID: operator.ID, Email: operator.Email}, customer.ID, "race test", 0)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	code := start.AppURL[strings.Index(start.AppURL, "code=")+5:]

	const racers = 12
	results := make(chan error, racers)
	for i := 0; i < racers; i++ {
		go func() {
			_, err := svc.Exchange(ctx, code)
			results <- err
		}()
	}
	wins := 0
	for i := 0; i < racers; i++ {
		switch err := <-results; {
		case err == nil:
			wins++
		case err != ErrImpersonationInvalid:
			t.Errorf("unexpected exchange error: %v", err)
		}
	}
	if wins != 1 {
		t.Fatalf("%d exchanges of one code succeeded, want exactly 1", wins)
	}

	// Suspension and the support role on the real schema.
	users := NewAdminUserService(eerepository.NewAdminRepository(db), &fakeAdminAuth{}, nil, nil, nil)
	if err := users.Suspend(ctx, AdminActor{UserID: operator.ID, Email: operator.Email}, customer.ID, "abuse"); err != nil {
		t.Fatalf("Suspend() error = %v", err)
	}
	if stored := reloadUser(t, db, customer.ID); stored.SuspendedAt == nil || stored.SessionsRevokedAt == nil {
		t.Fatalf("suspend did not take: %+v", stored)
	}
	if page, err := users.SearchUsers(ctx, suffix, "suspended", "", 10); err != nil || len(page.Data) != 1 || page.Data[0].ID != customer.ID {
		t.Fatalf("suspended filter = %+v, %v", page, err)
	}
	if _, err := svc.Start(ctx, AdminActor{UserID: operator.ID, Email: operator.Email}, customer.ID, "x", 0); err != ErrAdminUserSuspended {
		t.Fatalf("Start(suspended) error = %v", err)
	}
	if err := users.ResetTwoFactor(ctx, AdminActor{UserID: customer.ID}, operator.ID, "x"); err != ErrAdminProtectedUser {
		t.Fatalf("2FA reset of a platform admin: %v", err)
	}
	// The operator's own ID written in upper case is still the operator.
	if err := users.RevokeSessions(ctx, AdminActor{UserID: operator.ID}, strings.ToUpper(operator.ID), "x"); err != ErrAdminSelfAction {
		t.Fatalf("self action with an uppercase id: %v", err)
	}
}

func TestAdminParallelEmailChangesPostgres(t *testing.T) {
	dsn := os.Getenv("SUPPORT_OPS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable migrated PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	suffix := uuid.NewString()
	user, _ := createAdminTestUser(t, db, adminTestUser{email: suffix + "@old.test"})
	defer db.Exec("DELETE FROM users WHERE id = ?", user.ID)
	defer db.Exec("DELETE FROM admin_audit_events WHERE target_id = ?", user.ID)
	actor := AdminActor{UserID: uuid.NewString(), Email: "ops@example.test"}
	svc := NewAdminUserService(eerepository.NewAdminRepository(db), nil, nil, nil, nil)
	ready := make(chan struct{})
	done := make(chan error, 2)
	ctx := t.Context()
	for _, domain := range []string{"first.test", "second.test"} {
		go func() {
			<-ready
			_, err := svc.ChangeEmail(ctx, actor, user.ID, AdminEmailChangeRequest{Email: suffix + "@" + domain, Reason: "address change", MarkVerified: true})
			done <- err
		}()
	}
	close(ready)
	for range 2 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	events, err := svc.repo.ListAuditEvents(ctx, eerepository.AdminAuditFilter{TargetID: user.ID, Action: AdminActionEmailChange}, nil, 10)
	if err != nil || len(events) != 2 {
		t.Fatalf("email history: %v, %v", events, err)
	}
	if emailChangeFrom(&events[1]) != user.Email || emailChangeFrom(&events[0]) != events[1].Changes["email"].(map[string]any)["to"] {
		t.Fatalf("broken email history: %v", events)
	}
}
