package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrRebuildChanged = errors.New("improvement rebuild changed")
var ErrRebuildOutdated = errors.New("improvement queue changed since review")

const rebuildSources = "support_improvement_rebuild_sources"

type RebuildSource struct {
	ID, ConversationID, WorkspaceID, RebuildID string
	Seq                                        int
	MailboxID                                  *string
	SourceUpdatedAt, CustomerAt                time.Time
	SegmentStart                               string
	Analysis, Proposal                         json.RawMessage
	Embedding                                  string
	GroupID                                    string
}

func (r *SupportCoverageRepository) ImprovementRebuild(ctx context.Context, ws, id string) (*model.ImprovementRebuild, error) {
	var run model.ImprovementRebuild
	q := r.db.WithContext(ctx).Where("workspace_id=?", ws)
	if id != "" {
		q = q.Where("id=?", id)
	} else {
		q = q.Where("status NOT IN ('discarded','undone')")
	}
	err := q.Order("created_at DESC").Take(&run).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &run, err
}

func (r *SupportCoverageRepository) StartImprovementRebuild(ctx context.Context, ws, user string) (*model.ImprovementRebuild, error) {
	run := &model.ImprovementRebuild{ID: uuid.NewString(), WorkspaceID: ws, RequestedBy: user, Status: model.RebuildQueued, Generation: 1}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(run)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrRebuildChanged
		}
		// Keep the latest undo until a replacement is approved. Discarded and
		// superseded working data has no purpose after that.
		return tx.Exec(`DELETE FROM support_improvement_rebuilds WHERE workspace_id=? AND status IN ('discarded','undone')`, ws).Error
	})
	return run, err
}

// Make every checkpoint conditional on the same step. A lost Temporal
// activity, cancelled preview or late model response cannot advance it twice.
func rebuildStep(db *gorm.DB, run model.ImprovementRebuild) *gorm.DB {
	return db.Model(&model.ImprovementRebuild{}).Where("workspace_id=? AND id=? AND generation=? AND status=? AND processed=? AND compared=?", run.WorkspaceID, run.ID, run.Generation, run.Status, run.Processed, run.Compared)
}
func updateRebuild(db *gorm.DB, run model.ImprovementRebuild, changes map[string]any) error {
	result := rebuildStep(db, run).Updates(changes)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrRebuildChanged
	}
	return nil
}

func (r *SupportCoverageRepository) ChangeImprovementRebuild(ctx context.Context, run model.ImprovementRebuild, action string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current model.ImprovementRebuild
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("workspace_id=? AND id=? AND generation=?", run.WorkspaceID, run.ID, run.Generation).Take(&current).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrRebuildChanged
		}
		if err != nil {
			return err
		}
		switch action {
		case "discard":
			switch current.Status {
			case model.RebuildQueued, model.RebuildAnalyzing, model.RebuildReconciling, model.RebuildReady, model.RebuildFailed:
				if err := updateRebuild(tx, current, map[string]any{"status": model.RebuildDiscarded}); err != nil {
					return err
				}
				return clearRebuildWork(tx, current)
			}
		case "resume", "refresh":
			if (action == "resume" && current.Status != model.RebuildFailed) || (action == "refresh" && current.Status != model.RebuildReady) {
				return ErrRebuildChanged
			}
			status := model.RebuildAnalyzing
			if current.Total == 0 {
				status = model.RebuildQueued
			}
			return updateRebuild(tx, current, map[string]any{"generation": current.Generation + 1, "status": status, "failure": "", "compared": 0, "snapshot": ""})
		}
		return ErrRebuildChanged
	})
}

func clearRebuildWork(tx *gorm.DB, run model.ImprovementRebuild) error {
	if err := tx.Exec("DELETE FROM support_improvement_rebuild_previous WHERE workspace_id=? AND rebuild_id=?", run.WorkspaceID, run.ID).Error; err != nil {
		return err
	}
	return tx.Exec("DELETE FROM support_improvement_rebuild_sources WHERE workspace_id=? AND rebuild_id=?", run.WorkspaceID, run.ID).Error
}

func (r *SupportCoverageRepository) FailImprovementRebuild(ctx context.Context, run model.ImprovementRebuild, reason string) error {
	return updateRebuild(r.db.WithContext(ctx), run, map[string]any{"status": model.RebuildFailed, "failure": reason})
}

// The partition boundaries mirror coverageConversationSegments. Order by
// the last customer contribution, with stable ties. A reopened thread may
// therefore appear at several different points in the replay.
func (r *SupportCoverageRepository) PrepareImprovementRebuild(ctx context.Context, run model.ImprovementRebuild, settled, quiet time.Time) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := updateRebuild(tx, run, map[string]any{"status": model.RebuildAnalyzing}); err != nil {
			return err
		}
		result := tx.Exec(`WITH messages AS (
   SELECT c.id AS cid,c.mailbox_id,c.updated_at,m.created_at,m.id,m.sender_type,m.is_internal,m.message_type,
     count(*) FILTER (WHERE m.message_type='system' AND m.system_event_type=?)
       OVER(PARTITION BY c.id ORDER BY m.created_at,m.id) AS segment
   FROM support_conversations c JOIN support_messages m ON m.workspace_id=c.workspace_id AND m.conversation_id=c.id
   WHERE c.workspace_id=? AND c.merged_into_id IS NULL AND c.status<>? AND m.deleted_at IS NULL AND `+NotSampleDataSQL("c.id")+`
     AND c.updated_at < ? AND (c.status=? OR c.updated_at < ?)
  ), exchanges AS (
    SELECT cid,mailbox_id,updated_at, (array_agg(id ORDER BY created_at,id))[1] AS start_id,
       max(created_at) FILTER(WHERE sender_type='customer') AS customer_at
    FROM messages WHERE NOT is_internal AND message_type<>'system'
    GROUP BY cid,mailbox_id,updated_at,segment
  )
  INSERT INTO support_improvement_rebuild_sources(workspace_id,rebuild_id,seq,conversation_id,mailbox_id,source_updated_at,segment_start,customer_at)
  SELECT ?,?,row_number() OVER (ORDER BY customer_at,cid,start_id),cid,mailbox_id,updated_at,start_id,customer_at
  FROM exchanges WHERE customer_at IS NOT NULL`, model.SystemEventResolved, run.WorkspaceID, model.SupportConversationStatusSpam, settled, model.SupportConversationStatusResolved, quiet, run.WorkspaceID, run.ID)
		if result.Error != nil {
			return result.Error
		}
		return tx.Model(&model.ImprovementRebuild{}).Where("workspace_id=? AND id=?", run.WorkspaceID, run.ID).Update("total", result.RowsAffected).Error
	})
}

func (r *SupportCoverageRepository) NextRebuildSource(ctx context.Context, run model.ImprovementRebuild) (RebuildSource, error) {
	var item RebuildSource
	q := r.db.WithContext(ctx).Table(rebuildSources).Where("workspace_id=? AND rebuild_id=?", run.WorkspaceID, run.ID)
	if run.Status == model.RebuildReconciling {
		q = q.Where("group_id IS NOT NULL AND NOT excluded AND NOT compared").Order("seq")
	} else {
		q = q.Where("seq=?", run.Processed+1)
	}
	err := q.Take(&item).Error
	return item, err
}

func (r *SupportCoverageRepository) RebuildConversation(ctx context.Context, item RebuildSource) (*model.SupportConversation, error) {
	var c model.SupportConversation
	err := r.db.WithContext(ctx).Where("workspace_id=? AND id=? AND updated_at=? AND mailbox_id IS NOT DISTINCT FROM ? AND merged_into_id IS NULL AND status<>?", item.WorkspaceID, item.ConversationID, item.SourceUpdatedAt, item.MailboxID, model.SupportConversationStatusSpam).Where(NotSampleDataSQL("support_conversations.id")).Take(&c).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &c, err
}

func (r *SupportCoverageRepository) SaveRebuildSource(ctx context.Context, run model.ImprovementRebuild, item RebuildSource, w *CoverageObservationWrite, normalized string, exclude bool) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		changes := map[string]any{"processed": run.Processed + 1}
		fields := map[string]any{"excluded": exclude}
		if exclude {
			changes["excluded"] = run.Excluded + 1
		}
		if w != nil {
			if w.Analysis.WorkspaceID != run.WorkspaceID || w.Analysis.ID != item.ID || w.Analysis.ConversationID != item.ConversationID {
				return ErrRebuildChanged
			}
			analysis, err := json.Marshal(w.Analysis)
			if err != nil {
				return err
			}
			fields["analysis"] = string(analysis)
			if w.Target.ID != "" {
				fields["normalized_need"] = normalized
				fields["group_id"] = item.GroupID
				fields["original_group_id"] = item.GroupID
				fields["is_seed"] = w.Create
				if w.Analysis.Embedding != "" {
					fields["embedding"] = w.Analysis.Embedding
				}
				w.Evidence.ID = uuid.NewString()
				evidence, err := json.Marshal(w.Evidence)
				if err != nil {
					return err
				}
				fields["evidence"] = string(evidence)
				fields["fingerprint"] = w.Fingerprint
				proposal, err := json.Marshal(w.Target)
				if err != nil {
					return err
				}
				fields["proposal"] = string(proposal)
				if w.Create {
					changes["groups"] = run.Groups + 1
				}
			}
		}
		if err := updateRebuild(tx, run, changes); err != nil {
			return err
		}
		result := tx.Table(rebuildSources).Where("workspace_id=? AND rebuild_id=? AND seq=? AND id=?", run.WorkspaceID, run.ID, run.Processed+1, item.ID).Updates(fields)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrRebuildChanged
		}
		return nil
	})
}

// RebuildCandidates shortlists earlier seeds in the same mailbox. The title
// can recover a match when paraphrases have distant vectors. The service
// still checks semantic family, action targets and an independent verdict.
func (r *SupportCoverageRepository) RebuildCandidates(ctx context.Context, item RebuildSource, search CoverageObservationSearch, fix string) ([]RebuildSource, error) {
	const title = "lower(btrim(regexp_replace(proposal->>'title', '[[:space:]]+', ' ', 'g')))"
	q := r.db.WithContext(ctx).Table(rebuildSources).Select("group_id,analysis").
		Where("workspace_id=? AND rebuild_id=? AND mailbox_id IS NOT DISTINCT FROM ? AND seq<? AND is_seed AND NOT excluded", item.WorkspaceID, item.RebuildID, item.MailboxID, item.Seq).
		Where("analysis->>'primary_recommendation_type'=?", fix)
	if search.CustomerGoal != "" {
		// Filter before LIMIT so unrelated requests for the same tool cannot
		// crowd an older matching correction out of the shortlist.
		q = q.Where("COALESCE(proposal->'metadata'->>'customer_goal','') IN ('', ?)", search.CustomerGoal)
	}
	predicate := "normalized_need=?"
	order := "normalized_need=? DESC"
	args := []any{search.NormalizedNeed}
	if search.NormalizedTitle != "" {
		predicate += " OR " + title + "=?"
		order += ", " + title + "=? DESC"
		args = append(args, search.NormalizedTitle)
	}
	if search.CorrectionKey != "" {
		const correction = "proposal->'metadata'->>'correction_key'=?"
		predicate += " OR " + correction
		order += ", " + correction + " DESC NULLS LAST"
		args = append(args, search.CorrectionKey)
	}
	if len(search.FixHints) != 0 {
		const hint = "jsonb_exists_any(proposal->'metadata'->'fix_hints', string_to_array(?, ','))"
		predicate += " OR " + hint
		order += ", " + hint + " DESC NULLS LAST"
		args = append(args, strings.Join(search.FixHints, ","))
	}
	orderArgs := append([]any{}, args...)
	if search.Dimensions > 0 {
		predicate += " OR (embedding <=> ?::vector)<=?"
		args = append(args, search.Embedding, 1-search.MinimumSimilarity+1e-5)
		order += ", embedding <=> ?::vector"
		orderArgs = append(orderArgs, search.Embedding)
	}
	var rows []RebuildSource
	err := q.Where("("+predicate+")", args...).Clauses(clause.OrderBy{Expression: clause.Expr{
		SQL: order + ", seq", Vars: orderArgs,
	}}).Limit(24).Find(&rows).Error
	return rows, err
}

// This query is used both when planning and under the approval lock.
// Require a complete replay of every source. A missing, active or moved
// thread cannot provide evidence for retiring a live item.
const rebuildProtection = `CASE
  WHEN g.status <> 'open' OR g.status_changed_by IS NOT NULL OR g.closed_at IS NOT NULL THEN 'A previous status decision is preserved.'
  WHEN g.result_document_id IS NOT NULL OR g.issue_resolved IS NOT NULL THEN 'This item has a recorded outcome or document.'
  WHEN EXISTS (SELECT 1 FROM support_coverage_gap_articles ga WHERE ga.workspace_id=g.workspace_id AND ga.gap_id=g.id
     AND ga.document_id IS DISTINCT FROM g.nearest_content_document_id) THEN 'There are additional articles linked to this item.'
  WHEN EXISTS (SELECT 1 FROM support_coverage_recommendations cr WHERE cr.workspace_id=g.workspace_id AND cr.gap_id=g.id AND cr.status <> 'open') THEN 'Work has started on a recommendation.'
  WHEN EXISTS (SELECT 1 FROM support_gap_suggestions s WHERE s.workspace_id=g.workspace_id AND s.gap_id=g.id) THEN 'This item has a saved suggestion or draft.'
  WHEN EXISTS (SELECT 1 FROM support_improvement_follows f WHERE f.workspace_id=g.workspace_id AND f.gap_id=g.id) THEN 'Someone is following this item.'
  WHEN EXISTS (SELECT 1 FROM dock_chats d WHERE d.workspace_id=g.workspace_id AND d.coverage_gap_id=g.id) THEN 'An Ask Agent chat is linked to this item.'
  WHEN EXISTS (SELECT 1 FROM agent_runs r WHERE r.workspace_id=g.workspace_id AND r.target_type='support_coverage_gap' AND r.target_id=g.id) THEN 'An agent has worked on this item.'
  WHEN EXISTS (SELECT 1 FROM support_coverage_gap_pair_decisions p WHERE p.workspace_id=g.workspace_id AND p.decided_by IS NOT NULL AND g.id IN (p.gap_a_id,p.gap_b_id)) THEN 'A previous grouping decision is preserved.'
  WHEN NOT EXISTS (SELECT 1 FROM support_gap_evidence e WHERE e.workspace_id=g.workspace_id AND e.gap_id=g.id) THEN 'There is no source evidence to recheck.'
  WHEN EXISTS (
    SELECT 1 FROM support_gap_evidence e LEFT JOIN support_conversations c ON c.workspace_id=e.workspace_id AND c.id=e.conversation_id
    WHERE e.workspace_id=g.workspace_id AND e.gap_id=g.id AND (
      c.linked_task_id IS NOT NULL
      OR EXISTS (SELECT 1 FROM crm_associations a WHERE a.workspace_id=c.workspace_id AND (
         (a.from_object_type='support_conversation' AND a.from_object_id=c.id AND a.to_object_type='task')
         OR (a.to_object_type='support_conversation' AND a.to_object_id=c.id AND a.from_object_type='task')))
 )) THEN 'A source conversation is linked to a task.'
  WHEN EXISTS (
    SELECT 1 FROM support_gap_evidence e LEFT JOIN support_conversations c ON c.workspace_id=e.workspace_id AND c.id=e.conversation_id
    WHERE e.workspace_id=g.workspace_id AND e.gap_id=g.id AND (
      c.id IS NULL OR c.status='spam' OR c.merged_into_id IS NOT NULL
      OR NOT EXISTS (SELECT 1 FROM support_improvement_rebuild_sources i
         WHERE i.workspace_id=c.workspace_id AND i.rebuild_id=? AND i.conversation_id=c.id AND NOT i.excluded)
      OR EXISTS (SELECT 1 FROM support_improvement_rebuild_sources i
         WHERE i.workspace_id=c.workspace_id AND i.rebuild_id=? AND i.conversation_id=c.id AND i.excluded)
    )
  ) THEN 'Some evidence is unavailable or could not be rechecked.'
END`

func rebuildInventory(tx *gorm.DB, run model.ImprovementRebuild) *gorm.DB {
	q := tx.Table("support_coverage_gaps g").
		Where("g.workspace_id=? AND g.status IN ('open','done','rejected')", run.WorkspaceID).
		Where(`NOT EXISTS (SELECT 1 FROM support_gap_evidence e LEFT JOIN support_conversations c ON c.id=e.conversation_id AND c.workspace_id=e.workspace_id
   WHERE e.workspace_id=g.workspace_id AND e.gap_id=g.id AND e.conversation_id IS NOT NULL AND (c.id IS NULL OR c.status='spam' OR c.merged_into_id IS NOT NULL))`)
	return applyHideRawEventDetectionGaps(q, "g").Select("g.id,g.status,g.xmin::text AS version, ("+rebuildProtection+") IS NULL AS retire", run.ID, run.ID)
}

const invalidRebuildSource = `NOT EXISTS (
 SELECT 1 FROM support_conversations c WHERE c.workspace_id=i.workspace_id AND c.id=i.conversation_id
 AND c.merged_into_id IS NULL AND c.status<>'spam' AND c.updated_at=i.source_updated_at
 AND c.mailbox_id IS NOT DISTINCT FROM i.mailbox_id
 AND NOT EXISTS (SELECT 1 FROM sample_data_items d WHERE d.entity_id=c.id)
 AND NOT EXISTS (
   SELECT 1 FROM support_messages m JOIN support_improvement_rebuilds r ON r.id=i.rebuild_id AND r.workspace_id=m.workspace_id
   WHERE m.workspace_id=c.workspace_id AND m.conversation_id=c.id
   AND greatest(m.updated_at,m.created_at,m.deleted_at) > r.created_at))`

// A stale preview must never retire a newly edited issue or cross an
// inbox boundary. Include evidence and work that can change without a gap
// timestamp bump. No transcript is part of the revision token.
func rebuildSnapshot(tx *gorm.DB, run model.ImprovementRebuild) (string, error) {
	var snapshot string
	err := tx.Raw(`SELECT md5(COALESCE(string_agg(concat_ws('/',g.id,g.version,g.retire,
 (SELECT string_agg(e.id::text||e.xmin::text,',' ORDER BY e.id) FROM support_gap_evidence e WHERE e.workspace_id=? AND e.gap_id=g.id),
 (SELECT string_agg(ga.document_id::text,',' ORDER BY ga.document_id) FROM support_coverage_gap_articles ga WHERE ga.workspace_id=? AND ga.gap_id=g.id)
 ),';' ORDER BY g.id),'')) FROM (?) g`, run.WorkspaceID, run.WorkspaceID, rebuildInventory(tx, run)).Scan(&snapshot).Error
	return snapshot, err
}

func (r *SupportCoverageRepository) BeginRebuildReview(ctx context.Context, run model.ImprovementRebuild) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		ws, id := run.WorkspaceID, run.ID
		if err := tx.Exec(`UPDATE support_improvement_rebuild_sources i SET excluded=true WHERE i.workspace_id=? AND i.rebuild_id=? AND `+invalidRebuildSource, ws, id).Error; err != nil {
			return err
		}
		if err := tx.Exec(`UPDATE support_improvement_rebuild_sources i SET compared=false,matched_id=NULL,group_id=original_group_id
    WHERE i.workspace_id=? AND i.rebuild_id=?`, ws, id).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM support_improvement_rebuild_previous WHERE workspace_id=? AND rebuild_id=?", ws, id).Error; err != nil {
			return err
		}
		if err := tx.Exec(`INSERT INTO support_improvement_rebuild_previous(workspace_id,rebuild_id,gap_id,retire)
     SELECT ?,?,id,retire FROM (?) g WHERE status='open'`, ws, id, rebuildInventory(tx, run)).Error; err != nil {
			return err
		}
		var counts struct{ Excluded, Groups, Preserved, Retired int }
		if err := tx.Raw(`SELECT
    (SELECT count(*) FROM support_improvement_rebuild_sources WHERE rebuild_id=? AND excluded) AS excluded,
    (SELECT count(*) FROM support_improvement_rebuild_sources WHERE rebuild_id=? AND NOT excluded AND group_id IS NOT NULL) AS groups,
    count(*) FILTER(WHERE retire) AS retired,count(*) FILTER(WHERE NOT retire) AS preserved
    FROM support_improvement_rebuild_previous WHERE workspace_id=? AND rebuild_id=?`, id, id, ws, id).Scan(&counts).Error; err != nil {
			return err
		}
		snapshot, err := rebuildSnapshot(tx, run)
		if err != nil {
			return err
		}
		return updateRebuild(tx, run, map[string]any{"status": model.RebuildReconciling, "compared": 0, "snapshot": snapshot, "added": 0, "retired": counts.Retired, "preserved": counts.Preserved, "groups": counts.Groups, "excluded": counts.Excluded})
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
}

func (r *SupportCoverageRepository) CompareRebuildSource(ctx context.Context, run model.ImprovementRebuild, item RebuildSource, match *string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := updateRebuild(tx, run, map[string]any{"compared": run.Compared + 1}); err != nil {
			return err
		}
		result := tx.Table(rebuildSources).Where("workspace_id=? AND rebuild_id=? AND seq=? AND NOT compared", run.WorkspaceID, run.ID, item.Seq).Updates(map[string]any{"compared": true, "matched_id": match})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrRebuildChanged
		}
		return nil
	})
}

func (r *SupportCoverageRepository) FinishRebuildReview(ctx context.Context, run model.ImprovementRebuild) error {
	if run.Processed != run.Total || run.Compared != run.Groups || run.Status != model.RebuildReconciling {
		return ErrRebuildChanged
	}
	// Each report was independently checked against protected work. A
	// same-fix verdict alone can never transfer an ignore or resolution.
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`WITH ranked AS (
            SELECT seq, first_value((proposal->>'id')::uuid) OVER w AS target, row_number() OVER w AS n
            FROM support_improvement_rebuild_sources
            WHERE workspace_id=? AND rebuild_id=? AND compared AND NOT excluded
            WINDOW w AS (PARTITION BY original_group_id,matched_id ORDER BY seq)
        ) UPDATE support_improvement_rebuild_sources i SET group_id=r.target,is_seed=(r.n=1)
        FROM ranked r WHERE i.workspace_id=? AND i.rebuild_id=? AND i.seq=r.seq`, run.WorkspaceID, run.ID, run.WorkspaceID, run.ID).Error; err != nil {
			return err
		}
		var counts struct{ Groups, Added int }
		if err := tx.Raw(`SELECT count(*) AS groups,count(*) FILTER(WHERE matched_id IS NULL) AS added
          FROM support_improvement_rebuild_sources WHERE workspace_id=? AND rebuild_id=? AND is_seed AND NOT excluded`, run.WorkspaceID, run.ID).Scan(&counts).Error; err != nil {
			return err
		}
		return updateRebuild(tx, run, map[string]any{"status": model.RebuildReady, "added": counts.Added, "groups": counts.Groups, "compared": counts.Groups})
	})
}
