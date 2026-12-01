package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/authorization"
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
func (s *MCPService) claimMCPTaskCreation(ctx context.Context, principalKey, key, hash string, expiresAt time.Time) (*model.MCPIdempotencyRecord, error) {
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
		RequestHash: hash, IsError: true, Result: pending, ExpiresAt: expiresAt,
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
		case MCPErrorCodeInvalidInput, MCPErrorCodeNotFound, MCPErrorCodeForbidden, mcpTaskAlreadyLinked, mcpConversationTaskPending:
			return true
		}
	}
	return errors.Is(err, ErrMCPForbidden) || errors.Is(err, ErrMCPInvalidArguments) || errors.Is(err, ErrMCPNotFound)
}

const (
	mcpTaskAlreadyLinked       = "TASK_ALREADY_LINKED"
	mcpConversationTaskPending = "CONVERSATION_TASK_PENDING"
)

var errConversationAlreadyLinked = errors.New("conversation already has linked tasks")

// Each request has its own replay receipt. Hold a separate, workspace-wide claim
// while creating for an unlinked conversation, including across API replicas.
func (s *MCPService) createMCPConversationTask(ctx context.Context, principal *model.MCPPrincipal, actor *authorization.Actor, tool MCPToolDefinition, args json.RawMessage, conversationID string) (*MCPToolResult, error) {
	conversation, err := s.support.loadConversationAccessible(ctx, principal.WorkspaceID, conversationID)
	if err != nil {
		return nil, mcpCommandError(err)
	}
	if conversation == nil {
		return nil, ErrMCPNotFound
	}
	if conversation.LinkedTaskID != nil {
		return nil, s.mcpAlreadyLinked(ctx, principal, actor, conversation.ID)
	}
	// Use the canonical database ID so alternate UUID spellings share one claim.
	// An abandoned conversation claim expires shortly after the creation deadline.
	// Keep the caller's separate replay receipt for the full replay window.
	createCtx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	deadline, _ := createCtx.Deadline()
	claim, err := s.claimMCPTaskCreation(createCtx, "conversation-task:"+principal.WorkspaceID, conversation.ID, mcpHashBytes([]byte(conversation.ID)), deadline.Add(time.Minute))
	if err != nil {
		return nil, err
	}
	if claim == nil {
		return nil, newMCPToolError(mcpConversationTaskPending, "Another request is creating a task for this conversation. Check the conversation before retrying.")
	}
	defer func() {
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := s.repo.ReleaseTaskCreationClaim(releaseCtx, claim.ID); err != nil {
			slog.ErrorContext(ctx, "release MCP conversation task claim", "workspace_id", principal.WorkspaceID, "conversation_id", conversation.ID, "error", err)
		}
	}()
	result, err := s.executeAuthorizedMCPTool(createCtx, principal, actor, tool, args)
	if errors.Is(err, errConversationAlreadyLinked) {
		return nil, s.mcpAlreadyLinked(ctx, principal, actor, conversation.ID)
	}
	return result, err
}

func (s *MCPService) mcpAlreadyLinked(ctx context.Context, principal *model.MCPPrincipal, actor *authorization.Actor, conversationID string) error {
	message := "This conversation already has linked work. No task was created."
	if s.canUseTool(ctx, principal, actor, s.tools["list_support_conversation_tasks"]) {
		tasks, err := s.support.conversationRepo.ListLinkedTasks(ctx, principal.WorkspaceID, conversationID, accessibleTeamIDs(ctx), "", 2, 0)
		if err == nil && len(tasks) == 1 {
			message = "This conversation is already linked to task " + tasks[0].TaskKey + ". No task was created."
		} else if err == nil && len(tasks) > 1 {
			message = "This conversation has multiple linked tasks. Use list_support_conversation_tasks with a title query to identify the relevant task. No task was created."
		}
	}
	return newMCPToolError(mcpTaskAlreadyLinked, message)
}
