package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Publish the reviewed rows as a single transaction. No model calls or
// network lookups are allowed between checking the snapshot and committing.
// Both the run ID and generation are required, so a stale browser cannot
// approve a different preview. The observation lock is shared with daily runs.
func (r *SupportCoverageRepository) PublishImprovementRebuild(ctx context.Context, ws, id string, generation int, undo bool) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", "coverage:observations:"+ws).Error; err != nil {
			return err
		}
		var run model.ImprovementRebuild
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("workspace_id=? AND status NOT IN ('discarded','undone')", ws).Order("created_at DESC").Take(&run).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrRebuildChanged
		}
		if err != nil {
			return err
		}
		if run.ID != id || run.Generation != generation || run.Snapshot == "" || run.Processed != run.Total || run.Compared != run.Groups ||
			(undo && run.Status != model.RebuildApplied) || (!undo && run.Status != model.RebuildReady) {
			return ErrRebuildChanged
		}
		// Lock the conversation audience and affected gaps in a stable order.
		if err := tx.Exec(`SELECT c.id FROM support_conversations c WHERE c.workspace_id=? AND c.id IN
   (SELECT conversation_id FROM support_improvement_rebuild_sources WHERE rebuild_id=? AND NOT excluded)
   ORDER BY c.id FOR SHARE`, ws, id).Error; err != nil {
			return err
		}
		if err := tx.Exec(`SELECT id FROM support_coverage_gaps WHERE workspace_id=? AND (status IN ('open','done','rejected') OR id IN
    (SELECT gap_id FROM support_improvement_rebuild_previous WHERE rebuild_id=? AND retire)) ORDER BY id FOR UPDATE`, ws, id).Error; err != nil {
			return err
		}
		if err := validateRebuildSnapshot(tx, run); err != nil {
			return err
		}
		if undo {
			return undoRebuild(tx, run)
		}
		if run.Added+run.Retired+run.Groups == 0 {
			return ErrRebuildChanged
		}
		if err := publishRebuild(tx, run); err != nil {
			return err
		}
		snapshot, err := rebuildSnapshot(tx, run)
		if err != nil {
			return err
		}
		if err := tx.Exec(`DELETE FROM support_improvement_rebuilds WHERE workspace_id=? AND status='applied' AND id<>?`, ws, id).Error; err != nil {
			return err
		}

		// Undo only needs IDs, source versions and prior counters. Do not
		// retain a second copy of diagnoses or embeddings after publication.
		if err := tx.Exec(`UPDATE support_improvement_rebuild_sources SET
          embedding=NULL, normalized_need=NULL, analysis=NULL, fingerprint=NULL,
          evidence=jsonb_build_object('id',evidence->'id'),
          proposal=jsonb_build_object('previous_count',proposal->'previous_count',
            'previous_first',proposal->'previous_first','previous_last',proposal->'previous_last')
          WHERE workspace_id=? AND rebuild_id=?`, ws, id).Error; err != nil {
			return err
		}
		return updateRebuild(tx, run, map[string]any{"status": model.RebuildApplied, "snapshot": snapshot})
	}, &sql.TxOptions{Isolation: sql.LevelSerializable})
}

// Keep the original rows, evidence and IDs for audit and undo. Retired
// entries are neither marked resolved nor treated as user dismissals.
func publishRebuild(tx *gorm.DB, run model.ImprovementRebuild) error {
	ws, id := run.WorkspaceID, run.ID
	retired := tx.Exec(`UPDATE support_coverage_gaps g SET status='archived_v1',updated_at=now()
    FROM support_improvement_rebuild_previous p WHERE p.workspace_id=? AND p.rebuild_id=? AND p.retire
    AND g.workspace_id=p.workspace_id AND g.id=p.gap_id AND g.status='open'`, ws, id)
	if retired.Error != nil {
		return retired.Error
	}
	if retired.RowsAffected != int64(run.Retired) {
		return ErrRebuildOutdated
	}
	added := tx.Exec(`INSERT INTO support_coverage_gaps SELECT (jsonb_populate_record(NULL::support_coverage_gaps,
    proposal || jsonb_build_object('embedding',embedding::text,'created_at',now(),'updated_at',now()))).*
   FROM support_improvement_rebuild_sources WHERE workspace_id=? AND rebuild_id=? AND NOT excluded
   AND is_seed AND matched_id IS NULL AND compared`, ws, id)
	if added.Error != nil {
		return added.Error
	}
	if added.RowsAffected != int64(run.Added) {
		return ErrRebuildOutdated
	}
	if err := tx.Exec(`INSERT INTO support_coverage_gap_articles (gap_id,document_id,workspace_id)
  SELECT g.id,g.nearest_content_document_id,g.workspace_id FROM support_improvement_rebuild_sources i
  JOIN support_coverage_gaps g ON g.id=i.group_id AND g.workspace_id=i.workspace_id
  WHERE i.workspace_id=? AND i.rebuild_id=? AND i.is_seed AND NOT i.excluded AND i.matched_id IS NULL AND g.nearest_content_document_id IS NOT NULL`, ws, id).Error; err != nil {
		return err
	}
	// Keep the previous counters for existing work. No human fields are overwritten.
	if err := tx.Exec(`UPDATE support_improvement_rebuild_sources p SET proposal=proposal || jsonb_build_object(
   'previous_count',g.evidence_count,'previous_first',g.first_seen_at,'previous_last',g.last_seen_at)
   FROM support_coverage_gaps g WHERE p.workspace_id=? AND p.rebuild_id=? AND NOT p.excluded AND p.is_seed AND p.matched_id=g.id AND p.workspace_id=g.workspace_id`, ws, id).Error; err != nil {
		return err
	}
	// The normal analyzer owns the current transcript key. Move the old
	// revision aside instead of modifying its decision, so future analyses
	// find the rebuilt observation and an undo can restore the old key.
	if err := tx.Exec(`UPDATE support_coverage_conversation_analyses a SET analyzer_version=a.analyzer_version||':before:'||i.rebuild_id::text
    FROM support_improvement_rebuild_sources i WHERE i.workspace_id=? AND i.rebuild_id=? AND NOT i.excluded AND
    a.workspace_id=i.workspace_id AND a.conversation_id=i.conversation_id AND a.transcript_hash=i.analysis->>'transcript_hash'
    AND (a.analyzer_version=i.analysis->>'analyzer_version'
     OR (a.gap_id IS NULL AND a.has_gap AND a.analyzer_version NOT LIKE '%:before:%'))`, ws, id).Error; err != nil {
		return err
	}

	// Existing uniqueness allows one analysis per conversation per run. Use
	// a separate pass for each re-opened segment, with one run per pass.
	if err := tx.Exec(`WITH ordered AS (
   SELECT id,seq,row_number() OVER (PARTITION BY conversation_id ORDER BY seq) AS pass
   FROM support_improvement_rebuild_sources WHERE workspace_id=? AND rebuild_id=? AND NOT excluded AND analysis IS NOT NULL
 ), batches AS (SELECT id,first_value(id) OVER (PARTITION BY pass ORDER BY seq) AS batch FROM ordered)
 UPDATE support_improvement_rebuild_sources i SET analysis=jsonb_set(i.analysis,'{run_id}',to_jsonb(b.batch))
 FROM batches b WHERE i.id=b.id AND i.workspace_id=? AND i.rebuild_id=?`, ws, id, ws, id).Error; err != nil {
		return err
	}
	if err := tx.Exec(`INSERT INTO support_coverage_analysis_runs (id,workspace_id,window_start,window_end,cursor_started_at,cursor_ended_at,
   analyzer_version,status,conversation_cnt,gap_count,metadata,started_at,completed_at,created_at,updated_at)
   SELECT (analysis->>'run_id')::uuid,workspace_id,min(customer_at),now(),min(customer_at),now(),
    'rebuild:'||(analysis->>'run_id'),'completed',count(*),count(group_id),jsonb_build_object('rebuild_id',rebuild_id),?,now(),now(),now()
   FROM support_improvement_rebuild_sources WHERE workspace_id=? AND rebuild_id=? AND NOT excluded AND analysis IS NOT NULL
   GROUP BY workspace_id,rebuild_id,analysis->>'run_id'`, run.CreatedAt, ws, id).Error; err != nil {
		return err
	}
	if err := tx.Exec(`INSERT INTO support_coverage_conversation_analyses SELECT (jsonb_populate_record(NULL::support_coverage_conversation_analyses,
    i.analysis || jsonb_build_object('embedding',i.embedding::text,'gap_id',COALESCE(p.matched_id,i.group_id),'updated_at',now()))).*
   FROM support_improvement_rebuild_sources i LEFT JOIN support_improvement_rebuild_sources p
     ON p.rebuild_id=i.rebuild_id AND p.group_id=i.group_id AND p.is_seed AND NOT p.excluded
   WHERE i.workspace_id=? AND i.rebuild_id=? AND NOT i.excluded AND i.analysis IS NOT NULL`, ws, id).Error; err != nil {
		return err
	}
	// One conversation contributes at most once to each fix, including when
	// several of its segments matched or a protected item already has evidence.
	if err := tx.Exec(`WITH contributions AS (
   SELECT DISTINCT ON (i.conversation_id,COALESCE(p.matched_id,i.group_id)) i.evidence,
    COALESCE(p.matched_id,i.group_id) AS target,i.conversation_id,i.workspace_id
   FROM support_improvement_rebuild_sources i JOIN support_improvement_rebuild_sources p
     ON p.rebuild_id=i.rebuild_id AND p.group_id=i.group_id AND p.is_seed AND NOT p.excluded
   WHERE i.workspace_id=? AND i.rebuild_id=? AND NOT i.excluded
   ORDER BY i.conversation_id,COALESCE(p.matched_id,i.group_id),i.seq)
 INSERT INTO support_gap_evidence SELECT (jsonb_populate_record(NULL::support_gap_evidence,
    c.evidence || jsonb_build_object('gap_id',c.target))).* FROM contributions c
 WHERE NOT EXISTS (SELECT 1 FROM support_gap_evidence e WHERE e.workspace_id=c.workspace_id AND e.gap_id=c.target AND e.conversation_id=c.conversation_id AND e.evidence_type='daily_conversation_analysis')`, ws, id).Error; err != nil {
		return err
	}
	if err := tx.Exec(`INSERT INTO support_coverage_observation_revisions(workspace_id,conversation_id,analysis_id,evidence_id,issue_key,fingerprint,message_ids,customer_at)
 SELECT i.workspace_id,i.conversation_id,i.id,e.id,'primary',i.fingerprint,
   COALESCE(NULLIF(i.analysis->'materialization_metadata'->'customer_message_ids','null'::jsonb),'[]'::jsonb),i.customer_at
 FROM support_improvement_rebuild_sources i JOIN support_coverage_conversation_analyses a ON a.id=i.id AND a.workspace_id=i.workspace_id
 JOIN LATERAL (SELECT id FROM support_gap_evidence e WHERE e.workspace_id=i.workspace_id AND e.gap_id=a.gap_id AND e.conversation_id=i.conversation_id
   AND e.evidence_type='daily_conversation_analysis' ORDER BY e.created_at,e.id LIMIT 1) e ON true
 WHERE i.workspace_id=? AND i.rebuild_id=? AND NOT i.excluded AND i.group_id IS NOT NULL`, ws, id).Error; err != nil {
		return err
	}
	return tx.Exec(`WITH totals AS (
   SELECT a.gap_id,min(i.customer_at) AS first_at,max(i.customer_at) AS last_at,
    count(e.id) AS inserted FROM support_improvement_rebuild_sources i
    JOIN support_coverage_conversation_analyses a ON a.workspace_id=i.workspace_id AND a.id=i.id
    LEFT JOIN support_gap_evidence e ON e.workspace_id=i.workspace_id AND e.id=(i.evidence->>'id')::uuid
   WHERE i.workspace_id=? AND i.rebuild_id=? AND NOT i.excluded AND a.gap_id IS NOT NULL GROUP BY a.gap_id
 ) UPDATE support_coverage_gaps g SET evidence_count=g.evidence_count+t.inserted,
 first_seen_at=LEAST(g.first_seen_at,t.first_at),last_seen_at=GREATEST(g.last_seen_at,t.last_at),updated_at=now()
 FROM totals t WHERE g.workspace_id=? AND g.id=t.gap_id`, ws, id, ws).Error
}

// Remove only rows created by this run, after verifying the entire approved
// result is unchanged. The original conversation evidence was never moved.
func undoRebuild(tx *gorm.DB, run model.ImprovementRebuild) error {
	ws, id := run.WorkspaceID, run.ID
	queries := []string{
		`DELETE FROM support_gap_evidence e USING support_improvement_rebuild_sources i WHERE i.workspace_id=? AND i.rebuild_id=?
    AND e.workspace_id=i.workspace_id AND e.id=(i.evidence->>'id')::uuid`,
		`DELETE FROM support_coverage_conversation_analyses a USING support_improvement_rebuild_sources i WHERE i.workspace_id=? AND i.rebuild_id=? AND a.workspace_id=i.workspace_id AND a.id=i.id`,
		`DELETE FROM support_coverage_analysis_runs WHERE workspace_id=? AND metadata->>'rebuild_id'=?`,
		`UPDATE support_coverage_conversation_analyses SET analyzer_version=split_part(analyzer_version,':before:',1) WHERE workspace_id=? AND analyzer_version LIKE '%:before:'||?`,
		`UPDATE support_coverage_gaps g SET evidence_count=(p.proposal->>'previous_count')::bigint,
   first_seen_at=(p.proposal->>'previous_first')::timestamptz,last_seen_at=(p.proposal->>'previous_last')::timestamptz,updated_at=now()
   FROM support_improvement_rebuild_sources p WHERE p.workspace_id=? AND p.rebuild_id=? AND g.workspace_id=p.workspace_id AND g.id=p.matched_id AND p.is_seed AND NOT p.excluded`,
		`UPDATE support_coverage_gaps g SET status='archived_v1',updated_at=now() FROM support_improvement_rebuild_sources p
    WHERE p.workspace_id=? AND p.rebuild_id=? AND g.workspace_id=p.workspace_id AND g.id=p.group_id AND g.status='open' AND p.is_seed AND NOT p.excluded`,
	}
	for _, query := range queries {
		if err := tx.Exec(query, ws, id).Error; err != nil {
			return err
		}
	}
	result := tx.Exec(`UPDATE support_coverage_gaps g SET status='open',updated_at=now() FROM support_improvement_rebuild_previous p
 WHERE p.workspace_id=? AND p.rebuild_id=? AND p.retire AND g.workspace_id=p.workspace_id AND g.id=p.gap_id AND g.status='archived_v1'`, ws, id)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != int64(run.Retired) {
		return ErrRebuildOutdated
	}
	if err := clearRebuildWork(tx, run); err != nil {
		return err
	}
	return updateRebuild(tx, run, map[string]any{"status": model.RebuildUndone})
}

// The preview and the final locked approval must agree on what invalidates a run.
func validateRebuildSnapshot(tx *gorm.DB, run model.ImprovementRebuild) error {
	snapshot, err := rebuildSnapshot(tx, run)
	if err != nil {
		return err
	}
	if snapshot != run.Snapshot {
		return ErrRebuildOutdated
	}
	var invalid bool
	if err := tx.Raw(`SELECT EXISTS(SELECT 1 FROM support_improvement_rebuild_sources i
    WHERE i.workspace_id=? AND i.rebuild_id=? AND NOT excluded AND `+invalidRebuildSource+`)`, run.WorkspaceID, run.ID).Scan(&invalid).Error; err != nil {
		return err
	}
	if invalid {
		return ErrRebuildOutdated
	}
	return nil
}
