package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/helpin-ai/helpin/server/internal/llm"
	"github.com/helpin-ai/helpin/server/internal/model"
)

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
	if err == nil || ctx.Err() != nil || (operation != improvementAnalyze && operation != improvementRefine) {
		return resp, err
	}
	// A malformed or truncated generation gets one fresh, separately metered
	// attempt on Flash. Leave provider failures to the scheduled retry policy.
	if !errors.Is(err, errIncompleteAICompletion) && !errors.Is(err, errCoverageLLMContract) {
		return nil, err
	}
	req.IdempotencyKey = aiUsageIdempotencyKey(req.IdempotencyKey, "repair")
	req.Chat.SystemPrompt += "\nYour previous answer was incomplete or invalid. Return one complete JSON object with every required field. Use short phrases, keep recommendations concrete, and omit commentary."
	return completeAI(ctx, provider, req)
}
