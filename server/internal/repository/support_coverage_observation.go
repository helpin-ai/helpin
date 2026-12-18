package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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
	// Only an unchanged revision or a confirmed repeat can stay ignored.
	IgnoredMatch bool
	Version      int64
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

// ObservationTarget resolves the current gap and its last analysis fingerprint.
// Follow the evidence if a manual merge moved it within this workspace.
func (r *SupportCoverageRepository) ObservationTarget(ctx context.Context, ws, analysisID, issueKey, sourceKey string) (*model.SupportCoverageGap, string, error) {
	var row struct {
		model.SupportCoverageGap
		Fingerprint string
	}
	err := r.db.WithContext(ctx).Table("support_coverage_observation_revisions v").
		Select("g.*, v.fingerprint").
		Joins("JOIN support_gap_evidence e ON e.workspace_id = v.workspace_id AND e.id = v.evidence_id AND e.conversation_id = v.conversation_id").
		Joins("JOIN support_coverage_gaps g ON g.workspace_id = e.workspace_id AND g.id = e.gap_id").
		Where("v.workspace_id = ? AND v.analysis_id = ? AND v.issue_key = ?", ws, analysisID, issueKey).
		Order("v.revision DESC").Limit(1).Scan(&row).Error
	if err != nil {
		return nil, "", err
	}
	if row.ID != "" {
		return &row.SupportCoverageGap, row.Fingerprint, nil
	}
	gap, err := r.FindGapByEvidenceSourceKey(ctx, ws, sourceKey)
	return gap, "", err
}

// CompatibleObservationGaps keeps the same inbox boundary before model I/O
// and at commit. A moved, deleted, merged or spam source makes a candidate
// ineligible. Evidence-free signals carry no permission to combine audiences.
func (r *SupportCoverageRepository) CompatibleObservationGaps(ctx context.Context, ws, thread string, items []model.SupportCoverageGapListItem) ([]model.SupportCoverageGapListItem, error) {
	if len(items) == 0 {
		return nil, nil
	}
	if r.db.Dialector.Name() == "sqlite" && !r.db.Migrator().HasColumn("support_conversations", "mailbox_id") {
		// Focused in-memory tests have no inbox schema.
		return items, nil
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		if item.WorkspaceID == ws {
			ids = append(ids, item.ID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	var allowed []string
	err := r.db.WithContext(ctx).Table("support_gap_evidence AS e").
		Joins("JOIN support_conversations src ON src.workspace_id=e.workspace_id AND src.id=? AND src.merged_into_id IS NULL AND src.status <> ?", thread, model.SupportConversationStatusSpam).
		Joins("LEFT JOIN support_conversations dest ON dest.workspace_id=e.workspace_id AND dest.id=e.conversation_id AND dest.merged_into_id IS NULL AND dest.status <> ?", model.SupportConversationStatusSpam).
		Where("e.workspace_id=? AND e.gap_id IN ? AND (e.conversation_id IS NOT NULL OR e.evidence_type=?)", ws, ids, model.SupportCoverageGapSourceDailyConversationAnalysis).
		Group("e.gap_id").
		Having("COUNT(*)=SUM(CASE WHEN dest.id IS NOT NULL AND dest.mailbox_id IS NOT DISTINCT FROM src.mailbox_id THEN 1 ELSE 0 END)").
		Pluck("e.gap_id", &allowed).Error
	if err != nil {
		return nil, fmt.Errorf("read coverage inbox scope: %w", err)
	}
	byID := make(map[string]bool, len(allowed))
	for _, id := range allowed {
		byID[id] = true
	}
	out := make([]model.SupportCoverageGapListItem, 0, len(allowed))
	for _, item := range items {
		if item.WorkspaceID == ws && byID[item.ID] {
			out = append(out, item)
		}
	}
	return out, nil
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
		// A revision may reuse an old evidence ID after an inbox move.
		// Lock the current audience while checking both new and existing
		// evidence, not just inserts. An invalid source rolls back creation.
		if tx.Dialector.Name() == "postgres" {
			var readable []string
			threads := tx.Model(&model.SupportGapEvidence{}).Select("conversation_id").Where("workspace_id=? AND gap_id=? AND conversation_id IS NOT NULL", ws, e.GapID)
			if err := tx.Table("support_conversations").Clauses(clause.Locking{Strength: "SHARE"}).
				Where("workspace_id=? AND merged_into_id IS NULL AND status<>? AND (id=? OR id IN (?))", ws, model.SupportConversationStatusSpam, a.ConversationID, threads).
				Order("id ASC").Pluck("id", &readable).Error; err != nil {
				return err
			}
			if !slices.Contains(readable, a.ConversationID) {
				return errors.New("coverage source conversation unavailable")
			}
		}
		if !link.Created {
			if link.Gap.Status == model.SupportCoverageGapStatusRejected && !w.IgnoredMatch {
				return ErrCoverageCandidatesChanged
			}
			candidates, scopeErr := repo.CompatibleObservationGaps(ctx, ws, a.ConversationID, []model.SupportCoverageGapListItem{{SupportCoverageGap: link.Gap}})
			if scopeErr != nil {
				return scopeErr
			}
			if len(candidates) != 1 {
				return ErrCoverageCandidatesChanged
			}
		}
		var prior model.SupportGapEvidence
		err = tx.Where("workspace_id = ? AND conversation_id = ? AND gap_id = ? AND evidence_type = ?", ws, a.ConversationID, e.GapID, e.EvidenceType).
			Order("created_at ASC, id ASC").Take(&prior).Error
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			if !link.Created && link.Gap.Status != model.SupportCoverageGapStatusOpen &&
				link.Gap.Status != model.SupportCoverageGapStatusDone && link.Gap.Status != model.SupportCoverageGapStatusRejected {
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
				if err := repo.recordLockedRecurrence(ctx, ws, &link.Gap, seen); err != nil {
					return err
				}
			}
		case err != nil:
			return err
		default:
			e.ID = prior.ID
			if w.CustomerAt != nil && w.CustomerAt.After(link.Gap.LastSeenAt) {
				if err := tx.Model(&model.SupportCoverageGap{}).Where("workspace_id=? AND id=?", ws, e.GapID).Update("last_seen_at", *w.CustomerAt).Error; err != nil {
					return err
				}
			}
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
			if stored.GapID != nil && *stored.GapID == e.GapID {
				return nil
			}
			if stored.GapID != nil && *stored.GapID != e.GapID {
				return ErrCoverageCandidatesChanged
			}
			return NewSupportCoverageAnalysisRepository(tx).SetConversationAnalysisGap(ctx, ws, a.ID, e.GapID, a.PrimaryRecommendationType)
		}
		return nil
	})
	if err != nil {
		return CoverageObservationLink{}, fmt.Errorf("link observation: %w", err)
	}
	return link, nil
}
