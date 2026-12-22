package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	enums "go.temporal.io/api/enums/v1"
	failurepb "go.temporal.io/api/failure/v1"
	"go.temporal.io/api/serviceerror"
	workflowpb "go.temporal.io/api/workflow/v1"
	tclient "go.temporal.io/sdk/client"
)

const coverageRunErrorMaxLen = 300

// coverageRunState is what the Coverage page needs to explain a manual
// reassessment: its status, the attempt in progress, and why it failed.
type coverageRunState struct {
	Status  string
	Attempt int32
	Error   string
}

func coverageReanalysisWorkflowID(workspaceID string) string {
	return "coverage-reanalysis-" + workspaceID
}

func (s *SupportCoverageV2Service) reanalysisState(ctx context.Context, workspaceID string) (coverageRunState, error) {
	if s.temporal == nil {
		return coverageRunState{Status: "unavailable"}, nil
	}
	workflowID := coverageReanalysisWorkflowID(workspaceID)
	description, err := s.temporal.DescribeWorkflowExecution(ctx, workflowID, "")
	var notFound *serviceerror.NotFound
	if errors.As(err, &notFound) {
		return coverageRunState{}, nil
	}
	if err != nil {
		return coverageRunState{}, err
	}
	if description == nil || description.WorkflowExecutionInfo == nil {
		return coverageRunState{Status: "unavailable"}, nil
	}
	info := description.WorkflowExecutionInfo
	switch info.Status {
	case enums.WORKFLOW_EXECUTION_STATUS_RUNNING:
		return pendingCoverageRunState(description.PendingActivities), nil
	case enums.WORKFLOW_EXECUTION_STATUS_FAILED, enums.WORKFLOW_EXECUTION_STATUS_TIMED_OUT,
		enums.WORKFLOW_EXECUTION_STATUS_TERMINATED, enums.WORKFLOW_EXECUTION_STATUS_CANCELED:
		return coverageRunState{Status: "failed", Error: s.coverageRunCloseReason(ctx, workflowID, info)}, nil
	default:
		return coverageRunState{}, nil
	}
}

func pendingCoverageRunState(pending []*workflowpb.PendingActivityInfo) coverageRunState {
	for _, activity := range pending {
		if activity == nil {
			continue
		}
		state := coverageRunState{Status: "queued", Attempt: activity.GetAttempt()}
		if activity.GetState() == enums.PENDING_ACTIVITY_STATE_STARTED {
			state.Status = "running"
		}
		if activity.GetAttempt() > 1 && activity.GetLastFailure() != nil {
			if state.Status == "queued" {
				state.Status = "retrying"
			}
			state.Error = coverageFailureMessage(activity.GetLastFailure())
		}
		return state
	}
	return coverageRunState{Status: "queued"}
}

// coverageRunCloseReason reads the close event of a finished reassessment so
// the page can show why it stopped without anyone opening Temporal.
func (s *SupportCoverageV2Service) coverageRunCloseReason(ctx context.Context, workflowID string, info *workflowpb.WorkflowExecutionInfo) string {
	switch info.Status {
	case enums.WORKFLOW_EXECUTION_STATUS_TIMED_OUT:
		return "The analysis ran out of time."
	case enums.WORKFLOW_EXECUTION_STATUS_CANCELED:
		return "The analysis was cancelled."
	}
	runID := ""
	if info.GetExecution() != nil {
		runID = info.GetExecution().GetRunId()
	}
	events := s.temporal.GetWorkflowHistory(ctx, workflowID, runID, false, enums.HISTORY_EVENT_FILTER_TYPE_CLOSE_EVENT)
	for events != nil && events.HasNext() {
		event, err := events.Next()
		if err != nil {
			slog.WarnContext(ctx, "coverage reanalysis close event unavailable", "workflow_id", workflowID, "error", err)
			return ""
		}
		if failed := event.GetWorkflowExecutionFailedEventAttributes(); failed != nil {
			return coverageFailureMessage(failed.GetFailure())
		}
		if terminated := event.GetWorkflowExecutionTerminatedEventAttributes(); terminated != nil {
			if reason := strings.TrimSpace(terminated.GetReason()); reason != "" {
				return truncateCoverageRunError("The analysis was stopped: " + reason)
			}
			return "The analysis was stopped."
		}
	}
	return ""
}

// coverageFailureMessage returns the innermost failure message, which is the
// application error rather than Temporal's activity wrapper.
func coverageFailureMessage(failure *failurepb.Failure) string {
	message := ""
	for current := failure; current != nil; current = current.GetCause() {
		if info := current.GetTimeoutFailureInfo(); info != nil {
			if info.GetTimeoutType() == enums.TIMEOUT_TYPE_HEARTBEAT {
				return "The analysis worker stopped responding."
			}
			return "The analysis ran out of time."
		}
		if text := strings.TrimSpace(current.GetMessage()); text != "" {
			message = text
		}
	}
	return truncateCoverageRunError(message)
}

func truncateCoverageRunError(message string) string {
	runes := []rune(message)
	if len(runes) <= coverageRunErrorMaxLen {
		return message
	}
	return strings.TrimSpace(string(runes[:coverageRunErrorMaxLen])) + "…"
}

// coverageScheduleState describes the automatic analysis cron: whether it
// exists and, while it waits, when its next run starts.
type coverageScheduleState struct {
	Status    string
	NextRunAt *time.Time
}

// scheduleState reports whether the automatic analysis cron exists. A missing
// cron otherwise looks identical to a quiet workspace. Between runs, Temporal
// holds the next cron run with a start delay, so its execution time is when
// the next analysis begins; it is in the past while a run is in progress.
func (s *SupportCoverageV2Service) scheduleState(ctx context.Context) coverageScheduleState {
	return coverageAnalysisSchedule(ctx, s.temporal)
}

func coverageAnalysisSchedule(ctx context.Context, client tclient.Client) coverageScheduleState {
	if client == nil {
		return coverageScheduleState{}
	}
	description, err := client.DescribeWorkflowExecution(ctx, coverageAnalysisWorkflowID, "")
	var notFound *serviceerror.NotFound
	if errors.As(err, &notFound) {
		return coverageScheduleState{Status: "missing"}
	}
	if err != nil {
		slog.WarnContext(ctx, "coverage analysis schedule unavailable", "error", err)
		return coverageScheduleState{}
	}
	info := description.GetWorkflowExecutionInfo()
	switch info.GetStatus() {
	case enums.WORKFLOW_EXECUTION_STATUS_TERMINATED, enums.WORKFLOW_EXECUTION_STATUS_CANCELED:
		return coverageScheduleState{Status: "stopped"}
	case enums.WORKFLOW_EXECUTION_STATUS_FAILED, enums.WORKFLOW_EXECUTION_STATUS_TIMED_OUT, enums.WORKFLOW_EXECUTION_STATUS_COMPLETED:
		return coverageScheduleState{Status: "missing"}
	case enums.WORKFLOW_EXECUTION_STATUS_RUNNING:
		// Cron runs waiting for their start time are also reported as running.
	default:
		return coverageScheduleState{}
	}
	state := coverageScheduleState{Status: "scheduled"}
	if info.GetExecutionTime() != nil {
		if next := info.GetExecutionTime().AsTime().UTC(); next.After(time.Now()) {
			state.NextRunAt = &next
			return state
		} else if time.Since(next) >= 12*time.Hour {
			// A full check interval has elapsed without scheduling the next run.
			return coverageScheduleState{Status: "delayed"}
		}
	}
	// A registered cron may still be waiting for an automation worker.
	// Use the workflow task's actual wait, never the age of the last batch:
	// a quiet workspace can legitimately go days without one.
	task := description.GetPendingWorkflowTask()
	if task.GetState() == enums.PENDING_WORKFLOW_TASK_STATE_SCHEDULED &&
		task.GetScheduledTime() != nil && time.Since(task.GetScheduledTime().AsTime()) >= 15*time.Minute {
		return coverageScheduleState{Status: "delayed"}
	}
	return state
}

// MaintainDailyAnalysis repairs a missed API bootstrap or a lost cron. Only
// automation workers run it. A failed read or an operator stop must never
// trigger another start. Concurrent workers share one Temporal workflow ID.
func (s *SupportCoverageDailyAnalyzer) MaintainDailyAnalysis(ctx context.Context) {
	if s == nil || s.temporalClient == nil {
		return
	}
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for ctx.Err() == nil {
		check, cancel := context.WithTimeout(ctx, 10*time.Second)
		if coverageAnalysisSchedule(check, s.temporalClient).Status == "missing" {
			if err := s.EnsureDailyAnalysis(check); err != nil {
				slog.ErrorContext(ctx, "failed to restore coverage analysis schedule", "error", err)
			} else {
				slog.InfoContext(ctx, "ensured coverage analysis schedule")
			}
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
