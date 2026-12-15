//go:build ee

package repository

import (
	"context"
	"errors"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestUpdateOpenAIUsageControls(t *testing.T) {
	const (
		strict = model.AIUsageEnforcementStrict
		extra  = model.AIUsageEnforcementExtra
		soft   = model.AIUsageEnforcementSoft
	)
	for _, tt := range []struct {
		name          string
		mode          string
		allowance     int64
		wantAllowance int64
		wantWrites    int64
	}{
		{name: "unchanged", mode: strict, allowance: 100, wantAllowance: 100},
		{name: "downgrade", mode: strict, allowance: 80, wantAllowance: 100},
		{name: "upgrade", mode: strict, allowance: 200, wantAllowance: 200, wantWrites: 1},
		{name: "enable extra", mode: extra, allowance: 100, wantAllowance: 100, wantWrites: 1},
		{name: "toggle on downgrade", mode: extra, allowance: 80, wantAllowance: 100, wantWrites: 1},
		{name: "toggle on upgrade", mode: soft, allowance: 200, wantAllowance: 200, wantWrites: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			db := setupAIUsageRepository(t, strict, 100).db
			repo := NewBillingRepository(db)
			ctx := t.Context()
			period, err := repo.GetOpenAIUsagePeriod(ctx, "ws")
			if err != nil || period == nil {
				t.Fatalf("get initial period: %v, %v", period, err)
			}
			// The SQLite fixture uses one connection, so total_changes includes every write.
			changes := func() int64 {
				t.Helper()
				var n int64
				if err := db.Raw("SELECT total_changes()").Scan(&n).Error; err != nil {
					t.Fatal(err)
				}
				return n
			}
			before := changes()
			if err := repo.UpdateOpenAIUsageControls(ctx, period, tt.allowance, tt.mode); err != nil {
				t.Fatal(err)
			}
			if got := changes() - before; got != tt.wantWrites {
				t.Errorf("writes = %d, want %d", got, tt.wantWrites)
			}
			stored, err := repo.GetOpenAIUsagePeriod(ctx, "ws")
			if err != nil || stored == nil {
				t.Fatalf("reload period: %v, %v", stored, err)
			}
			for source, p := range map[string]*model.AIUsagePeriod{"summary": period, "database": stored} {
				if p.EnforcementMode != tt.mode || p.AllowanceMicrousd != tt.wantAllowance {
					t.Errorf("%s controls = %s/%d, want %s/%d", source,
						p.EnforcementMode, p.AllowanceMicrousd, tt.mode, tt.wantAllowance)
				}
			}
		})
	}
}

func TestUpdateOpenAIUsageControlsRetriesFailedWrite(t *testing.T) {
	db := setupAIUsageRepository(t, model.AIUsageEnforcementStrict, 100).db
	repo := NewBillingRepository(db)
	period, err := repo.GetOpenAIUsagePeriod(t.Context(), "ws")
	if err != nil || period == nil {
		t.Fatalf("get initial period: %v, %v", period, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := repo.UpdateOpenAIUsageControls(ctx, period, 200, model.AIUsageEnforcementExtra); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled update = %v, want context.Canceled", err)
	}

	// A failed write must not make a retry with the same period look redundant.
	if err := repo.UpdateOpenAIUsageControls(t.Context(), period, 200, model.AIUsageEnforcementExtra); err != nil {
		t.Fatal(err)
	}
	stored, err := repo.GetOpenAIUsagePeriod(t.Context(), "ws")
	if err != nil || stored == nil {
		t.Fatalf("reload period: %v, %v", stored, err)
	}
	if stored.AllowanceMicrousd != 200 || stored.EnforcementMode != model.AIUsageEnforcementExtra {
		t.Fatalf("retry did not persist controls: %+v", stored)
	}
}
