package repository

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/google/uuid"
	appcrypto "github.com/helpin-ai/helpin/server/internal/crypto"
	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm"
)

const aliasEnvelope = "event-alias:v1:"

func aliasAAD(a *model.WorkspaceEventProjectAlias) []byte {
	return []byte(aliasEnvelope + a.WorkspaceID + ":" + a.ID)
}

// ProtectCredentials performs the initial offline conversion. Use a coordinated cutover
// from releases that interpreted secret_key as plaintext. Only the API has
// access to these keys. No plaintext passes through SQL migration scripts.
func (r *SupportInboxInstallationRepository) ProtectCredentials(ctx context.Context, totp, webhook, legacy []byte) error {
	return r.migrateCredentials(ctx, totp, webhook, legacy, nil, credentialCutover)
}

type credentialOperation int

const (
	credentialStartup credentialOperation = iota
	credentialPreview
	credentialCutover
	credentialRewrap
)

// VerifyCredentialProtection refuses to initialize an unconverted database.
// An ordinary rolling deployment must not change the credential format while
// older API or capture instances may still be serving traffic.
func (r *SupportInboxInstallationRepository) VerifyCredentialProtection(ctx context.Context, totp, webhook []byte) error {
	return r.migrateCredentials(ctx, totp, webhook, nil, nil, credentialStartup)
}

// PreviewCredentialProtection exercises the entire conversion but never commits.
// Use only against a restore or with all writers stopped.
func (r *SupportInboxInstallationRepository) PreviewCredentialProtection(ctx context.Context, totp, webhook, legacy []byte) error {
	return r.migrateCredentials(ctx, totp, webhook, legacy, nil, credentialPreview)
}

// RewrapCredentials is an offline operation. Only this explicit command may
// supply previous encryption keys. It never accepts a plaintext installation.
func (r *SupportInboxInstallationRepository) RewrapCredentials(ctx context.Context, totp, webhook, oldWidget, oldTOTP, oldWebhook []byte) error {
	previous := map[string][]byte{"widget": oldWidget, "totp": oldTOTP, "webhook": oldWebhook}
	for _, key := range previous {
		if len(key) != 32 {
			return errors.New("all three previous encryption keys are required")
		}
	}
	if bytes.Equal(r.key, oldWidget) && bytes.Equal(totp, oldTOTP) && bytes.Equal(webhook, oldWebhook) {
		return errors.New("no credential encryption keys have changed")
	}
	return r.migrateCredentials(ctx, totp, webhook, nil, previous, credentialRewrap)
}

func (r *SupportInboxInstallationRepository) migrateCredentials(ctx context.Context, totp, webhook, legacy []byte, previous map[string][]byte, operation credentialOperation) error {
	if len(r.key) != 32 || len(r.otpKey) != 32 || len(totp) != 32 || len(webhook) != 32 {
		return errWidgetCredentials
	}
	previewComplete := errors.New("credential preview complete")
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if tx.Dialector.Name() == "postgres" {
			if err := tx.Exec("SELECT pg_advisory_xact_lock(1862043521)").Error; err != nil {
				return err
			}
		}
		var checks []model.CredentialProtection
		if err := tx.Find(&checks).Error; err != nil {
			return err
		}
		if len(checks) == 0 && operation == credentialStartup {
			return errors.New("credential cutover pending: drain old instances and run the offline protect-credentials command")
		}
		keys := map[string][]byte{"widget": r.key, "totp": totp, "webhook": webhook}
		verifying := keys
		oldWidget, oldTOTP, oldWebhook := []byte(nil), legacy, legacy
		if previous != nil {
			verifying = previous
			oldWidget, oldTOTP, oldWebhook = previous["widget"], previous["totp"], previous["webhook"]
		}
		if len(checks) > 0 || previous != nil {
			if len(checks) != len(keys) {
				return errors.New("incomplete credential migration")
			}
			for _, check := range checks {
				raw, err := appcrypto.DecryptStringWithAAD(check.KeyCheck, verifying[check.Purpose], []byte("credential-check:v1:"+check.Purpose))
				if err != nil || raw != "ok" {
					return errors.New("credential encryption key does not match the database")
				}
			}
			if operation == credentialStartup || operation == credentialCutover {
				return nil
			}
			if operation == credentialPreview {
				// Already converted. Require authenticated envelopes and the
				// current keys, with no legacy fallback, for the full check.
				oldWidget, oldTOTP, oldWebhook = r.key, nil, nil
			}
		}
		if tx.Dialector.Name() == "postgres" {
			if err := tx.Exec("LOCK TABLE support_widget_installations, workspace_event_project_aliases, users, webhook_endpoints IN SHARE ROW EXCLUSIVE MODE NOWAIT").Error; err != nil {
				return errors.New("credential tables must be idle during migration")
			}
		}
		if err := protectInstallations(tx, r, oldWidget); err != nil {
			return err
		}
		if err := protectAliases(tx, r.key, oldWidget); err != nil {
			return err
		}
		if err := protectTwoFactor(tx, totp, oldTOTP); err != nil {
			return err
		}
		if err := protectWebhooks(tx, webhook, oldWebhook); err != nil {
			return err
		}
		for purpose, key := range keys {
			sealed, err := appcrypto.EncryptStringWithAAD("ok", key, []byte("credential-check:v1:"+purpose))
			if err != nil {
				return err
			}
			if err := tx.Save(&model.CredentialProtection{Purpose: purpose, KeyCheck: sealed}).Error; err != nil {
				return err
			}
		}
		if operation == credentialPreview {
			return previewComplete
		}
		return nil
	})
	if err == previewComplete {
		return nil
	}
	return err
}

func protectInstallations(tx *gorm.DB, r *SupportInboxInstallationRepository, oldWidget []byte) error {
	reader := r
	if oldWidget != nil {
		reader = &SupportInboxInstallationRepository{key: oldWidget}
	}
	var rows []model.SupportWidgetInstallation
	return tx.Select("id", "workspace_id", "widget_key", "secret_key").FindInBatches(&rows, 250, func(_ *gorm.DB, _ int) error {
		for i := range rows {
			row := &rows[i]
			if strings.HasPrefix(row.CredentialCiphertext, widgetEnvelope) {
				if _, err := reader.openInstallation(row); err != nil {
					return err
				}
				if oldWidget != nil && !bytes.Equal(oldWidget, r.key) {
					if err := r.sealInstallation(row); err != nil {
						return err
					}
					if err := tx.Model(row).UpdateColumn("secret_key", row.CredentialCiphertext).Error; err != nil {
						return err
					}
				}
				continue
			}
			if oldWidget != nil {
				return errWidgetCredentials
			}
			old := row.CredentialCiphertext
			if b, err := hex.DecodeString(old); err != nil || len(b) != 32 {
				return errors.New("unrecognized widget credential format")
			}
			row.SecretKey = old
			row.Credentials = model.WidgetCredentialState{LegacyShared: true, Issued: true, EventHash: EventFingerprint(old)}
			if err := r.sealInstallation(row); err != nil {
				return err
			}
			// Legacy installations can outlive their workspace, but aliases require one.
			var workspaceExists, aliasExists bool
			if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM workspaces WHERE id = ?),
				EXISTS (SELECT 1 FROM workspace_event_project_aliases
					WHERE workspace_id = ? AND project_id = (SELECT secret_key FROM support_widget_installations WHERE id = ?))`,
				row.WorkspaceID, row.WorkspaceID, row.ID).Row().Scan(&workspaceExists, &aliasExists); err != nil {
				return err
			}
			if !workspaceExists {
				if err := tx.Model(row).UpdateColumn("active", false).Error; err != nil {
					return err
				}
			} else if !aliasExists {
				alias := model.WorkspaceEventProjectAlias{ID: uuid.NewString(), WorkspaceID: row.WorkspaceID, Source: "legacy_server_secret"}
				sealed, err := appcrypto.EncryptStringWithAAD(old, r.key, aliasAAD(&alias))
				if err != nil {
					return err
				}
				alias.ProjectID = aliasEnvelope + sealed
				if err := tx.Create(&alias).Error; err != nil {
					return err
				}
			}
			if err := tx.Model(row).UpdateColumn("secret_key", row.CredentialCiphertext).Error; err != nil {
				return err
			}
		}
		return nil
	}).Error
}

func protectAliases(tx *gorm.DB, key, oldWidget []byte) error {
	reader := key
	if oldWidget != nil {
		reader = oldWidget
	}
	var rows []model.WorkspaceEventProjectAlias
	return tx.Where("source IN ?", []string{"legacy_server_secret", "retired_server_secret"}).FindInBatches(&rows, 250, func(_ *gorm.DB, _ int) error {
		for i := range rows {
			row := &rows[i]
			project := row.ProjectID
			if encoded, ok := strings.CutPrefix(project, aliasEnvelope); ok {
				raw, err := appcrypto.DecryptStringWithAAD(encoded, reader, aliasAAD(row))
				if err != nil {
					return errWidgetCredentials
				}
				if bytes.Equal(reader, key) {
					continue
				}
				project = raw
			} else if oldWidget != nil {
				return errWidgetCredentials
			}
			sealed, err := appcrypto.EncryptStringWithAAD(project, key, aliasAAD(row))
			if err != nil {
				return err
			}
			if err := tx.Model(row).UpdateColumn("project_id", aliasEnvelope+sealed).Error; err != nil {
				return err
			}
		}
		return nil
	}).Error
}

// rewrap uses the previous CRM fallback only during migration, never during requests.
func rewrap(value string, key, old, aad []byte) (string, error) {
	if value == "" {
		return "", nil
	}
	if _, err := appcrypto.DecryptStringWithAAD(value, key, aad); err == nil {
		return value, nil
	}
	raw, err := appcrypto.DecryptStringWithAAD(value, old, aad)
	if err != nil {
		return "", errors.New("stored credential cannot be opened with the configured or previous key")
	}
	return appcrypto.EncryptStringWithAAD(raw, key, aad)
}

func protectTwoFactor(tx *gorm.DB, key, old []byte) error {
	var rows []model.User
	return tx.Select("id", "totp_secret_encrypted", "recovery_codes_encrypted").Where("totp_secret_encrypted IS NOT NULL OR recovery_codes_encrypted IS NOT NULL").FindInBatches(&rows, 250, func(_ *gorm.DB, _ int) error {
		for i := range rows {
			u := &rows[i]
			updates := map[string]any{}
			for field, value := range map[string]*string{"totp_secret_encrypted": u.TOTPSecretEncrypted, "recovery_codes_encrypted": u.RecoveryCodesEncrypted} {
				if value == nil {
					continue
				}
				next, err := rewrap(*value, key, old, nil)
				if err != nil {
					return err
				}
				if next != *value {
					updates[field] = next
				}
			}
			if len(updates) > 0 {
				if err := tx.Model(u).UpdateColumns(updates).Error; err != nil {
					return err
				}
			}
		}
		return nil
	}).Error
}

func protectWebhooks(tx *gorm.DB, key, old []byte) error {
	var rows []model.WebhookEndpoint
	return tx.Select("id", "encrypted_secret").FindInBatches(&rows, 250, func(_ *gorm.DB, _ int) error {
		for i := range rows {
			e := &rows[i]
			next, err := rewrap(e.EncryptedSecret, key, old, []byte("webhook-secret:"+e.ID))
			if err != nil {
				return err
			}
			if next != e.EncryptedSecret {
				if err := tx.Model(e).UpdateColumn("encrypted_secret", next).Error; err != nil {
					return err
				}
			}
		}
		return nil
	}).Error
}
