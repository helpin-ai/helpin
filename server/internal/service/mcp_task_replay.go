package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/model"
)

func replayMCPToolResult(record *model.MCPIdempotencyRecord, toolName, requestHash string) (*MCPToolResult, error) {
	if record.ToolName != toolName || record.RequestHash != requestHash {
		return nil, ErrMCPConflict
	}
	if record.IsError {
		var failure MCPToolError
		if err := json.Unmarshal(record.Result, &failure); err != nil {
			return nil, fmt.Errorf("decode MCP replay error: %w", err)
		}
		return nil, &failure
	}
	var result MCPToolResult
	if err := json.Unmarshal(record.Result, &result); err != nil {
		return nil, fmt.Errorf("decode MCP idempotent result: %w", err)
	}
	return &result, nil
}

// Claim the key before either of the two writes. Losing callers replay the
// existing receipt or learn that the owner has not recorded an outcome yet.
func (s *MCPService) claimMCPTaskCreation(ctx context.Context, principalKey, key, hash string) (*model.MCPIdempotencyRecord, error) {
	pending, err := json.Marshal(MCPToolError{
		Code:    "TASK_CREATION_PENDING",
		Message: "This request already started. Check the conversation and its tasks before retrying with the same key.",
	})
	if err != nil {
		return nil, err
	}
	now := time.Now()
	claim := &model.MCPIdempotencyRecord{
		ID: uuid.NewString(), PrincipalKey: principalKey, Key: key, ToolName: "create_task",
		RequestHash: hash, IsError: true, Result: pending, ExpiresAt: now.Add(24 * time.Hour),
	}
	owned, err := s.repo.ClaimTaskCreation(ctx, claim, now)
	if err != nil || !owned {
		return nil, err
	}
	return claim, nil
}

func (s *MCPService) finishMCPTaskClaim(ctx context.Context, id string, result json.RawMessage, failed bool) error {
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return s.repo.FinishTaskCreationClaim(saveCtx, id, result, failed)
}

func mcpTaskRejectedBeforeCreation(err error) bool {
	var toolErr *MCPToolError
	if errors.As(err, &toolErr) {
		switch toolErr.Code {
		case MCPErrorCodeInvalidInput, MCPErrorCodeNotFound, MCPErrorCodeForbidden:
			return true
		}
	}
	return errors.Is(err, ErrMCPForbidden) || errors.Is(err, ErrMCPInvalidArguments) || errors.Is(err, ErrMCPNotFound)
}
