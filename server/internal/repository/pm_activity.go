package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// PMActivityRepository handles DB operations for activity log entries.
type PMActivityRepository struct {
	db                  *gorm.DB
	eventTypeColumnOnce sync.Once
	hasEventTypeColumn  bool
}

// NewPMActivityRepository creates a new PMActivityRepository.
func NewPMActivityRepository(db *gorm.DB) *PMActivityRepository {
	return &PMActivityRepository{db: db}
}

// List returns activity for a specific entity.
func (r *PMActivityRepository) List(ctx context.Context, entityType, entityID string, pagination model.PMPagination) ([]model.ActivityLogEntry, int64, error) {
	query := r.db.WithContext(ctx).
		Model(&model.PMActivityLog{}).
		Where("entity_type = ? AND entity_id = ?", entityType, entityID)

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count entity activity: %w", err)
	}

	page := pagination.Page
	perPage := pagination.PerPage
	if page <= 0 {
		page = 1
	}
	if perPage <= 0 {
		perPage = 50
	}

	var rows []model.PMActivityLog
	if err := query.Order("created_at DESC, id DESC").Offset((page - 1) * perPage).Limit(perPage).Find(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("list entity activity: %w", err)
	}

	entries, err := r.enrichActors(ctx, rows)
	if err != nil {
		return nil, 0, err
	}
	return entries, total, nil
}

// ListByWorkspace returns workspace-wide activity feed.
func (r *PMActivityRepository) ListByWorkspace(ctx context.Context, workspaceID string, filters model.PMActivityFilters, pagination model.PMPagination) ([]model.ActivityLogEntry, int64, error) {
	query := r.db.WithContext(ctx).
		Model(&model.PMActivityLog{}).
		Where("workspace_id = ?", workspaceID)

	if filters.ActorID != nil && *filters.ActorID != "" {
		query = query.Where("actor_id = ?", *filters.ActorID)
	}
	if filters.EntityType != nil && *filters.EntityType != "" {
		query = query.Where("entity_type = ?", *filters.EntityType)
	}
	if filters.Action != nil && *filters.Action != "" {
		query = query.Where("action = ?", *filters.Action)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count workspace activity: %w", err)
	}

	page := pagination.Page
	perPage := pagination.PerPage
	if page <= 0 {
		page = 1
	}
	if perPage <= 0 {
		perPage = 50
	}

	var rows []model.PMActivityLog
	if err := query.Order("created_at DESC, id DESC").Offset((page - 1) * perPage).Limit(perPage).Find(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("list workspace activity: %w", err)
	}

	entries, err := r.enrichActors(ctx, rows)
	if err != nil {
		return nil, 0, err
	}
	return entries, total, nil
}

// Create inserts an activity log entry.
func (r *PMActivityRepository) Create(ctx context.Context, entry *model.PMActivityLog) error {
	rows := []model.PMActivityLog{*entry}
	r.enrichValueLabels(ctx, rows)
	entry.Metadata = rows[0].Metadata
	db := r.db.WithContext(ctx)
	r.eventTypeColumnOnce.Do(func() {
		r.hasEventTypeColumn = r.db.Migrator().HasColumn(&model.PMActivityLog{}, "event_type")
	})
	if !r.hasEventTypeColumn {
		if entry.EventType != nil {
			metadata := map[string]interface{}{}
			if len(entry.Metadata) > 0 {
				_ = json.Unmarshal(entry.Metadata, &metadata)
			}
			metadata["event_type"] = *entry.EventType
			if encoded, err := json.Marshal(metadata); err == nil {
				entry.Metadata = encoded
			}
		}
		db = db.Omit("event_type")
	}
	if err := db.Create(entry).Error; err != nil {
		return fmt.Errorf("create activity entry: %w", err)
	}
	return nil
}

func (r *PMActivityRepository) enrichActors(ctx context.Context, rows []model.PMActivityLog) ([]model.ActivityLogEntry, error) {
	r.enrichValueLabels(ctx, rows)
	ids := make(map[string]bool)
	for _, row := range rows {
		if row.ActorID != nil {
			ids[*row.ActorID] = true
		}
	}
	actors := make(map[string]*model.User, len(ids))
	if len(ids) > 0 {
		var users []model.User
		if err := r.db.WithContext(ctx).Where("id IN ?", slices.Collect(maps.Keys(ids))).Find(&users).Error; err != nil {
			slog.WarnContext(ctx, "load activity actors", "error", err)
		}
		for i := range users {
			actors[users[i].ID] = &users[i]
		}
	}
	entries := make([]model.ActivityLogEntry, 0, len(rows))
	for _, row := range rows {
		entry := model.ActivityLogEntry{Activity: row}
		if row.ActorID != nil {
			entry.Actor = actors[*row.ActorID]
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// taskChanges excludes comment lifecycle rows, which the Updates feed represents as comments.
func (r *PMActivityRepository) taskChanges(ctx context.Context, workspaceID, taskID string) *gorm.DB {
	return r.db.WithContext(ctx).Model(&model.PMActivityLog{}).
		Where("workspace_id = ? AND entity_type = 'task' AND entity_id = ?", workspaceID, taskID).
		Where("substr(action, 1, 8) <> 'comment_' AND action <> 'block_commented'")
}

// ListTaskChanges returns one window in the combined Updates ordering.
func (r *PMActivityRepository) ListTaskChanges(ctx context.Context, workspaceID, taskID string, before time.Time, beforeID string, limit int) ([]model.ActivityLogEntry, error) {
	query := r.taskChanges(ctx, workspaceID, taskID)
	if !before.IsZero() {
		query = query.Where("(created_at < ? OR (created_at = ? AND ('activity:' || CAST(id AS text)) < ?))", before, before, beforeID)
	}
	var rows []model.PMActivityLog
	if err := query.Order("created_at DESC, id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("list task changes: %w", err)
	}
	return r.enrichActors(ctx, rows)
}

// TaskChangeSummary keeps the read marker and unread count independent of the requested page.
func (r *PMActivityRepository) TaskChangeSummary(ctx context.Context, workspaceID, taskID, userID string, read *model.PMTaskUpdateRead) (time.Time, int, error) {
	var latest model.PMActivityLog
	if err := r.taskChanges(ctx, workspaceID, taskID).Select("created_at").Order("created_at DESC").Limit(1).Find(&latest).Error; err != nil {
		return time.Time{}, 0, fmt.Errorf("latest task change: %w", err)
	}
	var unread int64
	if read != nil {
		if err := r.taskChanges(ctx, workspaceID, taskID).Where("created_at > ? AND (actor_id IS NULL OR actor_id <> ?)", read.SeenThrough, userID).Count(&unread).Error; err != nil {
			return time.Time{}, 0, fmt.Errorf("count unread task changes: %w", err)
		}
	}
	return latest.CreatedAt, int(unread), nil
}
