package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// ErrInvalidGapDecision indicates a contradictory or unsupported status request.
var ErrInvalidGapDecision = errors.New("invalid improvement status or resolution flag")

type coverageDecision struct {
	status       string
	from         string
	actor        string
	document     string
	runCreatedAt time.Time
	reason       *string
	follow       bool
}

// UpdateGapStatus handles the legacy status endpoint. The flag is optional,
// but it can never override the team's decision.
func (r *SupportCoverageRepository) UpdateGapStatus(ctx context.Context, ws, id, actor string, req model.SupportCoverageStatusUpdate) error {
	if req.IssueResolved != nil && *req.IssueResolved != (req.Status == model.SupportCoverageGapStatusDone) {
		return ErrInvalidGapDecision
	}
	if req.RejectionReason != nil && (req.Status != model.SupportCoverageGapStatusRejected || len([]rune(strings.TrimSpace(*req.RejectionReason))) > 500) {
		return ErrInvalidGapDecision
	}
	switch req.Status {
	case model.SupportCoverageGapStatusOpen:
		// Never guess whether a stale client meant to undo Ignore or Resolve.
		return r.RestoreImprovement(ctx, ws, actor, id, req.FromStatus)
	case model.SupportCoverageGapStatusDone, model.SupportCoverageGapStatusRejected:
		if req.FromStatus != "" && req.FromStatus != model.SupportCoverageGapStatusOpen {
			return ErrGapAlreadyClosed
		}
	default:
		return ErrInvalidGapDecision
	}
	return r.applyCoverageDecision(ctx, ws, id, coverageDecision{
		status: req.Status, actor: actor, from: req.FromStatus, reason: req.RejectionReason,
	})
}

// ResolveImprovement retains the reviewer's personal follow without letting
// it determine the shared queue.
func (r *SupportCoverageRepository) ResolveImprovement(ctx context.Context, ws, actor, id string) error {
	return r.applyCoverageDecision(ctx, ws, id, coverageDecision{status: model.SupportCoverageGapStatusDone, actor: actor, follow: true})
}

// MarkGapDone records an explicit document resolution and its link atomically.
func (r *SupportCoverageRepository) MarkGapDone(ctx context.Context, ws, id, document string, runCreatedAt time.Time) error {
	if strings.TrimSpace(document) == "" {
		return ErrInvalidGapDecision
	}
	return r.applyCoverageDecision(ctx, ws, id, coverageDecision{
		status: model.SupportCoverageGapStatusDone, document: document, runCreatedAt: runCreatedAt,
	})
}

// MarkGapRejected ignores an open issue without counting it as resolved.
func (r *SupportCoverageRepository) MarkGapRejected(ctx context.Context, ws, id, actor string, reason *string) error {
	return r.applyCoverageDecision(ctx, ws, id, coverageDecision{status: model.SupportCoverageGapStatusRejected, actor: actor, reason: reason})
}

// RestoreImprovement only reverses the decision the operator actually saw.
func (r *SupportCoverageRepository) RestoreImprovement(ctx context.Context, ws, actor, id, from string) error {
	if from != model.SupportCoverageGapStatusDone && from != model.SupportCoverageGapStatusRejected {
		return ErrGapAlreadyClosed
	}
	return r.applyCoverageDecision(ctx, ws, id, coverageDecision{status: model.SupportCoverageGapStatusOpen, from: from, actor: actor})
}

// LinkOpenGapDocument records a draft or handoff without closing the issue.
// If a teammate has already acted, a late draft must not change their decision.
func (r *SupportCoverageRepository) LinkOpenGapDocument(ctx context.Context, ws, id, document string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		gap, err := lockedCoverageGap(tx, ws, id)
		if err != nil {
			return err
		}
		if gap.Status != model.SupportCoverageGapStatusOpen {
			return ErrGapAlreadyClosed
		}
		return r.WithTx(tx).linkDecisionDocument(ctx, ws, id, document)
	})
}

func lockedCoverageGap(tx *gorm.DB, ws, id string) (*model.SupportCoverageGap, error) {
	var gap model.SupportCoverageGap
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("id", "status", "status_changed_at", "metadata", "issue_resolved", "result_document_id", "closed_at").
		Where("workspace_id = ? AND id = ?", ws, id).Take(&gap).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrGapAlreadyClosed
	}
	if err != nil {
		return nil, fmt.Errorf("lock coverage gap: %w", err)
	}
	return &gap, nil
}

func (r *SupportCoverageRepository) linkDecisionDocument(ctx context.Context, ws, id, document string) error {
	var doc model.DocsDocument
	err := r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "SHARE"}).Select("id").
		Where("workspace_id = ? AND id = ? AND deleted_at IS NULL", ws, document).Take(&doc).Error
	if err != nil {
		return fmt.Errorf("check improvement document: %w", err)
	}
	return r.LinkGapArticle(ctx, id, document, ws)
}

func (d coverageDecision) validate(gap *model.SupportCoverageGap) error {
	if d.from != "" && d.from != gap.Status {
		return ErrGapAlreadyClosed
	}
	switch d.status {
	case model.SupportCoverageGapStatusOpen:
		if gap.Status == model.SupportCoverageGapStatusDone || gap.Status == model.SupportCoverageGapStatusRejected {
			return nil
		}
	case model.SupportCoverageGapStatusRejected:
		if gap.Status == model.SupportCoverageGapStatusOpen {
			return nil
		}
	case model.SupportCoverageGapStatusDone:
		if gap.Status == model.SupportCoverageGapStatusOpen {
			// A delayed command or terminal replay cannot resolve a new
			// review cycle started after this agent run was created.
			if d.document != "" && gap.StatusChangedAt != nil && !d.runCreatedAt.After(*gap.StatusChangedAt) {
				return ErrGapAlreadyClosed
			}
			return nil
		}
		// A retry can repair a missing link, but cannot change the result.
		if gap.Status == model.SupportCoverageGapStatusDone && (d.document == "" || (gap.ResultDocumentID != nil && *gap.ResultDocumentID == d.document)) {
			return nil
		}
	default:
		return ErrInvalidGapDecision
	}
	return ErrGapAlreadyClosed
}

// All writes share one lock, including the activity snapshot and optional
// follow/document link. A retry preserves the original actor and timestamp.
func (r *SupportCoverageRepository) applyCoverageDecision(ctx context.Context, ws, id string, d coverageDecision) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		gap, err := lockedCoverageGap(tx, ws, id)
		if err != nil {
			return err
		}
		if err := d.validate(gap); err != nil {
			return err
		}
		repo := r.WithTx(tx)
		if d.follow {
			if err := repo.SetImprovementFollow(ctx, ws, d.actor, id, true, "watch"); err != nil {
				return err
			}
		}
		if d.document != "" {
			if err := repo.linkDecisionDocument(ctx, ws, id, d.document); err != nil {
				return err
			}
		}
		q := tx.Model(&model.SupportCoverageGap{}).Where("workspace_id = ? AND id = ? AND status = ?", ws, id, gap.Status)
		if gap.Status == d.status {
			if gap.IssueResolved == nil || !*gap.IssueResolved {
				return q.UpdateColumn("issue_resolved", true).Error
			}
			return nil
		}
		updates, err := d.updates(tx, ws, gap)
		if err != nil {
			return err
		}
		result := q.Updates(updates)
		if result.Error != nil {
			return fmt.Errorf("update coverage decision: %w", result.Error)
		}
		if result.RowsAffected != 1 {
			return ErrGapAlreadyClosed
		}
		return nil
	})
}

func (d coverageDecision) updates(tx *gorm.DB, ws string, gap *model.SupportCoverageGap) (map[string]any, error) {
	now := time.Now().UTC()
	updates := map[string]any{
		"status": d.status, "issue_resolved": d.status == model.SupportCoverageGapStatusDone,
		"status_changed_at": now, "updated_at": now, "status_changed_by": nil,
		"closed_at": nil, "closed_evidence_count": nil, "rejection_reason": nil, "result_document_id": nil,
	}
	if d.actor != "" {
		updates["status_changed_by"] = d.actor
	}
	if d.document != "" {
		updates["result_document_id"] = d.document
	}
	if d.reason != nil {
		updates["rejection_reason"] = strings.TrimSpace(*d.reason)
	}
	if d.status != model.SupportCoverageGapStatusOpen {
		var recent int64
		if err := tx.Model(&model.SupportGapEvidence{}).Where("workspace_id = ? AND gap_id = ? AND created_at > ?", ws, gap.ID, now.AddDate(0, 0, -30)).Count(&recent).Error; err != nil {
			return nil, fmt.Errorf("snapshot coverage evidence: %w", err)
		}
		updates["closed_at"] = now
		updates["closed_evidence_count"] = recent
	}
	// These fields describe a single resolution. Leave source identities,
	// grouping signatures and any unrelated review flags intact.
	meta, err := coverageGapMetadata(gap.Metadata)
	if err != nil {
		return nil, err
	}
	before := len(meta)
	for _, key := range []string{"recurrence_reopened", "recurrence_watch", "post_close_evidence_count", "last_post_close_evidence_at"} {
		delete(meta, key)
	}
	if len(meta) != before {
		updates["metadata"] = mustMarshalRawMessage(meta)
	}
	return updates, nil
}

func coverageGapMetadata(raw json.RawMessage) (map[string]json.RawMessage, error) {
	var metadata map[string]json.RawMessage
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &metadata); err != nil {
			return nil, fmt.Errorf("read coverage metadata: %w", err)
		}
	}
	if metadata == nil {
		metadata = map[string]json.RawMessage{}
	}
	return metadata, nil
}

// MarkGapRecurrenceWatch records later evidence without changing the queue.
// Only an explicit reopen starts a new decision cycle.
func (r *SupportCoverageRepository) MarkGapRecurrenceWatch(ctx context.Context, ws, id string, at time.Time) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		gap, err := lockedCoverageGap(tx, ws, id)
		if err != nil {
			return err
		}
		return r.WithTx(tx).recordLockedRecurrence(ctx, ws, gap, at)
	})
}

func (r *SupportCoverageRepository) recordLockedRecurrence(ctx context.Context, ws string, gap *model.SupportCoverageGap, at time.Time) error {
	if gap.Status != model.SupportCoverageGapStatusDone || gap.ClosedAt == nil || !at.After(*gap.ClosedAt) {
		return nil
	}
	meta, err := coverageGapMetadata(gap.Metadata)
	if err != nil {
		return err
	}
	var count int64
	if raw := meta["post_close_evidence_count"]; len(raw) > 0 && json.Unmarshal(raw, &count) != nil {
		count = 0
	}
	var latest time.Time
	if raw := meta["last_post_close_evidence_at"]; len(raw) > 0 && json.Unmarshal(raw, &latest) == nil && latest.After(at) {
		at = latest
	}
	delete(meta, "recurrence_reopened")
	meta["recurrence_watch"] = json.RawMessage("true")
	meta["post_close_evidence_count"] = mustMarshalRawMessage(count + 1)
	meta["last_post_close_evidence_at"] = mustMarshalRawMessage(at.UTC())
	return r.db.WithContext(ctx).Model(&model.SupportCoverageGap{}).
		Where("workspace_id = ? AND id = ? AND status = ?", ws, gap.ID, model.SupportCoverageGapStatusDone).
		Updates(map[string]any{
			"metadata": mustMarshalRawMessage(meta), "issue_resolved": true,
			"last_seen_at": gorm.Expr("CASE WHEN last_seen_at > ? THEN last_seen_at ELSE ? END", at, at),
		}).Error
}
