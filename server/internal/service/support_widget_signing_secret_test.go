package service

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"gorm.io/gorm"
)

func newSigningSecretTestService(t *testing.T) (*SupportInboxService, *gorm.DB, *model.SupportWidgetInstallation) {
	t.Helper()
	db := newTestDB(t)
	mustExec(t, db, `CREATE TABLE IF NOT EXISTS workspace_event_project_aliases (
		id TEXT PRIMARY KEY DEFAULT (lower(hex(randomblob(16)))),
		workspace_id TEXT NOT NULL,
		project_id TEXT NOT NULL UNIQUE,
		source TEXT NOT NULL,
		valid_from DATETIME,
		valid_to DATETIME,
		created_at DATETIME
	)`)
	mustExec(t, db, `CREATE TABLE IF NOT EXISTS support_credential_rotation_audits (
		id TEXT PRIMARY KEY DEFAULT (lower(hex(randomblob(16)))),
		workspace_id TEXT NOT NULL,
		installation_id TEXT NOT NULL,
		actor_user_id TEXT NOT NULL,
		rotation_kind TEXT NOT NULL,
		created_at DATETIME
	)`)
	seedWorkspace(t, db, "ws-signing", "Signing", "signing", "user-owner")
	svc := &SupportInboxService{installationRepo: repository.NewSupportInboxInstallationRepository(db)}
	inst, _, err := svc.GetInstallation(context.Background(), "ws-signing")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(inst.SecretKey) == "" {
		t.Fatal("new installation has no signing secret")
	}
	return svc, db, inst
}

func captureSlog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &buf
}

func auditKinds(t *testing.T, db *gorm.DB) []string {
	t.Helper()
	var kinds []string
	if err := db.Raw(`SELECT rotation_kind FROM support_credential_rotation_audits WHERE workspace_id = ? AND actor_user_id = ? ORDER BY rowid`, "ws-signing", "user-admin").Scan(&kinds).Error; err != nil {
		t.Fatal(err)
	}
	return kinds
}

func TestWidgetSecretRequiresActorAndIsEncrypted(t *testing.T) {
	svc, db, inst := newSigningSecretTestService(t)
	if _, err := svc.RotateWidgetCredential(t.Context(), "ws-signing", "", "signing", false); err == nil {
		t.Fatal("missing actor")
	}
	var stored string
	if err := db.Raw("SELECT secret_key FROM support_widget_installations WHERE id = ?", inst.ID).Scan(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored == "" || strings.Contains(stored, inst.SecretKey) {
		t.Fatal("signing secret not encrypted")
	}
	if inst.Credentials.EventHash != "" {
		t.Fatal("new installations must not share credentials")
	}
}

func TestRotateWidgetSecretReplacesSecretWithoutLoggingIt(t *testing.T) {
	svc, db, inst := newSigningSecretTestService(t)
	logs := captureSlog(t)
	ctx := context.Background()

	response, err := svc.RotateWidgetCredential(ctx, "ws-signing", "user-admin", "signing", false)
	if err != nil {
		t.Fatal(err)
	}
	rotated := response.SecretKey
	if rotated == "" || rotated == inst.SecretKey {
		t.Fatal("rotation did not produce a new secret")
	}
	after, _, err := svc.GetInstallation(ctx, "ws-signing")
	if err != nil {
		t.Fatal(err)
	}
	if after.SecretKey != rotated {
		t.Fatal("rotation did not persist")
	}
	if after.WidgetKey != inst.WidgetKey {
		t.Fatal("rotating the signing secret changed the public widget key")
	}
	want := []string{model.CredentialAuditSigningSecretRotated}
	if got := auditKinds(t, db); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("audit kinds = %v, want %v", got, want)
	}
	for _, secret := range []string{inst.SecretKey, rotated} {
		if strings.Contains(logs.String(), secret) {
			t.Fatal("signing secret leaked into logs")
		}
	}
}

func TestRegenerateWidgetKeyAuditsSigningSecretRotation(t *testing.T) {
	svc, db, inst := newSigningSecretTestService(t)
	logs := captureSlog(t)
	regenerated, _, err := svc.RegenerateWidgetKey(context.Background(), "ws-signing", "user-admin")
	if err != nil {
		t.Fatal(err)
	}
	if regenerated.SecretKey == inst.SecretKey || regenerated.WidgetKey == inst.WidgetKey {
		t.Fatal("regeneration did not replace both keys")
	}
	if got := auditKinds(t, db); len(got) != 1 || got[0] != model.CredentialAuditSigningSecretRotated {
		t.Fatalf("audit kinds = %v", got)
	}
	if strings.Contains(logs.String(), regenerated.SecretKey) || strings.Contains(logs.String(), inst.SecretKey) {
		t.Fatal("signing secret leaked into logs")
	}
}
func TestIndependentWidgetCredentialsAndRevocation(t *testing.T) {
	svc, db, inst := newSigningSecretTestService(t)
	ctx := t.Context()
	rotate := func(kind string, overlap bool) string {
		t.Helper()
		got, err := svc.RotateWidgetCredential(ctx, inst.WorkspaceID, "user-admin", kind, overlap)
		if err != nil {
			t.Fatal(err)
		}
		return got.SecretKey
	}
	first := rotate("signing", false)
	events := rotate("events", false)
	check := func(secret string, want bool) {
		t.Helper()
		_, err := svc.VerifyEventCredentials(ctx, EventCredentialCheck{InstallationID: inst.ID, WorkspaceID: inst.WorkspaceID, WidgetKey: inst.WidgetKey, EventHash: repository.EventFingerprint(secret)})
		if (err == nil) != want {
			t.Fatalf("event credential acceptance should be %t", want)
		}
	}
	check(first, false)
	check(events, true)
	dbsession := repository.NewSupportInboxSessionRepository(db)
	if err := db.Exec("INSERT INTO support_widget_sessions (workspace_id,session_token,identity_method,expires_at) VALUES (?,?,?,?)", inst.WorkspaceID, "signed", model.IdentityMethodSignedWidget, time.Now().Add(time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	stale, err := dbsession.GetByToken(ctx, "signed")
	if err != nil || stale == nil {
		t.Fatal("missing session")
	}
	current := rotate("signing", true)
	lookup := func() *model.SupportWidgetInstallation {
		row, err := svc.installationRepo.GetByWorkspace(ctx, inst.WorkspaceID)
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	proof := func(secret string, when time.Time, want bool) {
		t.Helper()
		row := lookup()
		signer := *row
		signer.SecretKey = secret
		identity := model.WidgetIdentityPayload{Email: "buyer@example.com"}
		identity.IdentityVerification = signWidgetIdentityForTest(t, &signer, identity, when, when.Add(time.Minute))
		result, err := verifyWidgetIdentity(row, identity, when)
		// Enforced installations reject invalid proofs. Report-only installations
		// accept the visitor as untrusted.
		enforced := row.IdentityVerificationMode == model.IdentityVerificationModeEnforced
		if (err != nil) != (!want && enforced) || (result.trust == model.IdentityTrustVerified) != want {
			t.Fatalf("signed identity acceptance should be %t", want)
		}
	}
	now := time.Now()
	proof(first, now, true)
	proof(first, now.Add(25*time.Hour), false)
	proof(current, now, true)
	proof(events, now, false)
	if err := svc.installationRepo.LockCurrentIdentity(db, inst); err == nil {
		t.Fatal("stale installation accepted")
	}
	next := rotate("signing", false)
	proof(first, now, false)
	proof(current, now, false)
	proof(next, now, true)
	check(events, true)
	if err := dbsession.Update(ctx, stale); err == nil {
		t.Fatal("stale write restored a revoked session")
	}
	var count int64
	if err := db.Model(&model.SupportWidgetSession{}).Where("session_token=? AND revoked_at IS NOT NULL", "signed").Count(&count).Error; err != nil || count != 1 {
		t.Fatal("session still active")
	}
	during := rotate("events", true)
	check(events, true)
	check(during, true)
	after := rotate("events", false)
	check(events, false)
	check(during, false)
	check(after, true)
	proof(next, now, true)
	mustExec(t, db, "DROP TABLE support_credential_rotation_audits")
	if _, err := svc.RotateWidgetCredential(ctx, inst.WorkspaceID, "user-admin", "signing", false); err == nil {
		t.Fatal("unaudited rotation accepted")
	}
	proof(next, now, true)
}
