package service

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// EventCredentialCheck contains only the identity fields required to check
// signed events. Capture keeps the event body and never needs signing keys.
type EventCredentialCheck struct {
	InstallationID string                        `json:"installation_id"`
	WidgetKey      string                        `json:"widget_key"`
	WorkspaceID    string                        `json:"workspace_id"`
	EventHash      string                        `json:"event_hash"`
	Identities     []model.WidgetIdentityPayload `json:"identities"`
}

func widgetEventHashes(inst *model.SupportWidgetInstallation, now time.Time) []string {
	state := inst.Credentials
	hashes := make([]string, 0, 2)
	if state.EventHash != "" {
		hashes = append(hashes, state.EventHash)
	}
	if state.PreviousEventHash != "" && now.Unix() < state.EventUntil {
		hashes = append(hashes, state.PreviousEventHash)
	}
	return hashes
}

// ErrEventCredentialsDenied distinguishes rejection from a temporary storage failure.
var ErrEventCredentialsDenied = errors.New("event credentials unavailable")

// VerifyEventCredentials checks a batch against the current installation,
// even when capture's local routing snapshot still has a retired credential.
func (s *SupportInboxService) VerifyEventCredentials(ctx context.Context, req EventCredentialCheck) ([]bool, error) {
	inst, err := s.installationRepo.GetByID(ctx, req.InstallationID)
	if err != nil {
		return nil, err
	}
	if inst == nil || inst.WidgetKey != req.WidgetKey || inst.WorkspaceID != req.WorkspaceID || inst.SecretKey == "" {
		return nil, ErrEventCredentialsDenied
	}
	now := time.Now().UTC()
	if req.EventHash != "" {
		for _, hash := range widgetEventHashes(inst, now) {
			if subtle.ConstantTimeCompare([]byte(hash), []byte(req.EventHash)) == 1 {
				return []bool{}, nil
			}
		}
		return nil, ErrEventCredentialsDenied
	}
	verified := make([]bool, len(req.Identities))
	for i, identity := range req.Identities {
		provenance, err := verifyWidgetIdentity(inst, identity, now)
		verified[i] = err == nil && provenance.trust == model.IdentityTrustVerified
	}
	return verified, nil
}

// Send only non-sensitive metadata to other active support administrators.
func (s *SupportInboxService) credentialChanged(ctx context.Context, workspace, actor, id, title string) {
	slog.InfoContext(ctx, "support credential changed", "workspace_id", workspace, "actor_user_id", actor, "resource_id", id, "action", title)
	if s == nil || s.notificationService == nil || s.workspaceRepo == nil {
		return
	}
	ids, err := s.workspaceRepo.ListActiveUserIDsByRoles(ctx, workspace, []string{model.RoleOwner, model.RoleAdmin})
	if err != nil {
		slog.ErrorContext(ctx, "load credential alert recipients", "workspace_id", workspace, "error", err)
		return
	}
	s.notificationService.notifyRecipients(ctx, model.NotificationEventInput{
		WorkspaceID: workspace, ActorID: actor, EntityID: id, EntityType: "support_credential", EventType: "support.credential_changed",
		Title: title, Body: "If you did not expect this change, review your support settings and contact the workspace owner.",
		Priority: "high", SkipEmailDelivery: true,
	}, ids...)
}
