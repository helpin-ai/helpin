package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/helpin-ai/helpin/server/internal/llm"
	"github.com/helpin-ai/helpin/server/internal/model"
)

const (
	coverageAnalysisAttemptLimit = 3
	coverageFlashHistoryKey      = "analysis_flash_failures"
	coverageRepairPrompt         = "\nYour previous answer was incomplete or invalid. Return one complete JSON object with every required field. Use short phrases, keep recommendations concrete, and omit commentary."
)

// The shared retry budget also covers retrieval and persistence failures.
// Luna requires two failed Flash passes on the same transcript.
type coverageFlashFailures struct {
	TranscriptHash string `json:"transcript_hash"`
	Count          int    `json:"count"`
	Repair         bool   `json:"repair,omitempty"`
}

func coverageFlashHistory(metadata map[string]json.RawMessage, used int, transcriptHash string) coverageFlashFailures {
	var failures coverageFlashFailures
	if transcriptHash != "" && used > 0 && used < coverageAnalysisAttemptLimit &&
		json.Unmarshal(metadata[coverageFlashHistoryKey], &failures) == nil &&
		failures.TranscriptHash == transcriptHash && failures.Count == used {
		return failures
	}
	return coverageFlashFailures{TranscriptHash: transcriptHash}
}

// Persist only the failure state for the next lease. An unrelated error (even
// a storage failure after an unsuccessful generation) breaks the sequence.
func coverageRetryMetadata(attempt *model.CoverageAnalysisAttempt, transcriptHash, failureClass string, err error) json.RawMessage {
	var metadata map[string]json.RawMessage
	if len(attempt.Metadata) > 0 && json.Unmarshal(attempt.Metadata, &metadata) != nil {
		return nil // Leave unrecognized metadata intact.
	}
	failures := coverageFlashHistory(metadata, attempt.RetryBudgetUsed, transcriptHash)
	if transcriptHash != "" && failures.Count == attempt.RetryBudgetUsed && failures.Count < coverageAnalysisAttemptLimit-1 &&
		coverageFlashRetryEligible(failureClass, err) {
		failures.Count++
		failures.Repair = failureClass == model.CoverageFailureLLMContract
		if metadata == nil {
			metadata = make(map[string]json.RawMessage)
		}
		metadata[coverageFlashHistoryKey], _ = json.Marshal(failures)
	} else if _, ok := metadata[coverageFlashHistoryKey]; ok {
		delete(metadata, coverageFlashHistoryKey)
	} else {
		return nil
	}
	updated, _ := json.Marshal(metadata)
	return updated
}

func completeCoverageAnalysis(ctx context.Context, provider llm.Provider, attempt *model.CoverageAnalysisAttempt,
	transcriptHash string, req AICompletionRequest,
) (*llm.ChatResponse, error) {
	// Scheduled work makes exactly one model call per lease. Direct callers
	// have no retry queue, so use the same bounded sequence inline.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var history coverageFlashFailures
	if attempt != nil && attempt.RetryBudgetUsed > 0 {
		var metadata map[string]json.RawMessage
		if json.Unmarshal(attempt.Metadata, &metadata) == nil {
			history = coverageFlashHistory(metadata, attempt.RetryBudgetUsed, transcriptHash)
		}
	}
	key := req.IdempotencyKey
	for pass := history.Count; pass < coverageAnalysisAttemptLimit-1; pass++ {
		current := req
		if history.Repair {
			current.Chat.SystemPrompt += coverageRepairPrompt
		}
		resp, err := completeCoverage(ctx, provider, improvementAnalyze, current)
		if attempt != nil || err == nil || ctx.Err() != nil {
			return resp, err
		}
		failureClass := coverageAnalysisFailureClass(err)
		if !coverageFlashRetryEligible(failureClass, err) {
			return nil, err
		}
		history.Repair = failureClass == model.CoverageFailureLLMContract
		req.IdempotencyKey = fmt.Sprintf("%s:retry:%d", key, pass+1)
	}
	return completeCoverage(ctx, provider, improvementAnalyzeFallback, req)
}

func coverageFlashRetryEligible(failureClass string, err error) bool {
	if failureClass == model.CoverageFailureLLMContract {
		return true
	}
	if failureClass != model.CoverageFailureLLMProvider || errors.Is(err, llm.ErrInsufficientCredits) || errors.Is(err, context.Canceled) {
		return false
	}
	var providerErr *llm.ProviderError
	return errors.As(err, &providerErr) && (providerErr.Retryable() || errors.Is(providerErr, context.DeadlineExceeded))
}

// A redelivery keeps the original usage identity. A retry after a recorded
// failure must not reuse a completed audit entry or a closed reservation.
func coverageGenerationKey(ctx context.Context, input CoverageConversationAnalysisInput, action string, attempt *model.CoverageAnalysisAttempt) string {
	key := aiUsageIdempotencyKey(input.WorkspaceID, BillingFeatureCoverageGapAnalysis, action,
		input.ConversationID, input.TranscriptHash, coverageReanalysisRequest(ctx))
	if attempt != nil && attempt.RetryBudgetUsed > 0 {
		return fmt.Sprintf("%s:retry:%d", key, attempt.RetryBudgetUsed)
	}
	return key
}

// Live coverage requests must select an Improvements operation. The unqualified
// coverage route is still used as a control in historical replay.
func completeCoverage(ctx context.Context, provider llm.Provider, operation string, req AICompletionRequest) (*llm.ChatResponse, error) {
	if operation == "" {
		return nil, fmt.Errorf("coverage completion requires an operation")
	}
	req.FeatureKey = BillingFeatureCoverageGapAnalysis
	req.OperationKey = operation
	req.ActionKey = improvementAction(operation)
	req.PrimaryOnly = true
	req.RequireComplete = true
	req.Chat.JSONMode = true
	req.Chat.JSONSchemaStrict = true

	resp, err := completeAI(ctx, provider, req)
	if err == nil || ctx.Err() != nil || operation != improvementRefine {
		return resp, err
	}
	// Refinement is optional and can repair its own output once on Flash.
	if !errors.Is(err, errIncompleteAICompletion) && !errors.Is(err, errCoverageLLMContract) {
		return nil, err
	}
	req.IdempotencyKey = aiUsageIdempotencyKey(req.IdempotencyKey, "repair")
	req.Chat.SystemPrompt += coverageRepairPrompt
	return completeAI(ctx, provider, req)
}
