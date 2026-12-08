//go:build ee

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestMeetingNotetakerNamePolicy(t *testing.T) {
	tests := []struct {
		name      string
		plan      string
		savedName string
		legacy    bool
		locked    bool
	}{
		{name: "new starter", plan: model.BillingPlanStarter, locked: true},
		{name: "existing founder with default", plan: model.BillingPlanFounder, savedName: model.DefaultMeetingBotName, locked: true},
		{name: "existing custom name before rollout", plan: model.BillingPlanStarter, savedName: "Original assistant", legacy: true},
		{name: "legacy workspace that reset to default", plan: model.BillingPlanFounder, savedName: model.DefaultMeetingBotName, legacy: true},
		{name: "growth", plan: model.BillingPlanGrowth},
		{name: "downgraded after rollout", plan: model.BillingPlanStarter, savedName: "Paid assistant", locked: true},
		{name: "community without an edition policy"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			db := setupMeetingLifecycleDB(t)
			repo, meeting := createMeetingLifecycleFixture(t, db, model.CRMMeetingStatusScheduled)
			provider := &fakeMeetingProvider{name: model.CRMMeetingProviderRecall, captureID: "bot"}
			svc := NewCRMMeetingService(repo, nil, nil, provider)
			if tt.plan != "" {
				createEntitlementBillingTables(t, db)
				if err := db.Exec("ALTER TABLE crm_meeting_settings ADD COLUMN legacy_custom_notetaker_name BOOLEAN NOT NULL DEFAULT false").Error; err != nil {
					t.Fatal(err)
				}
				svc.SetEntitlementService(seedEntitlementBilling(t, db, meeting.WorkspaceID, tt.plan, model.BillingStatusActive))
			}
			if tt.savedName != "" {
				if err := db.Exec("INSERT INTO crm_meeting_settings (workspace_id, bot_name, legacy_custom_notetaker_name) VALUES (?, ?, ?)", meeting.WorkspaceID, tt.savedName, tt.legacy).Error; err != nil {
					t.Fatal(err)
				}
			}
			settings, err := svc.GetSettings(ctx, meeting.WorkspaceID)
			if err != nil || settings.BotNameLocked != tt.locked {
				t.Fatalf("settings = %+v, err = %v", settings, err)
			}
			newName := "Team notes"
			_, err = svc.UpdateSettings(ctx, meeting.WorkspaceID, model.UpdateCRMMeetingSettingsRequest{BotName: &newName})
			var denied *EntitlementError
			if (tt.locked && !errors.As(err, &denied)) || (!tt.locked && err != nil) {
				t.Fatalf("rename error = %v, locked = %v", err, tt.locked)
			}
			want := newName
			if tt.locked {
				want = model.DefaultMeetingBotName
			}
			mode := "external"
			settings, err = svc.UpdateSettings(ctx, meeting.WorkspaceID, model.UpdateCRMMeetingSettingsRequest{AutoJoinMode: &mode})
			if err != nil || settings.BotName != want || settings.AutoJoinMode != mode {
				t.Fatalf("unrelated update = %+v, err = %v", settings, err)
			}
			if _, err := svc.StartCapture(ctx, meeting.WorkspaceID, meeting.ID, "launch"); err != nil {
				t.Fatal(err)
			}
			if provider.startedBotName != want {
				t.Errorf("provider got %q, want %q", provider.startedBotName, want)
			}
		})
	}
}
