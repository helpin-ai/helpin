package service

import (
	"context"
	"errors"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
)

var ErrDockResultChanged = errors.New("this result is no longer current")

func standaloneResult(run *model.AgentRun) *model.DockResult {
	if run.DockChatID != nil || run.Status != model.AgentRunStatusCompleted || run.CompletedAt == nil || run.CompletedAt.IsZero() {
		return nil
	}
	return &model.DockResult{ID: run.CompletedAt.UTC().Format(time.RFC3339Nano), At: *run.CompletedAt}
}

// Chat completion is per answer, independent of the lifetime of the backing run.
func (s *DockChatService) hydrateDockRoster(ctx context.Context, workspaceID, userID string, chats []model.DockChat) error {
	if err := s.hydrateActiveRunStatuses(ctx, workspaceID, chats); err != nil || s.runRepo == nil {
		return err
	}
	return s.hydrateDockResults(ctx, workspaceID, userID, chats)
}

func (s *DockChatService) hydrateDockResults(ctx context.Context, workspaceID, userID string, chats []model.DockChat) error {
	var ids []string
	byRun := map[string]*model.DockChat{}
	for i := range chats {
		chat := &chats[i]
		waiting := chat.ActiveRunStatus == model.AgentRunStatusPaused && chat.ActiveRunPauseReason == model.AgentRunPauseReasonUserMessage
		if chat.ActiveRunID == nil || (!waiting && chat.ActiveRunStatus != model.AgentRunStatusCompleted) {
			continue
		}
		id := *chat.ActiveRunID
		ids = append(ids, id)
		byRun[id] = chat
	}
	if len(ids) == 0 {
		return nil
	}
	messages, err := s.runRepo.LatestDockTurns(ctx, workspaceID, ids)
	if err != nil {
		return err
	}
	reads, start, err := s.runRepo.DockReadCursors(ctx, workspaceID, userID, ids)
	if err != nil {
		return err
	}
	blocked := map[string]bool{}
	for _, msg := range messages {
		chat := byRun[msg.RunID]
		if chat == nil || derefString(msg.DockChatID) != chat.ID {
			continue
		}
		var work dockTurnWork
		if work.recordInvocations(msg.ToolInvocations) > 0 {
			blocked[msg.RunID] = work.finish == "blocked"
		}
		if msg.Role != "assistant" || msg.MessageType != "assistant_final" || msg.DockChatSequence == nil {
			continue
		}
		seq := *msg.DockChatSequence
		cursor, seen := reads[msg.RunID]
		unseen := msg.CreatedAt.After(start)
		if seen {
			unseen = seq > cursor.Sequence || (seq == cursor.Sequence && msg.CreatedAt.After(cursor.Through))
		}
		chat.Result = &model.DockResult{
			ID: msg.ID, At: msg.CreatedAt, Sequence: seq,
			Blocked: blocked[msg.RunID], Unseen: unseen && !blocked[msg.RunID],
		}
	}
	return nil
}

// Reauthorize by resource and verify the exact result the viewer rendered.
// A delayed acknowledgement must not mark a subsequent turn as read.
func (s *DockChatService) MarkSessionSeen(ctx context.Context, workspaceID, userID, kind, id, resultID string) error {
	var runID string
	var result *model.DockResult
	switch kind {
	case "chat":
		chat, err := s.accessibleChat(ctx, workspaceID, userID, id)
		if err != nil {
			return err
		}
		if chat.ArchivedAt != nil {
			return ErrDockChatNotFound
		}
		chats := []model.DockChat{*chat}
		if err := s.hydrateDockRoster(ctx, workspaceID, userID, chats); err != nil {
			return err
		}
		runID = derefString(chat.ActiveRunID)
		result = chats[0].Result
	case "run":
		run, err := s.agentService.GetDockRunForActor(ctx, workspaceID, userID, id)
		if err != nil {
			return err
		}
		runID = run.ID
		result = standaloneResult(run)
	default:
		return ErrDockChatNotFound
	}
	if result == nil || result.Blocked || result.ID != resultID {
		return ErrDockResultChanged
	}
	return s.runRepo.MarkDockResultSeen(ctx, model.DockSessionRead{WorkspaceID: workspaceID, UserID: userID, Scope: runID, Through: result.At, Sequence: result.Sequence})
}
