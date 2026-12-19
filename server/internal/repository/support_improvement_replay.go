package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm"
)

// ReplayInput never crosses the HTTP boundary. Read only the fields needed to
// reproduce the decision and authenticate its sources. No age or page cutoff.
type ReplayInput struct {
	Gaps            []ReplayGap
	Evidence        []model.SupportGapEvidence
	Conversations   []ReplayConversation
	Messages        []ReplayMessage
	Analyses        []model.SupportCoverageConversationAnalysis
	Recommendations []model.SupportCoverageRecommendation
	Articles        []ReplayArticle
	Exclusions      []model.SupportCoverageGapPairDecision
	Queue           ReplayQueue
	Withheld        *ReplayWithheld
}

type ReplayGap struct {
	model.SupportCoverageGap
	Follows          int
	Following        int
	Drafts           int
	Suggestions      int
	SeparateDecision bool
}

type ReplayConversation struct {
	ID           string
	DisplayID    int
	MailboxID    *string
	CRMContactID *string
	CustomerName *string `json:"-"`
	Channel      string
}

type ReplayMessage struct {
	ID                string
	ConversationID    string
	SenderType        string
	SenderDisplayName *string `json:"-"`
	AutomatedEmail    bool    `json:"-"`
	MessageType       string
	Content           string
	CreatedAt         time.Time
}

type ReplayArticle struct {
	Excerpt    string
	GapID      string
	DocumentID string
	Title      string
	UpdatedAt  time.Time
}

// ReplayWithheld reconciles the older unfiltered totals for workspace
// administrators. Count a row once, without returning its identity or text.
type ReplayWithheld struct {
	Missing int64 `json:"missing"`
	Merged  int64 `json:"merged"`
	Spam    int64 `json:"spam"`
}

type ReplayQueue struct {
	Pending     int64      `json:"pending"`
	Stale       int64      `json:"stale"`
	Eligible    int64      `json:"eligible"`
	Retried     int64      `json:"retried"`
	InProgress  int64      `json:"in_progress"`
	Waiting     int64      `json:"waiting"`
	NeedsReview int64      `json:"needs_review"`
	Oldest      *time.Time `json:"oldest,omitempty"`
}

// ReadImprovementReplay reads a single consistent snapshot. The explicit
// workspace and inbox checks also apply when refreshing a short list of IDs.
func (r *SupportCoverageRepository) ReadImprovementReplay(ctx context.Context, actor authorization.Actor, ids []string) (ReplayInput, error) {
	var data ReplayInput
	if actor.WorkspaceID == "" || actor.UserID == "" || actor.WorkspaceMemberID == "" || actor.Role == "" {
		return data, errors.New("missing improvement reviewer scope")
	}
	opts := &sql.TxOptions{}
	if r.db.Dialector.Name() == "postgres" {
		opts.Isolation = sql.LevelRepeatableRead
		opts.ReadOnly = true
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return r.WithTx(tx).loadImprovementReplay(ctx, actor, ids, &data)
	}, opts)
	if err != nil {
		return ReplayInput{}, fmt.Errorf("read support replay: %w", err)
	}
	return data, nil
}

func readableImprovementConversations(db *gorm.DB, actor authorization.Actor) *gorm.DB {
	cr := NewSupportConversationRepository(db)
	q := db.Table("support_conversations AS c").Where("c.workspace_id = ? AND c.merged_into_id IS NULL AND c.status <> ?", actor.WorkspaceID, model.SupportConversationStatusSpam)
	return cr.applyMailboxAccess(q, "c", actor.WorkspaceMemberID, actor.Role)
}

// A title or a proposed change can itself reveal restricted evidence. Apply
// the same all-sources check to the queue, deep links, actions and exports.
func readableImprovements(q *gorm.DB, alias string, actor authorization.Actor) *gorm.DB {
	if actor.WorkspaceID == "" || actor.WorkspaceMemberID == "" || actor.UserID == "" || actor.Role == "" {
		return q.Where("1=0")
	}
	sources := readableImprovementConversations(q.Session(&gorm.Session{NewDB: true}), actor).Select("c.id")
	return q.Where(alias+".workspace_id=?", actor.WorkspaceID).Where(`NOT EXISTS (SELECT 1 FROM support_gap_evidence e WHERE e.workspace_id=`+alias+`.workspace_id AND e.gap_id=`+alias+`.id
			AND e.conversation_id IS NOT NULL AND e.conversation_id NOT IN (?))`, sources)
}

func (r *SupportCoverageRepository) CanReadImprovement(ctx context.Context, actor authorization.Actor, gapID, suggestionID string) (bool, error) {
	q := r.db.WithContext(ctx).Table("support_coverage_gaps g").Where("g.status NOT IN ?", []string{model.SupportCoverageGapStatusMerged, model.SupportCoverageGapStatusArchivedV1})
	switch {
	case gapID != "" && suggestionID == "":
		q = q.Where("g.id=?", gapID)
	case suggestionID != "" && gapID == "":
		q = q.Joins("JOIN support_gap_suggestions s ON s.workspace_id=g.workspace_id AND s.gap_id=g.id AND s.id=?", suggestionID)
	default:
		return false, nil
	}
	var n int64
	err := applyHideRawEventDetectionGaps(readableImprovements(q, "g", actor), "g").Count(&n).Error
	return n == 1, err
}

func (r *SupportCoverageRepository) loadImprovementReplay(ctx context.Context, actor authorization.Actor, ids []string, out *ReplayInput) error {
	ws := actor.WorkspaceID
	db := r.db.WithContext(ctx)
	// Withhold the entire row when any linked conversation is unavailable.
	// Summary and title may themselves reveal restricted evidence.
	gaps := db.Table("support_coverage_gaps g").
		Select(`g.*,
         EXISTS(SELECT 1 FROM support_coverage_gap_pair_decisions sep WHERE sep.workspace_id=g.workspace_id AND sep.decision='keep_separate' AND sep.decided_by IS NOT NULL AND (sep.gap_a_id=g.id OR sep.gap_b_id=g.id)) AS separate_decision,
         (SELECT COUNT(*) FROM support_improvement_follows f WHERE f.workspace_id=g.workspace_id AND f.gap_id=g.id) AS follows,
         (SELECT COUNT(*) FROM support_improvement_follows f WHERE f.workspace_id=g.workspace_id AND f.gap_id=g.id AND f.user_id=?) AS following,
         (SELECT COUNT(*) FROM support_gap_suggestions s WHERE s.workspace_id=g.workspace_id AND s.gap_id=g.id AND s.status='draft' AND s.is_active) AS drafts,
         (SELECT COUNT(*) FROM support_gap_suggestions s WHERE s.workspace_id=g.workspace_id AND s.gap_id=g.id) AS suggestions`, actor.UserID).
		Where("g.status = ?", model.SupportCoverageGapStatusOpen)
	gaps = readableImprovements(gaps, "g", actor)
	if len(ids) > 0 {
		gaps = gaps.Where("g.id IN ?", ids)
	}
	if err := applyHideRawEventDetectionGaps(gaps, "g").Order("g.id ASC").Find(&out.Gaps).Error; err != nil {
		return err
	}
	if len(ids) == 0 && isElevatedSupportRole(actor.Role) && authorization.GetSupportAgentScope(ctx) == nil {
		out.Withheld = &ReplayWithheld{}
		unavailable := db.Table("support_coverage_gaps g").
			Select(`g.id, MAX(CASE WHEN c.id IS NULL THEN 3 WHEN c.merged_into_id IS NOT NULL THEN 2 ELSE 1 END) AS reason`).
			Joins("JOIN support_gap_evidence e ON e.workspace_id=g.workspace_id AND e.gap_id=g.id AND e.conversation_id IS NOT NULL").
			Joins("LEFT JOIN support_conversations c ON c.workspace_id=g.workspace_id AND c.id=e.conversation_id").
			Where("g.workspace_id=? AND g.status=?", ws, model.SupportCoverageGapStatusOpen).
			Where("(c.id IS NULL OR c.merged_into_id IS NOT NULL OR c.status=?)", model.SupportConversationStatusSpam).
			Group("g.id")
		if err := db.Table("(?) AS unavailable", applyHideRawEventDetectionGaps(unavailable, "g")).
			Select(`COUNT(CASE WHEN reason=1 THEN 1 END) AS spam,
				COUNT(CASE WHEN reason=2 THEN 1 END) AS merged,
				COUNT(CASE WHEN reason=3 THEN 1 END) AS missing`).Scan(out.Withheld).Error; err != nil {
			return err
		}
	}
	if len(out.Gaps) == 0 {
		return nil
	}
	keys := make([]string, 0, len(out.Gaps))
	for _, g := range out.Gaps {
		keys = append(keys, g.ID)
	}
	if err := db.Select("id, gap_id, workspace_id, evidence_type, conversation_id, message_id, source_key, excerpt, metadata, created_at").
		Where("workspace_id = ? AND gap_id IN ?", ws, keys).Order("created_at DESC, id ASC").Find(&out.Evidence).Error; err != nil {
		return err
	}
	threads := make([]string, 0, len(out.Evidence))
	seen := map[string]bool{}
	for _, e := range out.Evidence {
		if e.ConversationID != nil && !seen[*e.ConversationID] {
			threads = append(threads, *e.ConversationID)
			seen[*e.ConversationID] = true
		}
	}
	if len(threads) > 0 {
		if err := readableImprovementConversations(db, actor).Select("c.id, c.display_id, c.mailbox_id, c.crm_contact_id, c.customer_name, c.channel").
			Where("c.id IN ?", threads).Order("c.id").Find(&out.Conversations).Error; err != nil {
			return err
		}
		if len(threads) != len(out.Conversations) {
			return errors.New("incomplete replay scope")
		}
		// The daily analyzer also uses surveys and email notices as lifecycle
		// boundaries. Retain their IDs and times only. Never use their text,
		// an internal note, quoted merge history or a private system event.
		public := "COALESCE(" + supportMetadataValueSQL(db, "m", "merge_public_text") + ",m.content)"
		if err := db.Table("support_messages AS m").Select("m.id,m.conversation_id,m.sender_type,m.sender_display_name,m.message_type,"+
			"CASE WHEN m.sender_type='customer' AND "+supportMetadataValueSQL(db, "m", "email_ai_suppression_reason")+" IN ('automated_message','delivery_report') THEN TRUE ELSE FALSE END AS automated_email,"+
			"CASE WHEN m.message_type='reply' AND m.system_event_type IS NULL THEN substr("+public+",1,4800) ELSE '' END AS content,m.created_at").
			Where("m.workspace_id = ? AND m.conversation_id IN ? AND m.deleted_at IS NULL", ws, threads).
			Where("((m.is_internal = ? AND ((m.message_type='reply' AND m.system_event_type IS NULL AND m.sender_type IN ?) OR m.message_type IN ?)) OR (m.message_type='system' AND m.system_event_type=?))",
				false, []string{"customer", "ai", "user", "agent"}, []string{"csat_survey", model.SupportMessageTypeEmailNotice}, model.SystemEventResolved).
			Order("m.conversation_id, m.created_at, m.id").Find(&out.Messages).Error; err != nil {
			return err
		}
		if err := db.Select("id,workspace_id,conversation_id,gap_id,customer_need,ai_failure,human_resolution,decision_reason,transcript_hash,analyzer_version,raw_output,materialization_metadata,created_at,updated_at").
			Where("workspace_id = ? AND conversation_id IN ? AND gap_id IN ? AND status = ?", ws, threads, keys, model.SupportCoverageConversationAnalysisStatusAnalyzed).
			Order("created_at DESC,id").Find(&out.Analyses).Error; err != nil {
			return err
		}
	}
	if err := db.Select("id,gap_id,analysis_id,recommendation_type,priority,target_type,target_id,suggested_change,updated_at").
		Where("workspace_id = ? AND gap_id IN ? AND status = ?", ws, keys, "open").
		Order("CASE WHEN priority='primary' THEN 0 ELSE 1 END,updated_at DESC,id").Find(&out.Recommendations).Error; err != nil {
		return err
	}
	// Include the proposed destination only when the actual document is
	// published to this workspace's public help center.
	links := db.Table("support_coverage_gap_articles").Select("workspace_id,gap_id,document_id").Where("workspace_id=? AND gap_id IN ?", ws, keys)
	recs := db.Table("support_coverage_recommendations r").Select("r.workspace_id,r.gap_id,d.id AS document_id").
		Joins("JOIN docs_documents d ON d.workspace_id=r.workspace_id AND CAST(d.id AS text)=CAST(r.target_id AS text)").
		Where("r.workspace_id=? AND r.gap_id IN ? AND r.target_type=? AND r.status=?", ws, keys, "docs", "open")
	if err := db.Table("(? UNION ?) AS ga", links, recs).Select("ga.gap_id,ga.document_id,d.title,d.updated_at, COALESCE(substr(pub.content_text,1,9000),'') AS excerpt").
		Joins("JOIN docs_documents d ON d.id=ga.document_id AND d.workspace_id=ga.workspace_id").
		Joins("JOIN docs_spaces sp ON sp.id=d.space_id AND sp.workspace_id=d.workspace_id").
		Joins("JOIN docs_helpcenter_articles a ON a.document_id=d.id AND a.public_published_at IS NOT NULL").
		Joins("LEFT JOIN docs_helpcenter_configs cfg ON cfg.workspace_id=d.workspace_id").
		Joins("LEFT JOIN docs_helpcenter_article_translations pub ON pub.document_id=d.id AND pub.workspace_id=d.workspace_id AND pub.space_id=d.space_id AND pub.status='published' AND pub.locale=COALESCE(NULLIF(cfg.default_locale,''),'en')").
		Where("ga.workspace_id=? AND ga.gap_id IN ? AND d.deleted_at IS NULL AND sp.deleted_at IS NULL AND d.status=? AND sp.type=? AND sp.helpcenter_audience = ?",
			ws, keys, model.DocStatusPublished, model.SpaceTypeExternalCapable, "public").
		Order("ga.gap_id,ga.document_id").Find(&out.Articles).Error; err != nil {
		return err
	}
	if err := db.Select("gap_a_id,gap_b_id,decided_by,decided_at").Where("workspace_id = ? AND gap_a_id IN ? AND gap_b_id IN ? AND decision = ?", ws, keys, keys, "keep_separate").
		Order("pair_key").Find(&out.Exclusions).Error; err != nil {
		return err
	}
	if len(ids) > 0 {
		return nil
	}
	return r.readReplayQueue(ctx, actor, keys, &out.Queue)
}

func (r *SupportCoverageRepository) readReplayQueue(ctx context.Context, actor authorization.Actor, ids []string, queue *ReplayQueue) error {
	ws := actor.WorkspaceID
	// Compute every state from the same authorized pairs. In large
	// workspaces ordering every candidate by age just to get MIN is costly.
	now := time.Now().UTC()
	if err := r.pendingPairs(ctx, ws).Where("source_gap_id IN ? AND target_gap_id IN ?", ids, ids).
		Select(`MIN(created_at) AS oldest, COUNT(*) AS pending,
			COUNT(CASE WHEN attempt_count > 1 THEN 1 END) AS retried,
			COUNT(CASE WHEN review_required THEN 1 END) AS needs_review,
			COUNT(CASE WHEN NOT review_required AND lease_until > ? THEN 1 END) AS in_progress,
			COUNT(CASE WHEN `+coveragePairReady+` THEN 1 END) AS eligible`, now, now, now).
		Scan(queue).Error; err != nil {
		return err
	}
	// The remaining unclaimed pairs have a future available_at.
	queue.Waiting = queue.Pending - queue.Eligible - queue.InProgress - queue.NeedsReview
	if !isElevatedSupportRole(actor.Role) || authorization.GetSupportAgentScope(ctx) != nil {
		return nil
	}
	return r.db.WithContext(ctx).Model(&model.SupportCoverageGapMergeSuggestion{}).
		Where("workspace_id=? AND status=? AND id NOT IN (?)", ws, model.SupportCoverageMergeSuggestionStatusPending, r.livePairIDs(ctx, ws)).
		Count(&queue.Stale).Error
}
