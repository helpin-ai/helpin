package config

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"testing"
)

func TestIndependentCredentialKeys(t *testing.T) {
	var first string
	for _, name := range []string{"JWT_SECRET", "INTERNAL_API_SECRET", "CRM_ENCRYPTION_KEY", "AI_CONNECTION_ENCRYPTION_KEY", "GIT_OAUTH_ENCRYPTION_KEY", "WIDGET_SECRET_ENCRYPTION_KEY", "WIDGET_OTP_SECRET", "WEBHOOK_ENCRYPTION_KEY", "TOTP_ENCRYPTION_KEY", "EVENTS_INTERNAL_API_SECRET"} {
		var b [32]byte
		if _, err := rand.Read(b[:]); err != nil {
			t.Fatal(err)
		}
		value := hex.EncodeToString(b[:])
		if name == "WIDGET_SECRET_ENCRYPTION_KEY" {
			first = value
		}
		t.Setenv(name, value)
	}
	if err := ValidateAPIKeys(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", strings.Repeat("a", 64), strings.ToUpper(first), "change-me"} {
		t.Setenv("TOTP_ENCRYPTION_KEY", bad)
		if err := ValidateAPIKeys(); err == nil {
			t.Fatal("missing, weak or reused key accepted")
		}
	}
}

func TestBackgroundConfigDoesNotUseSessionKey(t *testing.T) {
	setRequiredConfigEnv(t)
	for _, value := range []string{"", "should-never-be-used-by-a-worker-0123456789"} {
		t.Setenv("JWT_SECRET", value)
		cfg, err := LoadWorker()
		if err != nil || cfg.JWTSecret != "" {
			t.Fatal("worker should not load JWT signing key")
		}
	}
}
