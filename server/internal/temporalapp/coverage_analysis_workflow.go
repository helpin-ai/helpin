package temporalapp

import (
	"context"
	"fmt"
	"time"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

const (
	CoverageDailyAnalysisWorkflowType      = "CoverageDailyAnalysisWorkflow"
	CoverageWorkspaceAnalysisWorkflowType  = "CoverageWorkspaceAnalysisWorkflow"
	CoverageListAnalysisWorkspacesActivity = "CoverageAnalysisActivities.ListWorkspacesActivity"
	// CoverageListWorkspacePageActivity lists one page for the current scheduled window.
	CoverageListWorkspacePageActivity        = "CoverageAnalysisActivities.ListWorkspacePageActivity"
	CoverageRunWorkspaceAnalysisActivityName = "CoverageAnalysisActivities.RunWorkspaceAnalysisActivity"

	CoverageAnalysisMaxWorkspaceChildren = 10

	// CoverageWorkspaceAnalysisTimeout bounds one workspace analysis attempt.
	CoverageWorkspaceAnalysisTimeout = 3 * time.Hour
	// CoverageAnalysisHeartbeatTimeout is how long Temporal waits for a
	// heartbeat before retrying the attempt on another worker.
	CoverageAnalysisHeartbeatTimeout = 2 * time.Minute

	coverageAnalysisHeartbeatInterval = 30 * time.Second
)

type CoverageWorkspaceAnalysisInput struct {
	WorkspaceID string    `json:"workspace_id"`
	Reanalyze   bool      `json:"reanalyze,omitempty"`
	RequestID   string    `json:"request_id,omitempty"`
	WindowStart time.Time `json:"window_start"`
	WindowEnd   time.Time `json:"window_end"`
}

// CoverageWorkspacePage advances by the last scanned workspace, including opt-outs.
type CoverageWorkspacePage struct {
	IDs  []string `json:"ids"`
	Next string   `json:"next,omitempty"`
}

type coverageDailyAnalyzer interface {
	ListWorkspacesForDailyAnalysis(ctx context.Context) ([]string, error)
	ListCoverageWorkspacePage(ctx context.Context, end time.Time, after string) (CoverageWorkspacePage, error)
	RunWorkspaceDailyAnalysis(ctx context.Context, workspaceID string, windowStart, windowEnd time.Time) error
}

type CoverageAnalysisActivities struct {
	analyzer coverageDailyAnalyzer
}

func NewCoverageAnalysisActivities(analyzer coverageDailyAnalyzer) *CoverageAnalysisActivities {
	return &CoverageAnalysisActivities{analyzer: analyzer}
}

func (a *CoverageAnalysisActivities) ListWorkspacesActivity(ctx context.Context) ([]string, error) {
	activity.GetLogger(ctx).Info("listing workspaces for coverage daily analysis")
	return a.analyzer.ListWorkspacesForDailyAnalysis(ctx)
}

// ListWorkspacePageActivity keeps the eligibility cutoff fixed across pages and retries.
func (a *CoverageAnalysisActivities) ListWorkspacePageActivity(ctx context.Context, end time.Time, after string) (CoverageWorkspacePage, error) {
	return a.analyzer.ListCoverageWorkspacePage(ctx, end, after)
}

func (a *CoverageAnalysisActivities) RunWorkspaceAnalysisActivity(ctx context.Context, input CoverageWorkspaceAnalysisInput) error {
	activity.GetLogger(ctx).Info("running workspace coverage daily analysis", "workspace_id", input.WorkspaceID)
	activity.RecordHeartbeat(ctx, input.WorkspaceID, "started")
	// A workspace run can take far longer than one heartbeat window. Keep
	// heartbeating while it works so a lost worker is detected in minutes and
	// the retry resumes from the attempts already recorded.
	stopHeartbeat := startCoverageAnalysisHeartbeat(ctx, input.WorkspaceID)
	defer stopHeartbeat()
	if input.Reanalyze {
		analyzer, ok := a.analyzer.(interface {
			RunWorkspaceReanalysis(context.Context, string, time.Time, time.Time, string) error
		})
		if !ok || input.RequestID == "" {
			return fmt.Errorf("coverage reanalysis is not configured")
		}
		return analyzer.RunWorkspaceReanalysis(ctx, input.WorkspaceID, input.WindowStart, input.WindowEnd, input.RequestID)
	}
	return a.analyzer.RunWorkspaceDailyAnalysis(ctx, input.WorkspaceID, input.WindowStart, input.WindowEnd)
}

func CoverageDailyAnalysisWorkflow(ctx workflow.Context) error {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 30 * time.Second,
		RetryPolicy:         &temporal.RetryPolicy{MaximumAttempts: 3},
	})

	if workflow.GetVersion(ctx, "coverage-workspace-pages", workflow.DefaultVersion, 1) == workflow.DefaultVersion {
		// In-flight runs have the original single activity in their history.
		var ids []string
		if err := workflow.ExecuteActivity(ctx, CoverageListAnalysisWorkspacesActivity).Get(ctx, &ids); err != nil {
			return err
		}
		return CoverageAnalysisPageWorkflow(ctx, ids, workflow.Now(ctx).UTC())
	}
	windowEnd := workflow.Now(ctx).UTC()
	for after := ""; ; {
		var page CoverageWorkspacePage
		if err := workflow.ExecuteActivity(ctx, CoverageListWorkspacePageActivity, windowEnd, after).Get(ctx, &page); err != nil {
			return err
		}
		if page.Next == "" {
			return CoverageAnalysisPageWorkflow(ctx, page.IDs, windowEnd)
		}
		if page.Next <= after {
			return fmt.Errorf("coverage workspace cursor did not advance")
		}
		// Isolate full pages in their own histories. Wait for one page to
		// finish before starting another to preserve the concurrency limit.
		if len(page.IDs) > 0 {
			if err := workflow.ExecuteChildWorkflow(ctx, CoverageAnalysisPageWorkflow, page.IDs, windowEnd).Get(ctx, nil); err != nil {
				return err
			}
		}
		after = page.Next
	}
}

// CoverageAnalysisPageWorkflow runs a bounded set of workspace analyses for one window.
func CoverageAnalysisPageWorkflow(ctx workflow.Context, workspaceIDs []string, windowEnd time.Time) error {
	windowStart := windowEnd.Add(-12 * time.Hour)
	selector := workflow.NewSelector(ctx)
	inflight := 0
	for _, workspaceID := range workspaceIDs {
		if inflight >= CoverageAnalysisMaxWorkspaceChildren {
			selector.Select(ctx)
			inflight--
		}
		input := CoverageWorkspaceAnalysisInput{
			WorkspaceID: workspaceID,
			WindowStart: windowStart,
			WindowEnd:   windowEnd,
		}
		childCtx := workflow.WithChildOptions(ctx, workflow.ChildWorkflowOptions{
			WorkflowID: fmt.Sprintf("coverage-analysis-ws-%s-%d", workspaceID, windowEnd.Unix()),
		})
		future := workflow.ExecuteChildWorkflow(childCtx, CoverageWorkspaceAnalysisWorkflowType, input)
		selector.AddFuture(future, func(f workflow.Future) {
			if err := f.Get(ctx, nil); err != nil {
				workflow.GetLogger(ctx).Error("coverage workspace child failed", "error", err)
			}
		})
		inflight++
	}
	for inflight > 0 {
		selector.Select(ctx)
		inflight--
	}
	return nil
}

func CoverageWorkspaceAnalysisWorkflow(ctx workflow.Context, input CoverageWorkspaceAnalysisInput) error {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		// A 30-day reassessment covers hundreds of conversations, each with
		// several model calls. The heartbeat, not this ceiling, detects a lost
		// worker.
		StartToCloseTimeout: CoverageWorkspaceAnalysisTimeout,
		HeartbeatTimeout:    CoverageAnalysisHeartbeatTimeout,
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval:    30 * time.Second,
			BackoffCoefficient: 2,
			MaximumAttempts:    3,
		},
	})
	return workflow.ExecuteActivity(ctx, CoverageRunWorkspaceAnalysisActivityName, input).Get(ctx, nil)
}

// startCoverageAnalysisHeartbeat records a heartbeat until the returned stop
// function is called or the activity context ends.
func startCoverageAnalysisHeartbeat(ctx context.Context, workspaceID string) func() {
	done := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		ticker := time.NewTicker(coverageAnalysisHeartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				activity.RecordHeartbeat(ctx, workspaceID, "analyzing")
			}
		}
	}()
	return func() {
		close(done)
		<-finished
	}
}
