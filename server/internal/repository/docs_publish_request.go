package repository

import (
	"context"
	"fmt"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// UniqueAccessibleTitleID resolves a title only when it selects one
// visible, active document. The caller supplies its authorized Docs scope.
func (r *DocsDocumentRepository) UniqueAccessibleTitleID(ctx context.Context, workspaceID, title string, spaceIDs []string, draftViewerID string) (string, error) {
	if len(spaceIDs) == 0 {
		return "", nil
	}
	query := r.db.WithContext(ctx).Model(&model.DocsDocument{}).
		Where("workspace_id = ? AND space_id IN ? AND deleted_at IS NULL AND status <> ? AND LOWER(TRIM(title)) = LOWER(?)", workspaceID, spaceIDs, model.DocStatusArchived, title)
	if draftViewerID != "" {
		query = query.Where("status <> ? OR created_by = ?", model.DocStatusDraft, draftViewerID)
	}
	var ids []string
	if err := query.Limit(2).Pluck("id", &ids).Error; err != nil {
		return "", fmt.Errorf("resolve accessible document title: %w", err)
	}
	if len(ids) != 1 {
		return "", nil
	}
	return ids[0], nil
}
