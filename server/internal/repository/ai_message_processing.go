package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// AIMessageProcessingRepository handles durable idempotency records for AI message processing.
type AIMessageProcessingRepository struct {
	db *gorm.DB
}

// NewAIMessageProcessingRepository creates a new AIMessageProcessingRepository.
func NewAIMessageProcessingRepository(db *gorm.DB) *AIMessageProcessingRepository {
	return &AIMessageProcessingRepository{db: db}
}

// BeginAttempt tries to claim processing ownership for a source message.
// Returns true for the claim owner, false for an existing owner or settled turn.
// Database errors must reach the consumer so delivery is retried.
func (r *AIMessageProcessingRepository) BeginAttempt(ctx context.Context, workspaceID, sourceMessageID, conversationID string) (*model.AIMessageProcessing, bool, error) {
	var existing model.AIMessageProcessing
	err := r.db.WithContext(ctx).Where("source_message_id = ?", sourceMessageID).First(&existing).Error

	if err == nil {
		// Record exists — check status.
		switch existing.Status {
		case "completed":
			return &existing, false, nil // already handled
		case "processing":
			// If updated_at is within 60s, another consumer owns it.
			if time.Since(existing.UpdatedAt) < 60*time.Second {
				return &existing, false, nil
			}
			// Stale lock — reclaim.
			previousUpdatedAt := existing.UpdatedAt
			existing.Attempts++
			existing.UpdatedAt = time.Now()
			result := r.db.WithContext(ctx).Model(&model.AIMessageProcessing{}).Where("id = ? AND status = ? AND reply_message_id IS NULL", existing.ID, "processing").Where("updated_at = ?", previousUpdatedAt).Updates(map[string]any{"attempts": existing.Attempts, "updated_at": existing.UpdatedAt})
			return &existing, result.Error == nil && result.RowsAffected == 1, result.Error
		case "failed":
			// Retry.
			existing.Status = "processing"
			previousUpdatedAt := existing.UpdatedAt
			existing.Attempts++
			existing.UpdatedAt = time.Now()
			result := r.db.WithContext(ctx).Model(&model.AIMessageProcessing{}).Where("id = ? AND status = ? AND reply_message_id IS NULL", existing.ID, "failed").Where("updated_at = ?", previousUpdatedAt).Updates(map[string]any{"status": "processing", "attempts": existing.Attempts, "updated_at": existing.UpdatedAt})
			return &existing, result.Error == nil && result.RowsAffected == 1, result.Error
		}
		return &existing, false, nil
	}

	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, err
	}

	// No record — create one.
	record := model.AIMessageProcessing{
		WorkspaceID:     workspaceID,
		SourceMessageID: sourceMessageID,
		ConversationID:  conversationID,
		Status:          "processing",
		Attempts:        1,
	}
	if err := r.db.WithContext(ctx).Create(&record).Error; err != nil {
		return nil, false, err
	}
	return &record, true, nil
}

// MarkCompleted marks a processing record as completed with optional reply message ID and tokens.
func (r *AIMessageProcessingRepository) MarkCompleted(ctx context.Context, id string, replyMessageID *string, tokensUsed int) error {
	return r.db.WithContext(ctx).
		Model(&model.AIMessageProcessing{}).
		Where("id = ? AND status <> ?", id, "completed").
		Updates(map[string]any{
			"status":           "completed",
			"reply_message_id": replyMessageID,
			"tokens_used":      tokensUsed,
			"updated_at":       time.Now(),
		}).Error
}

// MarkFailed marks a processing record as failed.
func (r *AIMessageProcessingRepository) MarkFailed(ctx context.Context, id string) error {
	return r.db.WithContext(ctx).
		Model(&model.AIMessageProcessing{}).
		Where("id = ? AND status <> ?", id, "completed").
		Updates(map[string]any{
			"status":     "failed",
			"updated_at": time.Now(),
		}).Error
}

// MarkFailedBySourceMessageID marks a processing record as failed by the customer message ID.
func (r *AIMessageProcessingRepository) MarkFailedBySourceMessageID(ctx context.Context, sourceMessageID string) error {
	return r.db.WithContext(ctx).
		Model(&model.AIMessageProcessing{}).
		Where("source_message_id = ? AND status <> ?", sourceMessageID, "completed").
		Updates(map[string]any{
			"status":     "failed",
			"updated_at": time.Now(),
		}).Error
}

// LatestProcessingForConversation returns the newest in-flight processing row
// for a conversation, or nil. The support chat turn currently executing
// corresponds to this row; support.send_reply/escalate settle it.
func (r *AIMessageProcessingRepository) LatestProcessingForConversation(ctx context.Context, workspaceID, conversationID string) (*model.AIMessageProcessing, error) {
	var row model.AIMessageProcessing
	err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND conversation_id = ? AND status IN ?", workspaceID, conversationID, []string{"processing", "waiting_for_result"}).
		Order("updated_at DESC").
		First(&row).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// MarkDeferred parks a visitor message that arrived while a chat turn was
// executing; the pause hook drains deferred rows into one coalesced resume.
func (r *AIMessageProcessingRepository) MarkDeferred(ctx context.Context, id string) error {
	return r.db.WithContext(ctx).Model(&model.AIMessageProcessing{}).
		Where("id = ? AND status <> ?", id, "completed").
		Update("status", "deferred").Error
}

// ListDeferredForConversation returns parked messages oldest-first.
func (r *AIMessageProcessingRepository) ListDeferredForConversation(ctx context.Context, workspaceID, conversationID string) ([]model.AIMessageProcessing, error) {
	var rows []model.AIMessageProcessing
	err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND conversation_id = ? AND status = ?", workspaceID, conversationID, "deferred").
		Order("created_at ASC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// MarkProcessing reclaims a row for an in-flight turn (used when a deferred
// batch is drained: the newest row becomes the turn being settled).
func (r *AIMessageProcessingRepository) MarkProcessing(ctx context.Context, id string) error {
	return r.db.WithContext(ctx).Model(&model.AIMessageProcessing{}).
		Where("id = ? AND status <> ?", id, "completed").
		Update("status", "processing").Error
}

// ListDeferredOlderThan returns parked rows (sweep backstop for missed pause
// events), oldest first.
func (r *AIMessageProcessingRepository) ListDeferredOlderThan(ctx context.Context, cutoff time.Time, limit int) ([]model.AIMessageProcessing, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows []model.AIMessageProcessing
	err := r.db.WithContext(ctx).
		Where("status = ? AND updated_at < ?", "deferred", cutoff).
		Order("created_at ASC").
		Limit(limit).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// IncrementAttempts bumps a row's attempt counter (used as the once-only
// nudge marker for unsettled chat turns).
func (r *AIMessageProcessingRepository) IncrementAttempts(ctx context.Context, id string) error {
	return r.db.WithContext(ctx).Model(&model.AIMessageProcessing{}).
		Where("id = ? AND status <> ?", id, "completed").
		Update("attempts", gorm.Expr("attempts + 1")).Error
}

// CreateReply atomically saves the one reply belonging to an in-flight customer
// turn. Concurrent tool calls and retries cannot publish a second reply.
func (r *AIMessageProcessingRepository) CreateReply(ctx context.Context, processingID string, message *model.SupportMessage, runID ...string) (bool, error) {
	return r.createReply(ctx, processingID, message, nil, false, nil, runID...)
}

// SupportReplyCheck runs inside the final ownership transaction, after
// refreshing the conversation and source and before settling the turn.
type SupportReplyCheck func(*gorm.DB, *model.SupportConversation, *model.SupportMessage) error

func (r *AIMessageProcessingRepository) CreateCheckedReply(ctx context.Context, processingID string, message *model.SupportMessage, check SupportReplyCheck, runID string) (bool, error) {
	if check == nil || runID == "" || message.IsInternal {
		return false, gorm.ErrInvalidData
	}
	return r.createReply(ctx, processingID, message, nil, false, check, runID)
}

// CreateInitialGreetingReply fences a first greeting against conversation changes
// under the same lock used to publish and settle the reply.
func (r *AIMessageProcessingRepository) CreateInitialGreetingReply(ctx context.Context, processingID string, message *model.SupportMessage, source model.SupportMessage) (bool, error) {
	return r.createReply(ctx, processingID, message, &source, false, nil)
}

// CreateProgressReply publishes one acknowledgment without settling the customer
// turn. The same ownership and channel guards apply as for the final reply.
func (r *AIMessageProcessingRepository) CreateProgressReply(ctx context.Context, processingID string, message *model.SupportMessage, runID ...string) (bool, error) {
	return r.createReply(ctx, processingID, message, nil, true, nil, runID...)
}

func (r *AIMessageProcessingRepository) createReply(ctx context.Context, processingID string, message *model.SupportMessage, greetingSource *model.SupportMessage, progress bool, check SupportReplyCheck, runID ...string) (bool, error) {
	created := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := LockSupportRouting(tx, message.WorkspaceID); err != nil {
			return err
		}
		var conversation model.SupportConversation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND workspace_id = ?", message.ConversationID, message.WorkspaceID).First(&conversation).Error; err != nil {
			return err
		}
		if len(runID) > 0 && runID[0] != "" && (conversation.AIControlVersion > 0 || conversation.AIActiveRunID != nil) && (conversation.AIActiveRunID == nil || *conversation.AIActiveRunID != runID[0]) {
			return nil
		}
		if err := LoadSupportMailboxAIPolicy(tx, &conversation); err != nil {
			return err
		}
		if model.SupportAIConversationBlocked(&conversation) {
			return nil
		}
		if greetingSource != nil && (conversation.AIControlVersion != 0 || conversation.AIActiveRunID != nil || conversation.AIResumedAt != nil || conversation.AITurnCount != 0 || conversation.Status != model.SupportConversationStatusOpen || conversation.LinkedTaskID != nil || conversation.LastPublicMessageID == nil || *conversation.LastPublicMessageID != greetingSource.ID) {
			return nil
		}
		settings := model.DefaultSupportInboxSettings()
		installation, err := NewSupportInboxInstallationRepository(tx).GetByWorkspace(ctx, message.WorkspaceID)
		if err != nil {
			return err
		}
		if installation != nil {
			if err := json.Unmarshal([]byte(installation.Settings), &settings); err != nil {
				return err
			}
			if conversation.Channel == "portal" {
				// People answer portal requests: AI output there is only ever
				// a private suggestion.
				if !settings.PortalAIDraftsEnabled() || !message.IsInternal {
					return nil
				}
			} else if !settings.AIEnabled || (settings.AIResponseMode != "ai_first" && settings.AIResponseMode != "internal_note") {
				return nil
			}
		}
		if greetingSource != nil && (installation == nil || !installation.Active || settings.AIAgentID == nil || message.SenderAgentID == nil || *settings.AIAgentID != *message.SenderAgentID || message.IsInternal != (settings.AIResponseMode == "internal_note")) {
			return nil
		}
		var turn model.AIMessageProcessing
		if err := tx.Where("id = ? AND workspace_id = ? AND conversation_id = ?", processingID, message.WorkspaceID, message.ConversationID).First(&turn).Error; err != nil {
			return err
		}
		source, err := NewSupportMessageRepository(tx).GetByID(ctx, turn.SourceMessageID)
		if err != nil {
			return err
		}
		if source == nil || source.WorkspaceID != message.WorkspaceID || source.ConversationID != message.ConversationID || !model.SupportAIReplyAllowed(settings, &conversation, source) {
			return nil
		}
		if stopped, err := NewSupportMessageRepository(tx).ScreeningInterrupted(ctx, source); err != nil {
			return err
		} else if stopped {
			return nil
		}
		if greetingSource != nil {
			if source == nil || source.ID != greetingSource.ID || source.WorkspaceID != message.WorkspaceID || source.ConversationID != message.ConversationID || source.Content != greetingSource.Content || len(source.Attachments) != 0 || source.DeletedAt.Valid {
				return nil
			}
			var attachments int64
			if err := tx.Model(&model.SupportAttachment{}).Where("message_id = ?", source.ID).Count(&attachments).Error; err != nil {
				return err
			}
			if attachments != 0 {
				return nil
			}
			var replies int64
			if err := tx.Model(&model.SupportMessage{}).Where("workspace_id = ? AND conversation_id = ? AND message_type = ? AND is_internal = false", message.WorkspaceID, message.ConversationID, "reply").Count(&replies).Error; err != nil {
				return err
			}
			if replies != 1 {
				return nil
			}
		}
		if check != nil {
			if err := check(tx, &conversation, source); err != nil {
				return err
			}
		}
		statuses, nextStatus := []string{"processing", "waiting_for_result"}, "completed"
		if progress {
			statuses, nextStatus = []string{"processing"}, "waiting_for_result"
		}
		result := tx.Model(&model.AIMessageProcessing{}).
			Where("id = ? AND workspace_id = ? AND conversation_id = ? AND status IN ? AND reply_message_id IS NULL", processingID, message.WorkspaceID, message.ConversationID, statuses).
			Updates(map[string]any{"status": nextStatus, "updated_at": time.Now()})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return nil
		}
		if !message.IsInternal && model.SupportAIReplyChannel(&conversation, source) == "email" {
			metadata := map[string]any{}
			if err := json.Unmarshal([]byte(message.Metadata), &metadata); err != nil && message.Metadata != "" {
				return err
			}
			metadata["delivery_mode"] = model.SupportDeliveryEmailOnly
			raw, err := json.Marshal(metadata)
			if err != nil {
				return err
			}
			message.Metadata = string(raw)
			emailChannel := "email"
			message.ViaChannel = &emailChannel
		}
		if err := NewSupportMessageRepository(tx).Create(ctx, message); err != nil {
			return err
		}
		if !progress {
			if err := tx.Model(&model.AIMessageProcessing{}).Where("id = ?", processingID).Update("reply_message_id", message.ID).Error; err != nil {
				return err
			}
		}
		if !message.IsInternal {
			// A fresh customer turn may have been parked while the preceding AI
			// turn resolved the conversation. Reopen it with its saved answer.
			if conversation.Status == "resolved" {
				if err := tx.Model(&model.SupportConversation{}).Where("id = ? AND workspace_id = ?", message.ConversationID, message.WorkspaceID).Updates(map[string]any{
					"status": "open", "resolved_at": nil, "ai_resolved_at": nil, "ai_resolution_type": nil,
				}).Error; err != nil {
					return err
				}
			}
			turnIncrement := 1
			if progress {
				turnIncrement = 0
			}
			if err := tx.Model(&model.SupportConversation{}).Where("id = ? AND workspace_id = ?", message.ConversationID, message.WorkspaceID).Updates(map[string]any{
				"ai_state": "pending", "assigned_agent_id": message.SenderAgentID, "ai_turn_count": gorm.Expr("ai_turn_count + ?", turnIncrement), "flow_state": model.SupportConversationFlowStateAIHandling,
			}).Error; err != nil {
				return err
			}
		}
		created = true
		return nil
	})
	return created && err == nil, err
}

// CompleteSource settles only the customer message captured by a handoff.
func (r *AIMessageProcessingRepository) CompleteSource(ctx context.Context, workspaceID, conversationID, sourceMessageID string) error {
	return r.db.WithContext(ctx).Model(&model.AIMessageProcessing{}).
		Where("workspace_id = ? AND conversation_id = ? AND source_message_id = ? AND status <> 'completed'", workspaceID, conversationID, sourceMessageID).
		Updates(map[string]any{"status": "completed", "updated_at": time.Now()}).Error
}

// ListAcknowledgedOlderThan finds unfinished turns with a published progress
// message. Their runtime may need a nudge or handover after a missed pause event.
func (r *AIMessageProcessingRepository) ListAcknowledgedOlderThan(ctx context.Context, cutoff time.Time, limit int) ([]model.AIMessageProcessing, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows []model.AIMessageProcessing
	err := r.db.WithContext(ctx).Where("status = ? AND updated_at < ? AND reply_message_id IS NULL", "waiting_for_result", cutoff).Order("updated_at ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

// FailAttempt releases only the claim that failed, never a newer owner or a
// turn that already published a reply/progress or deferred to a running agent.
func (r *AIMessageProcessingRepository) FailAttempt(ctx context.Context, row *model.AIMessageProcessing) error {
	return r.db.WithContext(ctx).Model(&model.AIMessageProcessing{}).
		Where("id = ? AND status = 'processing' AND reply_message_id IS NULL AND attempts = ?", row.ID, row.Attempts).
		Updates(map[string]any{"status": "failed", "updated_at": time.Now()}).Error
}

// ListUnstartedOlderThan returns source references for pending conversations
// without a run, including events never claimed by a consumer.
func (r *AIMessageProcessingRepository) ListUnstartedOlderThan(ctx context.Context, cutoff time.Time, limit int) ([]model.AIMessageProcessing, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows []model.AIMessageProcessing
	err := r.db.WithContext(ctx).Table("support_conversations AS c").
		Select("c.workspace_id, c.id AS conversation_id, m.id AS source_message_id").
		Joins("JOIN support_messages m ON m.id = c.last_public_message_id AND m.workspace_id = c.workspace_id AND m.conversation_id = c.id").
		Joins("LEFT JOIN ai_message_processing p ON p.source_message_id = m.id AND p.workspace_id = c.workspace_id AND p.conversation_id = c.id").
		Where("m.sender_type = 'customer' AND m.deleted_at IS NULL AND m.created_at < ?", cutoff).
		Where("p.id IS NULL OR (p.status IN ? AND p.updated_at < ? AND p.reply_message_id IS NULL)", []string{"processing", "failed", "deferred"}, cutoff).
		Where("c.ai_active_run_id IS NULL AND c.ai_state = 'pending'").
		Where("c.status = 'open' AND c.merged_into_id IS NULL AND c.anonymized_at IS NULL AND c.ai_paused_at IS NULL AND (c.human_takeover IS NULL OR c.human_takeover = false)").
		Order("m.created_at ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

// ClaimValidationRepair grants one correction per customer turn, surviving run retries.
func (r *AIMessageProcessingRepository) ClaimValidationRepair(ctx context.Context, workspaceID, id string) (bool, error) {
	result := r.db.WithContext(ctx).Model(&model.AIMessageProcessing{}).
		Where("id = ? AND workspace_id = ? AND status = ? AND reply_message_id IS NULL AND validation_repair_used = ?", id, workspaceID, "processing", false).
		Update("validation_repair_used", true)
	return result.RowsAffected == 1, result.Error
}

// ClaimActionValidationRepair reserves one action-honesty correction per customer
// turn without forcing a conversational correction through factual-answer rules.
func (r *AIMessageProcessingRepository) ClaimActionValidationRepair(ctx context.Context, workspaceID, id string) (bool, error) {
	result := r.db.WithContext(ctx).Model(&model.AIMessageProcessing{}).
		Where("id = ? AND workspace_id = ? AND status IN ? AND reply_message_id IS NULL AND action_validation_repair_used = ?", id, workspaceID, []string{"processing", "waiting_for_result"}, false).
		Update("action_validation_repair_used", true)
	return result.RowsAffected == 1, result.Error
}
