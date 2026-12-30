package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	appcrypto "github.com/helpin-ai/helpin/server/internal/crypto"
	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const widgetEnvelope = "widget:v1:"

var errWidgetCredentials = errors.New("widget credentials unavailable")

func widgetKeyFromEnvironment(name string) []byte {
	b, err := hex.DecodeString(strings.TrimSpace(os.Getenv(name)))
	if err != nil || len(b) != 32 {
		return nil
	}
	return b
}

// OTPKey supplies a dedicated server-only MAC key, independent of any customer's signing credential.
func (r *SupportInboxInstallationRepository) OTPKey() string { return string(r.otpKey) }

func widgetAAD(inst *model.SupportWidgetInstallation) []byte {
	return []byte(widgetEnvelope + inst.WorkspaceID + ":" + inst.WidgetKey)
}

func (r *SupportInboxInstallationRepository) sealInstallation(inst *model.SupportWidgetInstallation) error {
	if inst.SecretKey == "" || inst.WorkspaceID == "" || inst.WidgetKey == "" {
		return errWidgetCredentials
	}
	inst.Credentials.Signing = inst.SecretKey
	raw, err := json.Marshal(inst.Credentials)
	if err != nil {
		return errWidgetCredentials
	}
	sealed, err := appcrypto.EncryptStringWithAAD(string(raw), r.key, widgetAAD(inst))
	if err != nil {
		return errWidgetCredentials
	}
	inst.CredentialCiphertext = widgetEnvelope + sealed
	return nil
}

func (r *SupportInboxInstallationRepository) openInstallation(inst *model.SupportWidgetInstallation) (*model.SupportWidgetInstallation, error) {
	encoded, ok := strings.CutPrefix(inst.CredentialCiphertext, widgetEnvelope)
	if !ok {
		// Metadata-only callers must never interpret an unmigrated row as a signing key.
		inst.CredentialCiphertext = ""
		return inst, nil
	}
	if len(r.key) == 0 {
		return nil, errWidgetCredentials
	}
	raw, err := appcrypto.DecryptStringWithAAD(encoded, r.key, widgetAAD(inst))
	if err != nil || json.Unmarshal([]byte(raw), &inst.Credentials) != nil || inst.Credentials.Signing == "" {
		return nil, errWidgetCredentials
	}
	inst.SecretKey = inst.Credentials.Signing
	return inst, nil
}

// EventFingerprint is a one-way lookup value for a random 256-bit bearer credential.
func EventFingerprint(secret string) string {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:])
}

// LockCurrentIdentity serializes accepting a signature with emergency revocation.
// The original proof must still correspond to the same credential generation.
func (r *SupportInboxInstallationRepository) LockCurrentIdentity(tx *gorm.DB, inst *model.SupportWidgetInstallation) error {
	var current model.SupportWidgetInstallation
	if err := tx.Clauses(clause.Locking{Strength: "SHARE"}).Select("id", "secret_key").Where("workspace_id = ? AND active = ?", inst.WorkspaceID, true).Take(&current).Error; err != nil || current.CredentialCiphertext != inst.CredentialCiphertext || inst.SecretKey == "" {
		return errWidgetCredentials
	}
	return nil
}

// RotateWidgetCredential accepts only signing, events, or public-key regeneration.
// An immediate rotation invalidates every previous version of the affected key.
func (r *SupportInboxInstallationRepository) RotateWidgetCredential(ctx context.Context, workspace, actor, kind, secret, public string, overlap bool) (int64, error) {
	if strings.TrimSpace(actor) == "" || workspace == "" || secret == "" {
		return 0, errWidgetCredentials
	}
	var until int64
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var inst model.SupportWidgetInstallation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("workspace_id = ?", workspace).Take(&inst).Error; err != nil {
			return err
		}
		if _, err := r.openInstallation(&inst); err != nil || inst.SecretKey == "" {
			return errWidgetCredentials
		}
		now := time.Now().UTC()
		state := &inst.Credentials
		if overlap {
			until = now.Add(24 * time.Hour).Unix()
		}
		auditKind := model.CredentialAuditSigningSecretRotated
		switch kind {
		case "events":
			auditKind = "event_key"
			state.PreviousEventHash = ""
			if overlap && state.EventHash != "" {
				state.PreviousEventHash = state.EventHash
			} else {
				until = 0
			}
			state.EventHash = EventFingerprint(secret)
			state.EventUntil = until
			// Keep track of a legacy key during overlap so emergency signing
			// rotation can also remove its event authority.
			state.LegacyShared = state.LegacyShared && until != 0 && state.PreviousEventHash == EventFingerprint(inst.SecretKey)
		case "signing", "public":
			if kind == "public" {
				if public == "" || overlap {
					return errWidgetCredentials
				}
				alias := model.WorkspaceEventProjectAlias{WorkspaceID: workspace, ProjectID: inst.WidgetKey, Source: "retired_widget_key", ValidFrom: &inst.CreatedAt, ValidTo: &now}
				if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&alias).Error; err != nil {
					return err
				}
				inst.WidgetKey = public
			}
			state.PreviousSigning = ""
			if overlap && state.Issued {
				state.PreviousSigning = inst.SecretKey
			} else {
				until = 0
			}
			state.SigningUntil = until
			// A legacy shared credential must lose both privileges together.
			if state.LegacyShared {
				if state.EventHash == EventFingerprint(inst.SecretKey) {
					state.PreviousEventHash = state.EventHash
					state.EventHash = ""
					state.EventUntil = until
				}
				if until == 0 {
					state.PreviousEventHash = ""
					state.EventUntil = 0
					state.LegacyShared = false
				}
			}
			inst.SecretKey = secret
			state.Issued = kind != "public"
			if !overlap {
				if err := tx.Model(&model.SupportWidgetSession{}).Where("workspace_id = ? AND identity_method = ? AND revoked_at IS NULL", workspace, model.IdentityMethodSignedWidget).UpdateColumn("revoked_at", now).Error; err != nil {
					return err
				}
			}
		default:
			return errWidgetCredentials
		}
		if err := r.sealInstallation(&inst); err != nil {
			return err
		}
		if err := tx.Model(&inst).Updates(map[string]any{"secret_key": inst.CredentialCiphertext, "widget_key": inst.WidgetKey}).Error; err != nil {
			return err
		}
		if until > 0 {
			auditKind += "_overlap"
		}
		return tx.Create(&model.SupportCredentialRotationAudit{WorkspaceID: workspace, InstallationID: inst.ID, ActorUserID: actor, RotationKind: auditKind}).Error
	})
	if err != nil {
		return 0, fmt.Errorf("rotate widget credential: %w", err)
	}
	return until, nil
}
