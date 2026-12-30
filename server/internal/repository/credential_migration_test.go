package repository

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"

	appcrypto "github.com/helpin-ai/helpin/server/internal/crypto"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestProtectCredentialsAtomicCutover(t *testing.T) {
	t.Run("SQLite", func(t *testing.T) { checkCredentialCutover(t, sqlite.Open(":memory:")) })
	t.Run("PostgreSQL", func(t *testing.T) {
		dsn := os.Getenv("CREDENTIAL_TEST_POSTGRES_DSN")
		if dsn == "" {
			t.Skip("set CREDENTIAL_TEST_POSTGRES_DSN to an isolated test database")
		}
		checkCredentialCutover(t, postgres.Open(dsn))
	})
}

func checkCredentialCutover(t *testing.T, dialect gorm.Dialector) {
	t.Setenv("WIDGET_SECRET_ENCRYPTION_KEY", strings.Repeat("12", 32))
	t.Setenv("WIDGET_OTP_SECRET", strings.Repeat("34", 32))
	db, err := gorm.Open(dialect, &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	conn.SetMaxOpenConns(1)
	exec := func(q string, args ...any) {
		t.Helper()
		q = strings.ReplaceAll(q, "DATETIME", "TIMESTAMP")
		if err := db.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	if db.Dialector.Name() == "postgres" {
		exec("SET search_path = pg_temp")
	} else {
		exec("PRAGMA foreign_keys=ON")
	}
	sql, err := os.ReadFile("../dbmigrate/sql/20261224210000000000_credential_protection.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(strings.Replace(string(sql), "CREATE TABLE", "CREATE TEMP TABLE", 1))
	exec("CREATE TEMP TABLE support_widget_installations (id TEXT PRIMARY KEY, workspace_id TEXT, widget_key TEXT, secret_key TEXT, active BOOLEAN)")
	exec("CREATE TEMP TABLE workspaces (id TEXT PRIMARY KEY)")
	exec("INSERT INTO workspaces VALUES ('ws')")
	exec("CREATE TEMP TABLE workspace_event_project_aliases (id TEXT PRIMARY KEY, workspace_id TEXT REFERENCES workspaces(id), project_id TEXT UNIQUE, source TEXT, valid_from DATETIME,valid_to DATETIME,created_at DATETIME)")
	exec("CREATE TEMP TABLE users (id TEXT PRIMARY KEY, totp_secret_encrypted TEXT,recovery_codes_encrypted TEXT)")
	exec("CREATE TEMP TABLE webhook_endpoints (id TEXT PRIMARY KEY, encrypted_secret TEXT)")
	old := strings.Repeat("ab", 32)
	exec("INSERT INTO support_widget_installations VALUES ('one','ws','widget',?,true)", old)
	orphanKey := strings.Repeat("cd", 32)
	exec("INSERT INTO support_widget_installations VALUES ('two','deleted','orphan',?,true)", orphanKey)
	exec("INSERT INTO workspace_event_project_aliases (id,workspace_id,project_id,source) VALUES ('alias','ws','historical','retired_server_secret')")
	legacy, totp, hook := bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32), bytes.Repeat([]byte{3}, 32)
	seal := func(value string, aad []byte) string {
		v, err := appcrypto.EncryptStringWithAAD(value, legacy, aad)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	exec("INSERT INTO users VALUES ('user',?,?)", seal("mfa", nil), seal("recovery", nil))
	aad := []byte("webhook-secret:hook")
	exec("INSERT INTO webhook_endpoints VALUES ('hook',?)", seal("webhook", aad))
	read := func(q string) string {
		t.Helper()
		var v string
		if err := db.Raw(q).Scan(&v).Error; err != nil {
			t.Fatal(err)
		}
		return v
	}
	r := NewSupportInboxInstallationRepository(db)
	if err := r.VerifyCredentialProtection(t.Context(), totp, hook); err == nil {
		t.Fatal("normal startup accepted unconverted data")
	}
	if err := r.PreviewCredentialProtection(t.Context(), totp, hook, legacy); err != nil {
		t.Fatal(err)
	}
	if read("SELECT secret_key FROM support_widget_installations WHERE id='two' AND active") != orphanKey {
		t.Fatal("preview changed the orphaned installation")
	}
	if read("SELECT secret_key FROM support_widget_installations WHERE id='one'") != old || read("SELECT COUNT(*) FROM credential_protection_state") != "0" {
		t.Fatal("preview or startup committed data")
	}
	if err := r.ProtectCredentials(t.Context(), totp, hook, nil); err == nil {
		t.Fatal("missing legacy key accepted")
	}
	if read("SELECT secret_key FROM support_widget_installations WHERE id='one'") != old || read("SELECT project_id FROM workspace_event_project_aliases WHERE id='alias'") != "historical" || read("SELECT COUNT(*) FROM credential_protection_state") != "0" {
		t.Fatal("partial migration")
	}
	if err := r.ProtectCredentials(t.Context(), totp, hook, legacy); err != nil {
		t.Fatal(err)
	}
	if err := r.VerifyCredentialProtection(t.Context(), totp, hook); err != nil {
		t.Fatal(err)
	}
	if err := r.PreviewCredentialProtection(t.Context(), totp, hook, legacy); err != nil {
		t.Fatal(err)
	}
	stored := read("SELECT secret_key FROM support_widget_installations WHERE id='one'")
	if !strings.HasPrefix(stored, widgetEnvelope) || read("SELECT COUNT(*) FROM workspace_event_project_aliases WHERE project_id NOT LIKE 'event-alias:v1:%'") != "0" {
		t.Fatal("plaintext remains")
	}
	inst, err := r.GetByWorkspace(t.Context(), "ws")
	if err != nil || inst == nil || !inst.Active || inst.SecretKey != old || !inst.Credentials.LegacyShared || inst.Credentials.EventHash != EventFingerprint(old) {
		t.Fatal("legacy widget unavailable")
	}
	orphan, err := r.GetByWorkspace(t.Context(), "deleted")
	if err != nil || orphan == nil || orphan.Active || orphan.SecretKey != orphanKey {
		t.Fatal("orphaned installation must be disabled and its credential recoverable")
	}
	if read("SELECT COUNT(*) FROM workspace_event_project_aliases WHERE workspace_id='deleted'") != "0" {
		t.Fatal("created an alias for a missing workspace")
	}
	aliases, err := NewEventProjectRepository(db).ResolveProjectSet(t.Context(), "ws")
	if err != nil || len(aliases) != 3 || !slices.Contains(aliases, "historical") || !slices.Contains(aliases, old) {
		t.Fatal("legacy event lookup lost")
	}
	for _, check := range []struct {
		q, want  string
		key, aad []byte
	}{
		{"SELECT totp_secret_encrypted FROM users", "mfa", totp, nil}, {"SELECT recovery_codes_encrypted FROM users", "recovery", totp, nil}, {"SELECT encrypted_secret FROM webhook_endpoints", "webhook", hook, aad},
	} {
		out, err := appcrypto.DecryptStringWithAAD(read(check.q), check.key, check.aad)
		if err != nil || out != check.want {
			t.Fatal("rewrap failed")
		}
		if _, err := appcrypto.DecryptStringWithAAD(read(check.q), legacy, check.aad); err == nil {
			t.Fatal("legacy key still usable")
		}
	}
	if err := r.ProtectCredentials(t.Context(), totp, hook, nil); err != nil || stored != read("SELECT secret_key FROM support_widget_installations WHERE id='one'") {
		t.Fatal("restart changed data")
	}
	if err := r.ProtectCredentials(t.Context(), hook, totp, nil); err == nil {
		t.Fatal("wrong keys accepted")
	}
	t.Setenv("WIDGET_SECRET_ENCRYPTION_KEY", strings.Repeat("56", 32))
	next := NewSupportInboxInstallationRepository(db)
	newTOTP, newHook := bytes.Repeat([]byte{4}, 32), bytes.Repeat([]byte{5}, 32)
	if err := next.RewrapCredentials(t.Context(), newTOTP, newHook, r.key, hook, totp); err == nil {
		t.Fatal("wrong previous keys accepted")
	}
	if err := next.RewrapCredentials(t.Context(), newTOTP, newHook, r.key, totp, hook); err != nil {
		t.Fatal(err)
	}
	if err := next.ProtectCredentials(t.Context(), newTOTP, newHook, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := r.GetByWorkspace(t.Context(), "ws"); err == nil {
		t.Fatal("old encryption key still works")
	}
	migrated, err := next.GetByWorkspace(t.Context(), "ws")
	if err != nil || migrated.SecretKey != old {
		t.Fatal("re-encryption changed signing credential")
	}
	aliases, err = NewEventProjectRepository(db).ResolveProjectSet(t.Context(), "ws")
	if err != nil || !slices.Contains(aliases, old) {
		t.Fatal("lost historical aliases after key change")
	}
	if value, err := appcrypto.DecryptString(read("SELECT recovery_codes_encrypted FROM users"), newTOTP); err != nil || value != "recovery" {
		t.Fatal("lost recovery codes")
	}
	if value, err := appcrypto.DecryptStringWithAAD(read("SELECT encrypted_secret FROM webhook_endpoints"), newHook, aad); err != nil || value != "webhook" {
		t.Fatal("lost webhook")
	}
	r = next
	exec("UPDATE support_widget_installations SET widget_key='different'")
	if err := r.PreviewCredentialProtection(t.Context(), newTOTP, newHook, nil); err == nil {
		t.Fatal("full preview missed invalid binding")
	}
	if _, err := r.GetByWorkspace(t.Context(), "ws"); err == nil {
		t.Fatal("wrong credential binding accepted")
	}
}
