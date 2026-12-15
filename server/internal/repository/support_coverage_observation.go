package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// One evidence row identifies a conversation's contribution to a fix. Each
// transcript (including a manual reassessment) can explain several fixes.
type CoverageObservationWrite struct {
	Analysis    model.SupportCoverageConversationAnalysis
	IssueKey    string
	Fingerprint string
	MessageIDs  []string
	CustomerAt  *time.Time
	Evidence    model.SupportGapEvidence
	Target      model.SupportCoverageGap
	Create      bool
	Version     int64
}

type CoverageObservationLink struct {
	Gap               model.SupportCoverageGap
	Created, Inserted bool
}

var ErrCoverageCandidatesChanged = errors.New("coverage candidates changed during matching")

func (r *SupportCoverageRepository) ObservationVersion(ctx context.Context, workspaceID string) (int64, error) {
	var version int64
	err := r.db.WithContext(ctx).Table("support_coverage_observation_revisions").
		Select("COALESCE(MAX(revision), 0)").Where("workspace_id = ?", workspaceID).Scan(&version).Error
	return version, err
}

// Resolve the current gap via the evidence. A manual merge may have moved
// that evidence since the original analysis. Never follow a cross-tenant link.
func (r *SupportCoverageRepository) ObservationTarget(ctx context.Context, ws, analysisID, issueKey, sourceKey string) (*model.SupportCoverageGap, error) {
	var gap model.SupportCoverageGap
	err := r.db.WithContext(ctx).Table("support_coverage_observation_revisions v").
		Select("g.*").
		Joins("JOIN support_gap_evidence e ON e.workspace_id = v.workspace_id AND e.id = v.evidence_id AND e.conversation_id = v.conversation_id").
		Joins("JOIN support_coverage_gaps g ON g.workspace_id = e.workspace_id AND g.id = e.gap_id").
		Where("v.workspace_id = ? AND v.analysis_id = ? AND v.issue_key = ?", ws, analysisID, issueKey).
		Order("v.revision DESC").Limit(1).Scan(&gap).Error
	if err != nil {
		return nil, err
	}
	if gap.ID != "" {
		return &gap, nil
	}
	return r.FindGapByEvidenceSourceKey(ctx, ws, sourceKey)
}

// LinkObservation revalidates the candidate after model I/O. Only writes are
// serialized. A racing writer causes a fresh shortlist, never a second gap.
func (r *SupportCoverageRepository) LinkObservation(ctx context.Context, w CoverageObservationWrite) (CoverageObservationLink, error) {
	var link CoverageObservationLink
	a, e := w.Analysis, w.Evidence
	ws := a.WorkspaceID
	if ws == "" || ws != w.Target.WorkspaceID || ws != e.WorkspaceID || w.Target.ID == "" ||
		a.ID == "" || a.ConversationID == "" || e.ConversationID == nil || *e.ConversationID != a.ConversationID ||
		e.SourceKey == "" || w.IssueKey == "" || w.Fingerprint == "" {
		return link, errors.New("invalid coverage observation")
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if tx.Dialector.Name() == "postgres" {
			if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", "coverage:observations:"+ws).Error; err != nil {
				return err
			}
		}
		repo := r.WithTx(tx)
		version, err := repo.ObservationVersion(ctx, ws)
		if err != nil {
			return err
		}
		if version != w.Version {
			return ErrCoverageCandidatesChanged
		}
		lock := clause.Locking{Strength: "UPDATE"}
		var stored model.SupportCoverageConversationAnalysis
		if err := tx.Clauses(lock).Select("id", "transcript_hash", "analyzer_version", "has_gap", "gap_id", "run_id", "status").
			Where("workspace_id = ? AND id = ? AND conversation_id = ?", ws, a.ID, a.ConversationID).Take(&stored).Error; err != nil {
			return err
		}
		if stored.TranscriptHash != a.TranscriptHash || stored.RunID != a.RunID || !stored.HasGap ||
			stored.AnalyzerVersion != a.AnalyzerVersion || stored.Status != model.SupportCoverageConversationAnalysisStatusAnalyzed {
			return ErrCoverageCandidatesChanged
		}
		if tx.Dialector.Name() == "postgres" {
			var count int64
			if err := tx.Table("support_conversations").Where("workspace_id = ? AND id = ? AND merged_into_id IS NULL", ws, a.ConversationID).Count(&count).Error; err != nil {
				return err
			}
			if count != 1 {
				return errors.New("coverage source conversation unavailable")
			}
		}
		if w.Create {
			gap, created, err := repo.UpsertOpenGapByDedupeKeyNoBump(ctx, &w.Target)
			if err != nil {
				return err
			}
			link.Gap, link.Created = *gap, created
		} else {
			if err := tx.Clauses(lock).Where("workspace_id = ? AND id = ?", ws, w.Target.ID).Take(&link.Gap).Error; err != nil {
				return err
			}
			if link.Gap.Status != w.Target.Status || !link.Gap.UpdatedAt.Equal(w.Target.UpdatedAt) {
				return ErrCoverageCandidatesChanged
			}
		}
		e.GapID = link.Gap.ID
		var prior model.SupportGapEvidence
		err = tx.Where("workspace_id = ? AND conversation_id = ? AND gap_id = ? AND evidence_type = ?", ws, a.ConversationID, e.GapID, e.EvidenceType).
			Order("created_at ASC, id ASC").Take(&prior).Error
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			if !link.Created && link.Gap.Status != model.SupportCoverageGapStatusOpen && link.Gap.Status != model.SupportCoverageGapStatusDone {
				return ErrCoverageCandidatesChanged
			}
			inserted, err := repo.CreateEvidenceIfAbsent(ctx, &e)
			if err != nil {
				return err
			}
			if !inserted {
				return ErrCoverageCandidatesChanged
			}
			link.Inserted = true
			seen := a.CreatedAt
			if w.CustomerAt != nil {
				seen = *w.CustomerAt
			}
			if seen.IsZero() {
				seen = e.CreatedAt
			}
			if err := repo.IncrementGapEvidenceAfterInsert(ctx, ws, e.GapID, seen); err != nil {
				return err
			}
			if link.Gap.Status == model.SupportCoverageGapStatusDone && link.Gap.ClosedAt != nil && seen.After(*link.Gap.ClosedAt) {
				if err := repo.MarkGapRecurrenceWatch(ctx, ws, e.GapID, seen); err != nil {
					return err
				}
			}
		case err != nil:
			return err
		default:
			e.ID = prior.ID
		}
		ids, err := json.Marshal(append([]string{}, w.MessageIDs...))
		if err != nil {
			return err
		}
		if err := tx.Exec(`INSERT INTO support_coverage_observation_revisions
          (workspace_id, conversation_id, analysis_id, evidence_id, issue_key, fingerprint, message_ids, customer_at)
          VALUES (?, ?, ?, ?, ?, ?, ?, ?)
          ON CONFLICT (workspace_id, analysis_id, issue_key, fingerprint) DO NOTHING`,
			ws, a.ConversationID, a.ID, e.ID, w.IssueKey, w.Fingerprint, string(ids), w.CustomerAt).Error; err != nil {
			return err
		}
		// Retain the legacy primary pointer for Coverage Gaps. Additional
		// issues are joined via the revision table only.
		if w.IssueKey == "primary" {
			if stored.GapID != nil && *stored.GapID != e.GapID {
				return ErrCoverageCandidatesChanged
			}
			return NewSupportCoverageAnalysisRepository(tx).SetConversationAnalysisGap(ctx, a.ID, e.GapID, a.PrimaryRecommendationType)
		}
		return nil
	})
	if err != nil {
		return CoverageObservationLink{}, fmt.Errorf("link observation: %w", err)
	}
	return link, nil
}
