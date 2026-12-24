package config

import (
	"encoding/hex"
	"fmt"
	"os"
	"strings"
)

// ValidateAPIKeys runs only in the API process. Workers should never receive
// widget, webhook or user authentication encryption keys.
func ValidateAPIKeys() error {
	used := map[string]string{}
	for _, name := range []string{
		"JWT_SECRET", "INTERNAL_API_SECRET", "CRM_ENCRYPTION_KEY", "AI_CONNECTION_ENCRYPTION_KEY",
		"GIT_OAUTH_ENCRYPTION_KEY", "CHANNEL_ENCRYPTION_KEY", "PM_IMPORT_ENCRYPTION_KEY",
		"EXTERNAL_A2A_ENCRYPTION_KEY", "EXTERNAL_MCP_ENCRYPTION_KEY",
		"WIDGET_SECRET_ENCRYPTION_KEY", "WIDGET_OTP_SECRET", "WEBHOOK_ENCRYPTION_KEY",
		"TOTP_ENCRYPTION_KEY", "EVENTS_INTERNAL_API_SECRET",
	} {
		value := strings.TrimSpace(os.Getenv(name))
		required := name == "WIDGET_SECRET_ENCRYPTION_KEY" || name == "WIDGET_OTP_SECRET" ||
			name == "TOTP_ENCRYPTION_KEY" || name == "WEBHOOK_ENCRYPTION_KEY"
		if required {
			decoded, err := hex.DecodeString(value)
			if err != nil || len(decoded) != 32 || !strongSecret(value) {
				return fmt.Errorf("%s must be an independent 32-byte random key in hexadecimal", name)
			}
		}
		if name == "EVENTS_INTERNAL_API_SECRET" && value != "" && !strongSecret(value) {
			return fmt.Errorf("%s must be a random secret of at least 32 bytes", name)
		}
		if value == "" {
			continue
		}
		canonical := strings.ToLower(value)
		if other, found := used[canonical]; found && (required || name == "EVENTS_INTERNAL_API_SECRET" || other == "JWT_SECRET") {
			return fmt.Errorf("%s must differ from %s", name, other)
		}
		used[canonical] = name
	}
	return nil
}

// Size and placeholder checks catch common mistakes. Generate keys with a CSPRNG.
func strongSecret(value string) bool {
	if len(value) < 32 || strings.TrimSpace(value) != value {
		return false
	}
	for _, prefix := range []string{"change-this", "changeme", "replace-me", "your-secret", "your-jwt", "change-me"} {
		if strings.HasPrefix(strings.ToLower(value), prefix) {
			return false
		}
	}
	seen := map[byte]bool{}
	for i := range value {
		seen[value[i]] = true
	}
	return len(seen) >= 8
}
