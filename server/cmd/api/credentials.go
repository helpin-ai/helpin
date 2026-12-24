package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/helpin-ai/helpin/server/internal/config"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

// Offline commands share the exact key validation and database connection
// used by the API. They never start listeners or background consumers.
func runCredentialCommand(ctx context.Context, command string, store *repository.SupportInboxInstallationRepository, cfg *config.Config) error {
	totp, hook := resolveTOTPEncryptionKey(cfg), resolveWebhookEncryptionKey(cfg)
	switch command {
	case "check-credentials", "protect-credentials":
		legacy, err := decodeOptionalAES256HexKey(cfg.CRMEncryptionKey)
		if err != nil {
			return errors.New("invalid CRM encryption key for credential migration")
		}
		if command == "check-credentials" {
			if err := store.PreviewCredentialProtection(ctx, totp, hook, legacy); err != nil {
				return err
			}
			slog.Info("credential checks passed, no changes committed")
			return nil
		}
		if err := store.ProtectCredentials(ctx, totp, hook, legacy); err != nil {
			return err
		}
		slog.Info("credential protection ready")
	case "rewrap-credentials":
		var previous [][]byte
		for _, name := range []string{"PREVIOUS_WIDGET_SECRET_ENCRYPTION_KEY", "PREVIOUS_TOTP_ENCRYPTION_KEY", "PREVIOUS_WEBHOOK_ENCRYPTION_KEY"} {
			key, err := decodeOptionalAES256HexKey(os.Getenv(name))
			if err != nil || len(key) != 32 {
				return fmt.Errorf("missing or invalid %s", name)
			}
			previous = append(previous, key)
		}
		if err := store.RewrapCredentials(ctx, totp, hook, previous[0], previous[1], previous[2]); err != nil {
			return err
		}
		slog.Info("credential re-encryption completed")
	default:
		return errors.New("unknown API command")
	}
	return nil
}
