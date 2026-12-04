package repository

import (
	"context"
	"fmt"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// CountAccessibleTitle checks whether a human's document title selects one
// visible, active document. The caller supplies its authorized Docs scope.
func (r *DocsDocumentRepository) CountAccessibleTitle(ctx context.Context, workspaceID, title string, spaceIDs []string, draftViewerID string) (int64, error) {
	if len(spaceIDs) == 0 {
		return 0, nil
	}
	query := r.db.WithContext(ctx).Model(&model.DocsDocument{}).
		Where("workspace_id = ? AND space_id IN ? AND deleted_at IS NULL AND status <> ? AND LOWER(TRIM(title)) = LOWER(?)", workspaceID, spaceIDs, model.DocStatusArchived, title)
	if draftViewerID != "" {
		query = query.Where("status <> ? OR created_by = ?", model.DocStatusDraft, draftViewerID)
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return 0, fmt.Errorf("count accessible document titles: %w", err)
	}
	return count, nil
}
