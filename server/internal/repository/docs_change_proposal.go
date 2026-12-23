package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// ErrDocsChangeProposalResolved means another reviewer already resolved the pending proposal.
var ErrDocsChangeProposalResolved = errors.New("proposal is already resolved")

type DocsChangeProposalRepository struct {
	db *gorm.DB
}

func NewDocsChangeProposalRepository(db *gorm.DB) *DocsChangeProposalRepository {
	return &DocsChangeProposalRepository{db: db}
}

func (r *DocsChangeProposalRepository) Create(ctx context.Context, proposal *model.DocsChangeProposal) (*model.DocsChangeProposal, error) {
	if err := r.db.WithContext(ctx).Create(proposal).Error; err != nil {
		return nil, fmt.Errorf("create docs change proposal: %w", err)
	}
	return proposal, nil
}

func (r *DocsChangeProposalRepository) GetByID(ctx context.Context, workspaceID, id string) (*model.DocsChangeProposal, error) {
	var proposal model.DocsChangeProposal
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND id = ?", workspaceID, id).
		First(&proposal).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("get docs change proposal: %w", err)
	}
	return &proposal, nil
}

func (r *DocsChangeProposalRepository) GetByDocumentIDAndID(ctx context.Context, workspaceID, documentID, id string) (*model.DocsChangeProposal, error) {
	var proposal model.DocsChangeProposal
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND document_id = ? AND id = ?", workspaceID, documentID, id).
		First(&proposal).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("get docs change proposal by document: %w", err)
	}
	return &proposal, nil
}

// FlowsByRun resolves all of an article's originating flows in one query.
// Execution references are text even when the target is a UUID.
func (r *DocsChangeProposalRepository) FlowsByRun(ctx context.Context, workspaceID string, runIDs []string) (map[string]*model.DocsProposalFlow, error) {
	var rows []struct {
		RunID string
		model.DocsProposalFlow
	}
	err := r.db.WithContext(ctx).Table("agent_trigger_executions e").
		Select("e.run_id, MIN(e.reference_id) AS id, MIN(f.name) AS name").
		Joins("JOIN automation_rules f ON f.workspace_id = e.workspace_id AND CAST(f.id AS TEXT) = e.reference_id").
		Where("e.workspace_id = ? AND e.run_id IN ? AND e.reference_type = ?", workspaceID, runIDs, "automation_rule").
		Group("e.run_id").Having("COUNT(DISTINCT e.reference_id) = 1").
		Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("resolve proposal flows: %w", err)
	}
	flows := make(map[string]*model.DocsProposalFlow, len(rows))
	for i := range rows {
		flows[rows[i].RunID] = &rows[i].DocsProposalFlow
	}
	return flows, nil
}

func (r *DocsChangeProposalRepository) ListPendingByDocument(ctx context.Context, workspaceID, documentID string) ([]model.DocsChangeProposal, error) {
	var proposals []model.DocsChangeProposal
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND document_id = ? AND status = ?", workspaceID, documentID, model.DocsChangeProposalStatusPending).
		Order("created_at DESC").
		Find(&proposals).Error; err != nil {
		return nil, fmt.Errorf("list docs change proposals: %w", err)
	}
	return proposals, nil
}

func (r *DocsChangeProposalRepository) Resolve(ctx context.Context, workspaceID, id, status, actorID string) error {
	return r.ResolveTx(ctx, r.db, workspaceID, id, status, actorID)
}

// ResolveTx resolves a pending proposal using tx, so the status change can
// share a transaction with the content change it records.
func (r *DocsChangeProposalRepository) ResolveTx(ctx context.Context, tx *gorm.DB, workspaceID, id, status, actorID string) error {
	updates := map[string]any{
		"status":      status,
		"resolved_by": actorID,
		"resolved_at": time.Now().UTC(),
	}
	result := tx.WithContext(ctx).
		Model(&model.DocsChangeProposal{}).
		Where("workspace_id = ? AND id = ? AND status = ?", workspaceID, id, model.DocsChangeProposalStatusPending).
		Updates(updates)
	if err := result.Error; err != nil {
		return fmt.Errorf("resolve docs change proposal: %w", err)
	}
	if result.RowsAffected == 0 {
		return ErrDocsChangeProposalResolved
	}
	return nil
}

func (r *DocsChangeProposalRepository) Transaction(ctx context.Context, fn func(*gorm.DB) error) error {
	return r.db.WithContext(ctx).Transaction(fn)
}
