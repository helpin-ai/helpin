package repository

import (
	"context"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm/clause"
)

const dockInbox = "inbox"

// DockReadCursors fetches a batch for one authenticated viewer. Initialize the
// baseline exactly once, including when two devices first connect concurrently.
func (r *AgentRunRepository) DockReadCursors(ctx context.Context, workspaceID, userID string, runIDs []string) (map[string]model.DockSessionRead, time.Time, error) {
	db := r.db.WithContext(ctx)
	var rows []model.DockSessionRead
	if err := db.Where("workspace_id = ? AND user_id = ? AND scope IN ?", workspaceID, userID, append([]string{dockInbox}, runIDs...)).Find(&rows).Error; err != nil {
		return nil, time.Time{}, err
	}
	cursors := make(map[string]model.DockSessionRead, len(rows))
	for _, row := range rows {
		cursors[row.Scope] = row
	}
	if start, ok := cursors[dockInbox]; ok {
		return cursors, start.Through, nil
	}
	start := model.DockSessionRead{WorkspaceID: workspaceID, UserID: userID, Scope: dockInbox, Through: time.Now().UTC()}
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&start).Error; err != nil {
		return nil, time.Time{}, err
	}
	if err := db.First(&start).Error; err != nil {
		return nil, time.Time{}, err
	}
	return cursors, start.Through, nil
}

// Older tabs and retries must never rewind a newer read.
func (r *AgentRunRepository) MarkDockResultSeen(ctx context.Context, cursor model.DockSessionRead) error {
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "workspace_id"}, {Name: "user_id"}, {Name: "scope"}},
		DoUpdates: clause.AssignmentColumns([]string{"through", "sequence"}),
		Where: clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: `excluded.sequence > dock_session_reads.sequence OR
             (excluded.sequence = dock_session_reads.sequence AND excluded.through > dock_session_reads.through)`}}},
	}).Create(&cursor).Error
}

// LatestDockTurns reads at most two rows per active run: the last turn
// boundary/answer and the last tool-bearing message. Only finish_turn can
// describe a blocker. Do not fetch chat bodies or full histories for the roster.
func (r *AgentRunRepository) LatestDockTurns(ctx context.Context, workspaceID string, runIDs []string) ([]model.AgentRunMessage, error) {
	if len(runIDs) == 0 {
		return nil, nil
	}
	db := r.db.WithContext(ctx)
	// Match the sequence and delivery rules of the visible chat transcript.
	// Rank the two kinds independently because the native runtime can write
	// finish_turn on a progress message immediately before the final answer.
	ranked := db.Model(&model.AgentRunMessage{}).
		Select(`id, run_id, dock_chat_id, role, message_type, dock_chat_sequence, created_at, tool_invocations,
			MAX(CASE WHEN role = 'user' OR message_type IN ('approval_request_resolution','review_checkpoint_resolution')
				THEN dock_chat_sequence ELSE -1 END) OVER (PARTITION BY run_id) AS boundary,
			ROW_NUMBER() OVER (PARTITION BY run_id, CASE WHEN message_type = 'assistant_final' THEN 1 ELSE 0 END
				ORDER BY dock_chat_sequence DESC) AS position`).
		Where("workspace_id = ? AND run_id IN ? AND dock_chat_id IS NOT NULL", workspaceID, runIDs).
		Where("dock_chat_sequence IS NOT NULL AND delivery_status <> 'failed'").
		Where(`role = 'user' OR message_type IN ('approval_request_resolution','review_checkpoint_resolution')
			OR (role = 'assistant' AND delivery_status = 'sent' AND (
				(message_type = 'assistant_final' AND TRIM(content) <> '')
				OR (message_type <> 'assistant_final' AND tool_invocations IS NOT NULL
					AND CAST(tool_invocations AS TEXT) NOT IN ('[]','null',''))))`)
	var messages []model.AgentRunMessage
	err := db.Table("(?) AS ranked", ranked).
		Select(`id, run_id, dock_chat_id, role, message_type, dock_chat_sequence, created_at,
			CASE WHEN CAST(tool_invocations AS TEXT) LIKE '%finish_turn"%' THEN tool_invocations END AS tool_invocations`).
		Where("position = 1 AND dock_chat_sequence > boundary").
		Order("run_id, dock_chat_sequence").Find(&messages).Error
	return messages, err
}
