package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// A policy change invalidates previously checked inputs, even when the
// workspace has not changed its wording.
type CoverageRebuildPolicy struct {
	Version           string
	MinimumSimilarity float64
}

type CoverageRebuildKey struct {
	WorkspaceID string
	GapID       string
	InputHash   string
	NeedHash    string
	ScopeHash   string
}

func rebuildDigest(value string) string {
	if value == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// Include the exact input fields used for eligibility, text and scoring.
// An evidence counter or unrelated UI edit alone does not change a match.
func (policy CoverageRebuildPolicy) inputHash(g model.SupportCoverageGapListItem) string {
	var updated int64
	if g.EmbeddingUpdatedAt != nil {
		updated = g.EmbeddingUpdatedAt.UnixMicro()
	}
	b, _ := json.Marshal([]any{
		policy.Version, policy.MinimumSimilarity, g.WorkspaceID, g.PairAudience, g.GapKind, g.GapCategory, g.RelatedArticleID,
		g.Title, g.CanonicalTitle, g.TopicTitle, g.CustomerNeedText,
		g.Embedding != "", g.EmbeddingProvider, g.EmbeddingModel, g.EmbeddingVersion, g.EmbeddingDimensions, g.EmbeddingTextHash, updated,
	})
	return rebuildDigest(string(b))
}

func (policy CoverageRebuildPolicy) Key(g model.SupportCoverageGapListItem, normalizedNeed string) CoverageRebuildKey {
	// Scope even the lookup digests to one workspace. An empty need
	// must never contribute to the exact-text retrieval branch.
	needHash := ""
	if normalizedNeed != "" {
		needHash = rebuildDigest(g.WorkspaceID + "\x00" + normalizedNeed)
	}
	return CoverageRebuildKey{
		WorkspaceID: g.WorkspaceID, GapID: g.ID, InputHash: policy.inputHash(g),
		NeedHash: needHash, ScopeHash: rebuildDigest(g.WorkspaceID + "\x00" + g.PairAudience),
	}
}

// Called inside the same lease transaction as the embedding and cursor.
func (r *SupportCoverageRepository) StoreCoverageRebuildKeys(ctx context.Context, keys []CoverageRebuildKey) error {
	if len(keys) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Table(rebuildItems).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "workspace_id"}, {Name: "gap_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"input_hash", "need_hash", "scope_hash"}),
	}).CreateInBatches(keys, 128).Error
}

// Reconcile once per claim, without selecting the vectors. A gap's scope
// can change via a conversation, or its need via evidence, without touching
// the gap's own updated_at. Both changes must invalidate the previous key.
func (r *SupportCoverageRepository) reconcileRebuildInputs(ctx context.Context, ws string, policy CoverageRebuildPolicy) error {
	// Keep each lookup independent. On a new workspace PostgreSQL may
	// estimate only one gap and otherwise repeat the entire scope aggregate
	// for every gap. Only opaque IDs and hashes are kept across pages.
	type priorItem struct {
		GapID     string
		InputHash string
		Compare   bool
	}
	var previous []priorItem
	if err := r.db.WithContext(ctx).Table(rebuildItems).
		Select("gap_id,input_hash,(state<>'pending' OR retry_at IS NOT NULL) AS compare").
		Where("workspace_id=?", ws).Scan(&previous).Error; err != nil {
		return err
	}
	var scopes []struct{ ID, Audience string }
	if err := r.pairScopes(ctx, ws, nil).Scan(&scopes).Error; err != nil {
		return err
	}
	live := make(map[string]string, len(scopes))
	for _, scope := range scopes {
		if scope.Audience != "" {
			live[scope.ID] = scope.Audience
		}
	}
	prior := make(map[string]string, len(previous))
	var obsolete, check, changed []string
	for _, item := range previous {
		prior[item.GapID] = item.InputHash
		if live[item.GapID] == "" {
			obsolete = append(obsolete, item.GapID)
		} else if item.Compare {
			check = append(check, item.GapID)
		}
	}
	var additions []CoverageRebuildKey
	for id := range live {
		if _, ok := prior[id]; !ok {
			additions = append(additions, CoverageRebuildKey{WorkspaceID: ws, GapID: id})
		}
	}
	if len(additions) > 0 {
		if err := r.db.WithContext(ctx).Table(rebuildItems).Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(additions, 256).Error; err != nil {
			return err
		}
	}
	present := "g.embedding IS NOT NULL"
	if r.db.Dialector.Name() == "sqlite" {
		present += " AND g.embedding<>''"
	}
	for len(check) > 0 {
		n := min(len(check), 256)
		var page []model.SupportCoverageGapListItem
		err := r.gapCandidateQuery(ctx, ws).Where("g.id IN ?", check[:n]).
			Select(`g.id,g.workspace_id,g.title,g.gap_kind,g.gap_category,g.embedding_text_hash,
     g.embedding_provider,g.embedding_model,g.embedding_version,g.embedding_dimensions,g.embedding_updated_at,
     CASE WHEN ` + present + ` THEN '1' ELSE '' END AS embedding,
     COALESCE(t.title,'') AS topic_title, ` + r.gapCandidateContextColumns()).Find(&page).Error
		if err != nil {
			return err
		}
		for i := range page {
			item := &page[i]
			item.PairAudience = live[item.ID]
			if prior[item.ID] != policy.inputHash(*item) {
				changed = append(changed, item.ID)
			}
		}
		check = check[n:]
	}
	invalid := make(map[string]bool, len(obsolete)+len(changed))
	for _, id := range obsolete {
		invalid[id] = true
	}
	for _, id := range changed {
		// During upgrade an empty hash means there is no evidence that
		// the input changed. Recheck it without discarding pending reviews.
		if prior[id] != "" {
			invalid[id] = true
		}
	}
	if len(invalid) > 0 {
		if err := r.invalidateRebuildPairs(ctx, ws, invalid); err != nil {
			return err
		}
	}
	for len(obsolete) > 0 {
		n := min(len(obsolete), 500)
		if err := r.db.WithContext(ctx).Exec("DELETE FROM "+rebuildItems+" WHERE workspace_id=? AND gap_id IN ?", ws, obsolete[:n]).Error; err != nil {
			return err
		}
		obsolete = obsolete[n:]
	}
	for len(changed) > 0 {
		n := min(len(changed), 500)
		if err := r.db.WithContext(ctx).Table(rebuildItems).Where("workspace_id=? AND gap_id IN ?", ws, changed[:n]).
			Updates(resetRebuildItem()).Error; err != nil {
			return err
		}
		changed = changed[n:]
	}
	return nil
}

func resetRebuildItem() map[string]any {
	return map[string]any{"baseline": false, "state": "pending", "attempts": 0, "retry_at": nil, "input_hash": "", "need_hash": "", "scope_hash": ""}
}

// Only pending suggestions can become stale. A reviewer decision is
// permanent. If the removed links split a group, recheck its surviving
// members so a direct match previously skipped as redundant can surface.
func (r *SupportCoverageRepository) invalidateRebuildPairs(ctx context.Context, ws string, invalid map[string]bool) error {
	var edges []struct{ ID, SourceGapID, TargetGapID string }
	pending := func() *gorm.DB {
		return r.db.WithContext(ctx).Model(&model.SupportCoverageGapMergeSuggestion{}).
			Where("workspace_id=? AND status=?", ws, model.SupportCoverageMergeSuggestionStatusPending)
	}
	if err := pending().Select("id,source_gap_id,target_gap_id").Scan(&edges).Error; err != nil {
		return err
	}
	var stale []string
	links := map[string][]string{}
	for _, edge := range edges {
		a, b := edge.SourceGapID, edge.TargetGapID
		links[a] = append(links[a], b)
		links[b] = append(links[b], a)
		if invalid[a] || invalid[b] {
			stale = append(stale, edge.ID)
		}
	}
	for len(stale) > 0 {
		n := min(500, len(stale))
		if err := pending().Where("id IN ?", stale[:n]).Updates(map[string]any{"status": "obsolete", "lease_id": nil, "lease_until": nil}).Error; err != nil {
			return err
		}
		stale = stale[n:]
	}
	var retry []string
	visited := map[string]bool{}
	for id := range invalid {
		if visited[id] || len(links[id]) == 0 {
			continue
		}
		group := []string{id}
		visited[id] = true
		boundary := map[string]bool{}
		for i := 0; i < len(group); i++ {
			current := group[i]
			for _, next := range links[current] {
				if invalid[current] && !invalid[next] {
					boundary[next] = true
				}
				if !visited[next] {
					group = append(group, next)
					visited[next] = true
				}
			}
		}
		if len(boundary) > 1 {
			for _, member := range group {
				if !invalid[member] {
					retry = append(retry, member)
				}
			}
		}
	}
	for len(retry) > 0 {
		n := min(500, len(retry))
		if err := r.db.WithContext(ctx).Table(rebuildItems).Where("workspace_id=? AND gap_id IN ? AND state IN ('active','done')", ws, retry[:n]).
			Updates(map[string]any{"state": "pending", "baseline": false}).Error; err != nil {
			return err
		}
		retry = retry[n:]
	}
	return nil
}

// The text branch preserves exact normalized needs even for unrelated
// vectors. The vector branch does an exact radius check against the
// changed page, never a global top-k search. Return IDs only. The service
// rechecks live scope, compatibility, decisions and float64 similarity.
// Only prior completed sweeps use this shortcut. Backfills and manual
// checks keep the exhaustive path for comparison and recovery.
func (r *SupportCoverageRepository) earlierRebuildIDs(ctx context.Context, job *CoverageRebuildJob, size int) ([]string, error) {
	var ids []string
	ws := job.WorkspaceID
	q := r.db.WithContext(ctx).Table(rebuildItems+" d").
		Where("d.workspace_id=? AND d.state='done'", ws)
	if job.AfterGapID != nil {
		q = q.Where("d.gap_id>?", *job.AfterGapID)
	}
	if r.db.Dialector.Name() == "postgres" && job.HasBaseline {
		// Leave headroom for pgvector float32 rounding on the threshold.
		distance := 1 - job.Policy.MinimumSimilarity + 1e-5
		// Materialize the small active set once, even on a cold plan.
		q = q.Joins("JOIN support_coverage_gaps g ON g.id=d.gap_id AND g.workspace_id=d.workspace_id").
			Where(`(NOT d.baseline OR EXISTS (
    SELECT 1 FROM active a WHERE a.scope_hash=d.scope_hash AND
      ((a.need_hash<>'' AND a.need_hash=d.need_hash) OR (a.embedding <=> g.embedding) <= ?)
   ))`, distance)
		candidates := q.Select("d.gap_id").Order("d.gap_id ASC").Limit(size + 1)
		err := r.db.WithContext(ctx).Raw(`WITH active AS MATERIALIZED (
    SELECT a.scope_hash,a.need_hash,src.embedding FROM support_coverage_rebuild_items a
    JOIN support_coverage_gaps src ON src.workspace_id=a.workspace_id AND src.id=a.gap_id
    WHERE a.workspace_id=? AND a.state='active'
   ) ?`, ws, candidates).Scan(&ids).Error
		if err != nil {
			return nil, fmt.Errorf("list incremental coverage candidates: %w", err)
		}
		return ids, nil
	}
	if err := q.Order("d.gap_id ASC").Limit(size+1).Pluck("d.gap_id", &ids).Error; err != nil {
		return nil, fmt.Errorf("list prior coverage candidates: %w", err)
	}
	return ids, nil
}
