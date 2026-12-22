package repository

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm"
)

// Classification is based on the recorded diagnosis, never a keyword in a
// customer's message or an assumption that a linked task means a product bug.
const improvementCategory = `CASE
 WHEN g.gap_category IN ('bug','product_defect') OR g.failure_mode IN ('product_bug','defect') THEN 'bug'
 WHEN g.gap_kind='policy' OR g.gap_category='policy' OR g.v1_gap_type='define_policy' THEN 'policy'
 WHEN g.gap_kind='data' OR g.gap_category IN ('context','incorrect_data') OR g.v1_gap_type='add_data' THEN 'data'
 WHEN g.gap_kind='action' OR g.gap_category IN ('action','workflow','action_failed') OR g.v1_gap_type IN ('add_action','improve_workflow') THEN 'action'
 WHEN g.gap_kind IN ('content','knowledge') OR g.gap_category IN ('knowledge','structure','conflict','incorrect_knowledge','outdated_knowledge') THEN 'knowledge'
 ELSE 'other' END`

// ImprovementMatches holds access-checked work matches for the entire query.
// When "none" is selected the shorter list is the set to exclude.
type ImprovementMatches struct {
	Work, Search []string
	Exclude      bool
}

func (r *SupportCoverageRepository) improvementScope(ctx context.Context, actor authorization.Actor, f model.ImprovementFilter) *gorm.DB {
	q := r.db.WithContext(ctx).Table("support_coverage_gaps g").
		Where("g.workspace_id = ? AND g.status IN ('open','done','rejected')", actor.WorkspaceID)
	q = applyHideRawEventDetectionGaps(readableImprovements(q, "g", actor), "g")
	if len(f.Categories) > 0 {
		q = q.Where("("+improvementCategory+") IN ?", f.Categories)
	}
	return q
}

// Encode large sets in one bind parameter, including for large workspaces.
func improvementIDs(ids []string) string {
	raw, _ := json.Marshal(append([]string{}, ids...))
	return string(raw)
}

const setOfIDs = "(SELECT value::uuid FROM jsonb_array_elements_text(?::jsonb))"

func filterImprovementMatches(q *gorm.DB, f model.ImprovementFilter, matches ImprovementMatches) *gorm.DB {
	if len(f.Work) > 0 {
		if matches.Exclude {
			q = q.Where("g.id NOT IN "+setOfIDs, improvementIDs(matches.Work))
		} else {
			q = q.Where("g.id IN "+setOfIDs, improvementIDs(matches.Work))
		}
	}
	if f.Search != "" {
		// Position treats percent and underscore as literal text. Only look at
		// analyses whose source is still attached to this readable improvement.
		term := strings.ToLower(f.Search)
		q = q.Where(`(strpos(lower(concat_ws(' ', g.title, replace(g.gap_category,'_',' '), `+improvementCategory+`)),?)>0
   OR g.id IN `+setOfIDs+`
   OR EXISTS (SELECT 1 FROM support_gap_evidence e
    JOIN support_conversations c ON c.id=e.conversation_id AND c.workspace_id=e.workspace_id
    WHERE e.gap_id=g.id AND e.workspace_id=g.workspace_id AND
    (strpos(lower(concat_ws(' ', '#'||c.display_id::text,c.subject)),?)>0
    OR EXISTS (SELECT 1 FROM support_coverage_conversation_analyses a
     WHERE a.workspace_id=g.workspace_id AND a.gap_id=g.id AND a.conversation_id=c.id
      AND strpos(lower(concat_ws(' ', a.customer_need, a.ai_failure)),?)>0))))`,
			term, improvementIDs(matches.Search), term, term)
	}
	return q
}

func improvementOrder(f model.ImprovementFilter) string {
	switch f.Sort {
	case "newest":
		return "g.last_seen_at DESC, g.id"
	case "oldest":
		return "g.last_seen_at ASC, g.id"
	case "alpha":
		return "lower(g.title), g.id"
	}
	if f.View != "needs_action" {
		return "g.closed_at DESC NULLS LAST, g.id"
	}
	return "replies.avoidable DESC, recent_error DESC, g.last_seen_at DESC, g.id"
}

// ImprovementList applies all selection and access constraints before paging.
// Count the same scope once, including tabs other than the one being viewed.
func (r *SupportCoverageRepository) ImprovementList(ctx context.Context, actor authorization.Actor, f model.ImprovementFilter, matches ImprovementMatches) (*model.ImprovementPage, error) {
	q := filterImprovementMatches(r.improvementScope(ctx, actor, f), f, matches)
	keys := map[string]string{"open": "needs_action", "done": "resolved", "rejected": "ignored"}
	page := &model.ImprovementPage{Items: []model.SupportCoverageGapListItem{}, Counts: map[string]int64{"needs_action": 0, "resolved": 0, "ignored": 0}}
	var counts []struct {
		Status string
		N      int64
	}
	if err := q.Session(&gorm.Session{}).Select("g.status, count(*) AS n").Group("g.status").Scan(&counts).Error; err != nil {
		return nil, err
	}
	for _, c := range counts {
		page.Counts[keys[c.Status]] = c.N
	}
	page.Total = page.Counts[f.View]
	if page.Total == 0 {
		return page, nil
	}
	status := map[string]string{"needs_action": "open", "resolved": "done", "ignored": "rejected"}[f.View]
	q = q.Where("g.status=?", status)
	if f.Item != "" {
		q = q.Where("g.id=?", f.Item)
	} else if f.Page > 1 {
		q = q.Offset((f.Page - 1) * 20)
	}
	// Keep the response small. In particular, never load the embedding or
	// customer evidence into the list just to render a row.
	columns := `g.id, g.workspace_id, g.title, g.status, g.gap_kind, g.gap_category,
  g.v1_gap_type, g.failure_mode, g.first_seen_at, g.last_seen_at, g.closed_at,
  g.status_changed_at, g.confidence, g.evidence_count, ` + improvementCategory + ` AS improvement_category`
	var args []any
	if f.View == "needs_action" {
		// Count observed and likely avoidable replies separately in one pass.
		// Each linked conversation contributes at most once across revisions.
		cutoff := time.Now().UTC().AddDate(0, 0, -30)
		stamp := cutoff.Format(time.RFC3339Nano)
		q = q.Joins(`LEFT JOIN LATERAL (
			SELECT count(DISTINCT a.conversation_id) AS observed,
				count(DISTINCT a.conversation_id) FILTER (
					WHERE a.materialization_metadata->>'avoidable_reply_at' >= ?) AS avoidable
			FROM support_coverage_conversation_analyses a
			WHERE a.workspace_id=g.workspace_id AND a.gap_id=g.id
			AND a.has_gap AND a.is_support_query AND a.status='analyzed'
			AND a.materialization_metadata->>'human_after_ai_at' >= ?
			AND EXISTS (SELECT 1 FROM support_gap_evidence e WHERE e.workspace_id=a.workspace_id
				AND e.gap_id=a.gap_id AND e.conversation_id=a.conversation_id)
		) replies ON true`, stamp, stamp)
		columns += ",replies.observed AS human_after_ai_30d"
		if f.Sort == "" || f.Sort == "priority" {
			// A consequential one-off still deserves attention ahead of routine
			// volume. Use the report time, even when replaying old history.
			columns += `,CASE WHEN g.last_seen_at >= ? AND
				(g.gap_category IN ('bug','product_defect','incorrect_knowledge','outdated_knowledge','incorrect_data','action_failed')
				 OR g.failure_mode IN ('product_bug','defect')) THEN 1 ELSE 0 END AS recent_error`
			args = append(args, cutoff)
		}
	}
	if err := q.Select(columns, args...).Order(improvementOrder(f)).Limit(20).Scan(&page.Items).Error; err != nil {
		return nil, err
	}
	return page, nil
}
