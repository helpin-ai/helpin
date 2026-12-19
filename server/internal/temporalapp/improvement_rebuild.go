package temporalapp

import (
	"context"
	"errors"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

const ImprovementRebuildActivity = "CoverageAnalysisActivities.RebuildImprovements"

type ImprovementRebuildInput struct {
	WorkspaceID string
	ID          string
	Generation  int
}

func (a *CoverageAnalysisActivities) RebuildImprovements(ctx context.Context, input ImprovementRebuildInput) (bool, error) {
	analyzer, ok := a.analyzer.(interface {
		RebuildImprovementBatch(context.Context, ImprovementRebuildInput) (bool, error)
	})
	if !ok || input.WorkspaceID == "" || input.ID == "" || input.Generation < 1 {
		return false, errors.New("invalid improvement rebuild")
	}
	defer startCoverageAnalysisHeartbeat(ctx, input.WorkspaceID)()
	return analyzer.RebuildImprovementBatch(ctx, input)
}

// Database checkpoints outlive worker restarts and workflow continuations.
// A temporarily unavailable database must not strand an active preview.
func ImprovementRebuildWorkflow(ctx workflow.Context, input ImprovementRebuildInput) error {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 45 * time.Minute, HeartbeatTimeout: CoverageAnalysisHeartbeatTimeout,
		RetryPolicy: &temporal.RetryPolicy{InitialInterval: 10 * time.Second, MaximumInterval: 5 * time.Minute},
	})
	for i := 0; i < 100; i++ {
		var done bool
		if err := workflow.ExecuteActivity(ctx, ImprovementRebuildActivity, input).Get(ctx, &done); err != nil {
			return err
		}
		if done {
			return nil
		}
	}
	return workflow.NewContinueAsNewError(ctx, ImprovementRebuildWorkflow, input)
}
