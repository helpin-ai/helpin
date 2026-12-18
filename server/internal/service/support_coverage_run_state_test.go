package service

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	commonpb "go.temporal.io/api/common/v1"
	enums "go.temporal.io/api/enums/v1"
	failurepb "go.temporal.io/api/failure/v1"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/api/serviceerror"
	workflowpb "go.temporal.io/api/workflow/v1"
	workflowservice "go.temporal.io/api/workflowservice/v1"
	tclient "go.temporal.io/sdk/client"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/temporalapp"
)

type coverageRunStateClient struct {
	tclient.Client
	executions map[string]*workflowservice.DescribeWorkflowExecutionResponse
	closeEvent *historypb.HistoryEvent
}

func (c *coverageRunStateClient) DescribeWorkflowExecution(ctx context.Context, id, runID string) (*workflowservice.DescribeWorkflowExecutionResponse, error) {
	if execution, ok := c.executions[id]; ok {
		return execution, nil
	}
	return nil, &serviceerror.NotFound{}
}

func (c *coverageRunStateClient) GetWorkflowHistory(ctx context.Context, workflowID, runID string, isLongPoll bool, filterType enums.HistoryEventFilterType) tclient.HistoryEventIterator {
	return &coverageHistoryIterator{events: []*historypb.HistoryEvent{c.closeEvent}}
}

type coverageHistoryIterator struct {
	events []*historypb.HistoryEvent
}

func (i *coverageHistoryIterator) HasNext() bool { return len(i.events) > 0 && i.events[0] != nil }

func (i *coverageHistoryIterator) Next() (*historypb.HistoryEvent, error) {
	event := i.events[0]
	i.events = i.events[1:]
	return event, nil
}

func describedCoverageRun(status enums.WorkflowExecutionStatus, pending ...*workflowpb.PendingActivityInfo) *workflowservice.DescribeWorkflowExecutionResponse {
	return &workflowservice.DescribeWorkflowExecutionResponse{
		WorkflowExecutionInfo: &workflowpb.WorkflowExecutionInfo{Status: status, Execution: &commonpb.WorkflowExecution{RunId: "run-1"}},
		PendingActivities:     pending,
	}
}

func TestCoverageReanalysisStateExplainsFailure(t *testing.T) {
	activityFailure := &failurepb.Failure{
		Message: "activity error",
		Cause:   &failurepb.Failure{Message: "coverage daily analyzer dependencies are not configured"},
	}
	client := &coverageRunStateClient{
		executions: map[string]*workflowservice.DescribeWorkflowExecutionResponse{
			"coverage-reanalysis-ws-1": describedCoverageRun(enums.WORKFLOW_EXECUTION_STATUS_FAILED),
		},
		closeEvent: &historypb.HistoryEvent{Attributes: &historypb.HistoryEvent_WorkflowExecutionFailedEventAttributes{
			WorkflowExecutionFailedEventAttributes: &historypb.WorkflowExecutionFailedEventAttributes{Failure: activityFailure},
		}},
	}
	svc := NewSupportCoverageV2Service(nil).SetTemporalClient(client)

	state, err := svc.reanalysisState(context.Background(), "ws-1")

	if err != nil {
		t.Fatal(err)
	}
	if state.Status != "failed" || state.Error != "coverage daily analyzer dependencies are not configured" {
		t.Fatalf("state = %+v", state)
	}
}

func TestCoverageReanalysisStateShowsAutomaticRetry(t *testing.T) {
	client := &coverageRunStateClient{executions: map[string]*workflowservice.DescribeWorkflowExecutionResponse{
		"coverage-reanalysis-ws-1": describedCoverageRun(enums.WORKFLOW_EXECUTION_STATUS_RUNNING, &workflowpb.PendingActivityInfo{
			State: enums.PENDING_ACTIVITY_STATE_SCHEDULED, Attempt: 2,
			LastFailure: &failurepb.Failure{Message: "heartbeat", FailureInfo: &failurepb.Failure_TimeoutFailureInfo{
				TimeoutFailureInfo: &failurepb.TimeoutFailureInfo{TimeoutType: enums.TIMEOUT_TYPE_HEARTBEAT},
			}},
		}),
	}}
	svc := NewSupportCoverageV2Service(nil).SetTemporalClient(client)

	state, err := svc.reanalysisState(context.Background(), "ws-1")

	if err != nil {
		t.Fatal(err)
	}
	if state.Status != "retrying" || state.Attempt != 2 || state.Error != "The analysis worker stopped responding." {
		t.Fatalf("state = %+v", state)
	}
}

func TestCoverageScheduleStatusReportsMissingCron(t *testing.T) {
	missing := NewSupportCoverageV2Service(nil).SetTemporalClient(&coverageRunStateClient{})
	if state := missing.scheduleState(context.Background()); state.Status != "missing" || state.NextRunAt != nil {
		t.Fatalf("schedule state = %+v, want missing", state)
	}
	scheduled := NewSupportCoverageV2Service(nil).SetTemporalClient(&coverageRunStateClient{executions: map[string]*workflowservice.DescribeWorkflowExecutionResponse{
		coverageAnalysisWorkflowID: describedCoverageRun(enums.WORKFLOW_EXECUTION_STATUS_RUNNING),
	}})
	if state := scheduled.scheduleState(context.Background()); state.Status != "scheduled" {
		t.Fatalf("schedule state = %+v, want scheduled", state)
	}
}

type coverageScheduleClient struct {
	tclient.Client
	reads       int
	startChecks []int
	starts      []tclient.StartWorkflowOptions
}

func (c *coverageScheduleClient) DescribeWorkflowExecution(ctx context.Context, id, runID string) (*workflowservice.DescribeWorkflowExecutionResponse, error) {
	c.reads++
	switch c.reads {
	case 1:
		return nil, &serviceerror.Unavailable{}
	case 2:
		return nil, &serviceerror.NotFound{}
	case 3:
		return describedCoverageRun(enums.WORKFLOW_EXECUTION_STATUS_FAILED), nil
	case 4:
		return describedCoverageRun(enums.WORKFLOW_EXECUTION_STATUS_CANCELED), nil
	case 5:
		return describedCoverageRun(enums.WORKFLOW_EXECUTION_STATUS_TERMINATED), nil
	default:
		return describedCoverageRun(enums.WORKFLOW_EXECUTION_STATUS_RUNNING), nil
	}
}

func (c *coverageScheduleClient) ExecuteWorkflow(ctx context.Context, opts tclient.StartWorkflowOptions, workflow any, args ...any) (tclient.WorkflowRun, error) {
	c.startChecks = append(c.startChecks, c.reads)
	c.starts = append(c.starts, opts)
	if len(c.starts) == 1 {
		return nil, &serviceerror.Unavailable{}
	}
	return nil, &serviceerror.WorkflowExecutionAlreadyStarted{}
}

func TestCoverageScheduleMaintenanceRecoversWithoutRevivingOperatorStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Six checks on a virtual clock. Inspect the fake only after the
		// maintenance loop returns on cancellation.
		ctx, cancel := context.WithTimeout(context.Background(), 26*time.Minute)
		defer cancel()
		client := &coverageScheduleClient{}
		analyzer := NewSupportCoverageDailyAnalyzer(nil, "", "").SetTemporalClient(client)
		analyzer.MaintainDailyAnalysis(ctx)
		if client.reads != 6 || !slices.Equal(client.startChecks, []int{2, 3}) {
			t.Fatalf("got %d checks, with start attempts at %v", client.reads, client.startChecks)
		}
		for _, opts := range client.starts {
			if opts.ID != coverageAnalysisWorkflowID || opts.TaskQueue != temporalapp.QueueAutomation || opts.CronSchedule != coverageAnalysisCronSchedule {
				t.Fatalf("wrong schedule: %+v", opts)
			}
		}
	})
}

func TestCoverageScheduleStateReportsNextRun(t *testing.T) {
	scheduleAt := func(executionTime time.Time) coverageScheduleState {
		run := describedCoverageRun(enums.WORKFLOW_EXECUTION_STATUS_RUNNING)
		run.WorkflowExecutionInfo.ExecutionTime = timestamppb.New(executionTime)
		svc := NewSupportCoverageV2Service(nil).SetTemporalClient(&coverageRunStateClient{executions: map[string]*workflowservice.DescribeWorkflowExecutionResponse{
			coverageAnalysisWorkflowID: run,
		}})
		return svc.scheduleState(context.Background())
	}

	next := time.Now().UTC().Add(5 * time.Hour).Truncate(time.Second)
	if state := scheduleAt(next); state.NextRunAt == nil || !state.NextRunAt.Equal(next) {
		t.Fatalf("waiting cron: next run = %v, want %v", state.NextRunAt, next)
	}
	if state := scheduleAt(time.Now().Add(-time.Minute)); state.Status != "scheduled" || state.NextRunAt != nil {
		t.Fatalf("running cron: state = %+v, want scheduled without a next run", state)
	}
}

func TestCoverageFailuresNeedPersonOnlyAfterRetriesRunOut(t *testing.T) {
	retrying := repository.CoverageFailureCounts{Retryable: 1}
	if coverageFailuresNeedPerson(retrying) {
		t.Fatal("failures that retry automatically should not need a person")
	}
	stuck := repository.CoverageFailureCounts{Retryable: 1, DeadLetter: 1}
	if !coverageFailuresNeedPerson(stuck) {
		t.Fatal("a failure that used all its retries needs a person")
	}
}

func TestCoveragePipelineHealthIncludesUnresolvedEarlierFailures(t *testing.T) {
	db := setupCoverageFindingUpsertTestDB(t)
	for _, query := range []string{
		`CREATE TABLE coverage_batches (id TEXT PRIMARY KEY, workspace_id TEXT, status TEXT, created_at DATETIME, completed_at DATETIME)`,
		`CREATE TABLE coverage_analysis_attempts (id TEXT PRIMARY KEY, workspace_id TEXT, batch_id TEXT, logical_work_key TEXT, source_kind TEXT, source_id TEXT, segment_id TEXT, content_hash TEXT, attempt INTEGER, status TEXT, created_at DATETIME)`,
		`INSERT INTO coverage_batches VALUES ('latest', 'ws-1', 'succeeded', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		`INSERT INTO coverage_analysis_attempts VALUES ('failure', 'ws-1', 'older', 'work', 'conversation', 'c-1', 'segment', 'hash', 1, 'dead_letter', CURRENT_TIMESTAMP)`,
	} {
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc := NewSupportCoverageV2Service(repository.NewCoverageV2Repository(db))
	health, err := svc.PipelineHealth(context.Background(), "ws-1")
	if err != nil {
		t.Fatal(err)
	}
	if health.LastCompletedAt == nil || health.Healthy || len(health.Failures) != 1 || health.FailureCounts.DeadLetter != 1 {
		t.Fatalf("unresolved earlier failure hidden: %+v", health)
	}
}

func TestCoverageScheduleReportsStalledWorker(t *testing.T) {
	run := describedCoverageRun(enums.WORKFLOW_EXECUTION_STATUS_RUNNING)
	client := &coverageRunStateClient{executions: map[string]*workflowservice.DescribeWorkflowExecutionResponse{coverageAnalysisWorkflowID: run}}
	run.WorkflowExecutionInfo.ExecutionTime = timestamppb.New(time.Now().Add(-time.Hour))
	run.PendingWorkflowTask = &workflowpb.PendingWorkflowTaskInfo{State: enums.PENDING_WORKFLOW_TASK_STATE_SCHEDULED, ScheduledTime: timestamppb.New(time.Now().Add(-16 * time.Minute))}
	check := func(want string) {
		t.Helper()
		if got := coverageAnalysisSchedule(context.Background(), client); got.Status != want {
			t.Fatalf("got %+v, want %s", got, want)
		}
	}
	check("delayed")
	run.PendingWorkflowTask.State = enums.PENDING_WORKFLOW_TASK_STATE_STARTED
	check("scheduled")
	run.PendingWorkflowTask = nil
	run.WorkflowExecutionInfo.ExecutionTime = timestamppb.New(time.Now().Add(-13 * time.Hour))
	check("delayed")
	run.WorkflowExecutionInfo.ExecutionTime = timestamppb.New(time.Now().Add(time.Hour))
	check("scheduled")
}
