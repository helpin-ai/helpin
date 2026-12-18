//go:build integration

package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/improvement"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestImprovementReplayPostgresReadOnlyAndScoped(t *testing.T) {
	db := openCoverageRunPostgres(t)
	ctx := context.Background()
	ws, reviewer := uuid.NewString(), uuid.NewString()
	seedCoverageRunWorkspace(t, db, ws)
	if err := db.Exec("INSERT INTO users (id,email,full_name,password_hash) VALUES (?,?,'Reviewer','fixture')", reviewer, reviewer+"@example.invalid").Error; err != nil {
		t.Fatal(err)
	}
	a := authorization.Actor{WorkspaceID: ws, UserID: reviewer, WorkspaceMemberID: uuid.NewString(), Role: model.RoleOwner}
	repo := repository.NewSupportCoverageRepository(db)
	fake := &scriptedImprovementJudge{}
	replay := NewImprovementReplay(repo, fake)
	now := time.Now().UTC().AddDate(0, -6, 0)
	var threads []string
	for i := range 2 {
		thread, id := uuid.NewString(), uuid.NewString()
		threads = append(threads, thread)
		seedCoverageRunConversation(t, db, ws, thread, i+1, now)
		gap := &model.SupportCoverageGap{ID: id, WorkspaceID: ws, DedupeKey: id, Title: "Reconnect an expired account", FirstSeenAt: now, LastSeenAt: now, Metadata: json.RawMessage(`{}`)}
		if _, _, err := repo.UpsertOpenGapByDedupeKeyNoBump(ctx, gap); err != nil {
			t.Fatal(err)
		}
		if err := repo.CreateEvidence(ctx, &model.SupportGapEvidence{
			ID: uuid.NewString(), GapID: id, WorkspaceID: ws, CreatedAt: now,
			ConversationID: &thread, Excerpt: "Reconnect an expired account", EvidenceType: model.SupportCoverageGapSourceDailyConversationAnalysis,
		}); err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`INSERT INTO support_messages (id,workspace_id,conversation_id,sender_type,message_type,content,created_at,is_internal) VALUES (?,?,?,'user','reply','private note never expose',?,TRUE)`, uuid.NewString(), ws, thread, now).Error; err != nil {
			t.Fatal(err)
		}
	}
	// Preserve public boundary IDs from the daily analysis without
	// disclosing the survey, a private event or quoted email history.
	for _, thread := range threads {
		if err := db.Exec(`UPDATE support_messages SET content='private quoted history',metadata=? WHERE conversation_id=? AND sender_type='customer'`, `{"merge_public_text":"My Instagram account keeps disconnecting. How do I reconnect it?","email_ai_suppression_reason":"automated_message"}`, thread).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`INSERT INTO support_messages (id,workspace_id,conversation_id,sender_type,message_type,content,created_at,is_internal) VALUES (?,?,?,'agent','csat_survey','private survey text',?,FALSE)`, uuid.NewString(), ws, thread, now).Error; err != nil {
			t.Fatal(err)
		}
	}
	raw, err := repo.ReadImprovementReplay(ctx, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	surveys := 0
	for _, m := range raw.Messages {
		if m.MessageType == "csat_survey" {
			surveys++
		}
		if (m.SenderType == "customer") != m.AutomatedEmail {
			t.Fatal("automatic mail state must come only from the inbound customer message")
		}
		if strings.Contains(m.Content, "private") {
			t.Fatal("unprojected history in public evidence")
		}
	}
	if surveys != len(threads) {
		t.Fatal("public lifecycle boundary was lost")
	}
	preview := func() *ImprovementPreview {
		t.Helper()
		p, err := replay.Preview(ctx, a)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	first := preview()
	if first.Baseline.Open != 2 || first.Baseline.Conversations != 2 || len(first.Comparisons) != 1 || len(first.Analyses) != 2 || len(fake.requests) != 0 {
		t.Fatalf("invalid baseline: %+v", first)
	}
	data, _ := json.Marshal(first)
	if strings.Contains(string(data), "private") || !strings.Contains(string(data), "How do I reconnect it?") {
		t.Fatal("internal note exposed")
	}
	q := first.Comparisons[0]
	if visible, err := repo.CanReadImprovement(ctx, a, q.ID, ""); err != nil || !visible {
		t.Fatalf("missing deep link %v", err)
	}
	scope := authorization.WithActor(ctx, &a)
	rows, total, err := repo.ListGaps(scope, ws, model.SupportCoverageGapFilter{ImprovementView: "review", ReviewerID: reviewer, ImprovementID: q.ID})
	if err != nil || total != 1 || len(rows) != 1 || rows[0].ID != q.ID {
		t.Fatalf("scoped item lookup: %d / %v", total, err)
	}
	// A refused preflight must not prevent a new, explicitly funded attempt.
	lease, err := repo.ClaimEvaluation(ctx, a, first.Policy, q.Fingerprint)
	if err != nil || lease == "" {
		t.Fatal(err)
	}
	if err := repo.SaveEvaluation(ctx, a, first.Policy, q.Fingerprint, lease, json.RawMessage(`{"error":"budget"}`), "budget"); err != nil {
		t.Fatal(err)
	}
	if len(preview().Results) != 0 {
		t.Fatal("preflight refusal became a decision")
	}
	fake.answers = []string{`{"decisions":[{"id":"c1","verdict":"same","confidence":0.98,"scope":"Account owners","reason":"Identical reconnect procedure","change":"Explain reconnect steps"}]}`}
	req := ImprovementCheck{Kind: "compare", Query: q, Budget: 200000}
	got, err := replay.Check(ctx, a, req)
	if err != nil || got.Error != "" || got.Cached {
		t.Fatalf("check: %+v %v", got, err)
	}
	second := preview()
	if second.RetainedUsage == nil || second.RetainedUsage.Checks != 1 || second.RetainedUsage.From.IsZero() {
		t.Fatal("missing cached usage")
	}
	for _, alter := range []string{"user", "workspace", "policy"} {
		other, version := a, first.Policy
		switch alter {
		case "user":
			other.UserID = uuid.NewString()
		case "workspace":
			other.WorkspaceID = uuid.NewString()
		case "policy":
			version = "other"
		}
		if totals, err := repo.RetainedEvaluationUsage(ctx, other, version); err != nil || totals != nil {
			t.Fatalf("incorrect receipt boundary: %s %v", alter, err)
		}
	}
	if first.Revision != second.Revision || second.Report.Combined != 1 || second.Report.Items != 2 || second.Report.Remaining != 1 {
		t.Fatalf("wrong comparison: %+v", second.Report)
	}
	got, err = replay.Check(ctx, a, req)
	if err != nil || !got.Cached || len(fake.requests) != 1 {
		t.Fatalf("retry was not cached: %v", err)
	}
	if len(second.Arrivals) != 1 || second.AttachmentReport.Pending != 1 || second.AttachmentReport.Attached != 0 {
		t.Fatalf("attachment results mixed with proposals: %+v", second.AttachmentReport)
	}
	fake.answers = []string{`{"decisions":[{"id":"c1","verdict":"different","confidence":0.97,"scope":"Different plan","reason":"Requires confirmation","change":""}]}`}
	attachment, err := replay.Check(ctx, a, ImprovementCheck{Kind: "attach", Query: second.Arrivals[0], Budget: 200000})
	if err != nil || attachment.Error != "" || attachment.Cached || len(fake.requests) != 2 {
		t.Fatalf("arrival check: %+v %v", attachment, err)
	}
	if refreshed := preview(); refreshed.Report.Combined != 1 || refreshed.AttachmentReport.Pending != 0 || refreshed.AttachmentReport.Combined != 0 {
		t.Fatal("overlapping simulations")
	}
	cross := a
	cross.WorkspaceID = uuid.NewString()
	if _, err := replay.Check(ctx, cross, req); !errors.Is(err, ErrImprovementChanged) {
		t.Fatalf("foreign ids: %v", err)
	}
	for _, test := range []struct {
		table    string
		expected int64
	}{
		{"support_coverage_gaps", 2}, {"support_gap_evidence", 2}, {"support_coverage_gap_merge_suggestions", 0}, {"support_coverage_recommendations", 0},
		{"support_improvement_follows", 0}, {"support_gap_suggestions", 0}, {"support_improvement_evaluations", 2},
	} {
		var n int64
		if err := db.Table(test.table).Where("workspace_id=?", ws).Count(&n).Error; err != nil || n != test.expected {
			t.Fatalf("%s changed %d %v", test.table, n, err)
		}
	}
	// A queued pair may predate a move to a restricted inbox. Do not
	// expose or judge it, and reject a stale manual submission.
	pair := &model.SupportCoverageGapMergeSuggestion{WorkspaceID: ws, SourceGapID: first.Items[0].ID, TargetGapID: first.Items[1].ID}
	if ok, err := repo.UpsertMergeSuggestion(ctx, pair); err != nil || !ok {
		t.Fatalf("seed duplicate pair: %v", err)
	}
	checkPairs := func(want int64) {
		t.Helper()
		if got, err := repo.CountReadyPairs(ctx, ws); err != nil || got != want {
			t.Fatalf("eligible pairs: %d / %v, want %d", got, err, want)
		}
	}
	checkPairs(1)
	if queue := preview().Baseline.Queue; queue.Pending != 1 || queue.Eligible != 1 || queue.Oldest == nil || queue.Retried != 0 {
		t.Fatalf("incorrect queue counts: %+v", queue)
	}
	// A claim, a scheduled retry and a manual decision are different
	// reasons for a nonempty queue with zero ready work.
	claim, err := repo.ClaimCoveragePair(ctx, ws, time.Now().UTC())
	if err != nil || claim == nil {
		t.Fatal(err)
	}
	if state := preview().Baseline.Queue; state.InProgress != 1 || state.Eligible+state.Waiting+state.NeedsReview != 0 {
		t.Fatal(state)
	}
	if err := repo.DeferCoveragePair(ctx, *claim, true); err != nil {
		t.Fatal(err)
	}
	if state := preview().Baseline.Queue; state.Waiting != 1 || state.Retried+state.InProgress+state.Eligible+state.NeedsReview != 0 {
		t.Fatal(state)
	}
	if err := db.Exec("UPDATE support_coverage_gap_merge_suggestions SET available_at=NULL WHERE workspace_id=? AND id=?", ws, claim.ID).Error; err != nil {
		t.Fatal(err)
	}
	claim, err = repo.ClaimCoveragePair(ctx, ws, time.Now().UTC())
	if err != nil || claim == nil {
		t.Fatal(err)
	}
	if err := repo.DeferCoveragePair(ctx, *claim, false); err != nil {
		t.Fatal(err)
	}
	if state := preview().Baseline.Queue; state.NeedsReview != 1 || state.Retried != 1 || state.InProgress+state.Eligible+state.Waiting != 0 {
		t.Fatal(state)
	}
	if err := db.Exec("UPDATE support_coverage_gap_merge_suggestions SET available_at=NULL,review_required=FALSE,attempt_count=0 WHERE workspace_id=? AND id=?", ws, claim.ID).Error; err != nil {
		t.Fatal(err)
	}
	inbox := uuid.NewString()
	if err := db.Exec("UPDATE support_conversations SET mailbox_id=? WHERE workspace_id=? AND id=?", inbox, ws, threads[0]).Error; err != nil {
		t.Fatal(err)
	}
	checkPairs(0)
	if leased, err := repo.ClaimCoveragePair(ctx, ws, time.Now()); err != nil || leased != nil {
		t.Fatalf("claimed a pair across inboxes: %v / %v", leased, err)
	}
	if err := repo.MergeGaps(ctx, ws, pair.SourceGapID, pair.TargetGapID); err == nil || !strings.Contains(err.Error(), "same inbox") {
		t.Fatalf("manual merge across inboxes: %v", err)
	}
	moved := preview()
	if len(moved.Comparisons) != 0 || moved.Report.Combined != 0 {
		t.Fatal("cross-inbox proposals")
	}
	candidates, err := repo.ListOpenGapsForClusterRebuild(ctx, ws, 10)
	if err != nil || len(candidates) != 2 {
		t.Fatalf("inbox candidates: %v %d", err, len(candidates))
	}
	if candidates[0].PairAudience == candidates[1].PairAudience {
		t.Fatal("cluster rebuild lost the audience boundary")
	}
	for _, thread := range threads {
		permitted, err := repo.CompatibleObservationGaps(ctx, ws, thread, candidates)
		if err != nil || len(permitted) != 1 {
			t.Fatalf("cross-inbox shortlist: %v %d", err, len(permitted))
		}
		for _, item := range moved.Items {
			if item.ID == permitted[0].ID && item.Conversations[0] != thread {
				t.Fatal("wrong inbox")
			}
		}
	}
	if _, err := replay.Check(ctx, a, req); !errors.Is(err, ErrImprovementChanged) {
		t.Fatalf("stale inbox reused %v", err)
	}
	if err := db.Exec("UPDATE support_conversations SET mailbox_id=NULL WHERE workspace_id=? AND id=?", ws, threads[0]).Error; err != nil {
		t.Fatal(err)
	}
	checkPairs(1)
	if err := db.Exec("UPDATE support_coverage_gaps SET title='New scope',updated_at=now() WHERE workspace_id=? AND id=?", ws, q.ID).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := replay.Check(ctx, a, req); !errors.Is(err, ErrImprovementChanged) {
		t.Fatalf("stale comparison: %v", err)
	}
	if preview().Report.Combined != 0 {
		t.Fatal("stale results reused")
	}
	if err := db.Exec(`UPDATE support_improvement_evaluations SET result=jsonb_set(result,'{usage}', '[{"charged_microusd":20},{"charged_microusd":12,"unsettled":true}]'::jsonb) WHERE workspace_id=? AND user_id=? AND fingerprint=?`, ws, reviewer, q.Fingerprint).Error; err != nil {
		t.Fatal(err)
	}
	if fresh := preview(); fresh.RetainedUsage == nil || fresh.RetainedUsage.Checks != 2 || fresh.RetainedUsage.ChargedMicrousd != 32 || fresh.RetainedUsage.Unsettled != 1 || len(fresh.Results) != 0 {
		t.Fatal("evidence changes must preserve charged usage without returning outdated evidence")
	}
	if err := db.Exec("UPDATE support_conversations SET status='spam' WHERE workspace_id=? AND id=?", ws, threads[0]).Error; err != nil {
		t.Fatal(err)
	}
	checkPairs(0)
	_, total, err = repo.ListGaps(scope, ws, model.SupportCoverageGapFilter{ImprovementView: "review", ReviewerID: reviewer})
	if err != nil || total != 1 {
		t.Fatalf("inaccessible source included: %d / %v", total, err)
	}
	if after := preview(); after.Baseline.Open != 1 || after.Report.Combined != 0 {
		t.Fatalf("unavailable source leaked: %+v", after.Baseline)
	}
	if counts := preview().Baseline.Withheld; counts == nil || counts.Spam != 1 || counts.Merged != 0 || counts.Missing != 0 {
		t.Fatalf("withheld rows must be accounted for once: %+v", counts)
	}
	member := a
	member.Role = model.RoleMember
	if memberReport, err := replay.Preview(ctx, member); err != nil || memberReport.Baseline.Withheld != nil {
		t.Fatalf("restricted reviewer must not learn hidden counts: %v", err)
	}
	if err := db.Exec("UPDATE support_conversations SET merged_into_id=? WHERE workspace_id=? AND id=?", threads[1], ws, threads[0]).Error; err != nil {
		t.Fatal(err)
	}
	if counts := preview().Baseline.Withheld; counts == nil || counts.Spam != 0 || counts.Merged != 1 {
		t.Fatalf("merged and spam counted twice: %+v", counts)
	}
	if len(fake.requests) != 2 {
		t.Fatal("stale comparisons triggered completion")
	}
}

func TestImprovementReplayPostgresSplitScopeAndIndividualChecks(t *testing.T) {
	db := openCoverageRunPostgres(t)
	a := authorization.Actor{WorkspaceID: uuid.NewString(), UserID: uuid.NewString(), WorkspaceMemberID: uuid.NewString(), Role: model.RoleOwner}
	seedCoverageRunWorkspace(t, db, a.WorkspaceID)
	if err := db.Exec("INSERT INTO users (id,email,full_name,password_hash) VALUES (?,?,'Reviewer','fixture')", a.UserID, a.UserID+"@example.invalid").Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	ctx := context.Background()
	repo := repository.NewSupportCoverageRepository(db)
	fake := &scriptedImprovementJudge{answers: []string{
		`{"status":"issues","reason":"Two separate procedures","issues":[{"request":"Reconnect an expired account","failure":"No reconnect steps","response":"","diagnosis":"missing_guidance","change":"Explain reconnect steps","conditions":"Account owner","unknowns":"","source_quote":"","messages":["m1"]},{"request":"Confirm current subscription price","failure":"No price","response":"","diagnosis":"policy","change":"Confirm subscription price","conditions":"Trial account","unknowns":"Which plan?","source_quote":"","messages":["m1"]}]}`,
		`{"decisions":[{"id":"c1","verdict":"same","confidence":0.99,"scope":"Account owners","change":"Show reconnect steps","reason":"Same procedure"}]}`,
		`{"action":"confirm_policy","change":"Ask the plan owner which price applies","basis":"Plan not known","test":"Ask as a trial owner","unknowns":"Current plan"}`,
	}}
	replay := NewImprovementReplay(repo, fake)
	load := func() *ImprovementPreview {
		t.Helper()
		s, err := replay.Preview(ctx, a)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	for i := range 2 {
		thread, gap := uuid.NewString(), uuid.NewString()
		seedCoverageRunConversation(t, db, a.WorkspaceID, thread, i+1, now)
		if err := db.Exec("UPDATE support_messages SET content=? WHERE workspace_id=? AND conversation_id=? AND sender_type='customer'", "How do I reconnect an expired account? What is my current subscription price?", a.WorkspaceID, thread).Error; err != nil {
			t.Fatal(err)
		}
		if _, _, err := repo.UpsertOpenGapByDedupeKeyNoBump(ctx, &model.SupportCoverageGap{ID: gap, WorkspaceID: a.WorkspaceID, DedupeKey: gap, Title: "Reconnect an expired account", FirstSeenAt: now, LastSeenAt: now, Metadata: json.RawMessage(`{}`)}); err != nil {
			t.Fatal(err)
		}
		if err := repo.CreateEvidence(ctx, &model.SupportGapEvidence{ID: uuid.NewString(), GapID: gap, WorkspaceID: a.WorkspaceID, CreatedAt: now, ConversationID: &thread, Excerpt: "Reconnect", EvidenceType: model.SupportCoverageGapSourceDailyConversationAnalysis}); err != nil {
			t.Fatal(err)
		}
	}
	first := load()
	q := first.Analyses[0]
	if res, err := replay.Check(ctx, a, ImprovementCheck{Kind: "analyze", Query: q, Budget: 200000}); err != nil || res.Error != "" {
		t.Fatal(res, err)
	}
	second := load()
	if second.Report.Splits != 1 || second.Report.Items != 2 || second.Report.Remaining != 3 || len(second.Changes) != 2 || len(second.Report.Changes) != 2 || len(second.Report.Mapping) != 2 {
		t.Fatal(second.Report)
	}
	var reconnect, billing ImprovementPreviewItem
	for _, part := range second.Changes {
		if part.Origin != q.ID || part.ProposalVersion == "" || len(part.Sources) != 1 {
			t.Fatal("untraceable split")
		}
		if strings.Contains(part.Facts.Request, "Reconnect") {
			reconnect = part
		} else {
			billing = part
		}
	}
	var compare improvement.Query
	for _, c := range second.Comparisons {
		if c.ID == reconnect.ID {
			compare = c
		}
	}
	if len(compare.Candidates) != 1 || compare.Candidates[0].ID == q.ID || compare.Origin != q.ID {
		t.Fatalf("bad query %+v", compare)
	}
	wrong := compare
	wrong.Origin = compare.Candidates[0].ID
	if _, err := replay.Check(ctx, a, ImprovementCheck{Kind: "compare", Query: wrong, Budget: 200000}); !errors.Is(err, ErrImprovementChanged) {
		t.Fatalf("forged parent: %v", err)
	}
	if res, err := replay.Check(ctx, a, ImprovementCheck{Kind: "compare", Query: compare, Budget: 200000}); err != nil || res.Error != "" {
		t.Fatal(res, err)
	}
	proposal := improvement.Query{ID: billing.ID, Origin: billing.Origin, Fingerprint: billing.ProposalVersion}
	if res, err := replay.Check(ctx, a, ImprovementCheck{Kind: "propose", Query: proposal, Budget: 200000}); err != nil || res.Error != "" {
		t.Fatal(res, err)
	}
	last := load()
	if last.Report.Combined != 1 || last.Report.Remaining != 2 || last.Revision != first.Revision || len(last.Results) != 3 || len(fake.requests) != 3 {
		t.Fatal(last.Report)
	}
	for _, table := range []string{"support_coverage_gaps", "support_gap_evidence"} {
		var count int64
		if err := db.Table(table).Where("workspace_id=?", a.WorkspaceID).Count(&count).Error; err != nil || count != 2 {
			t.Fatalf("%s changed %d %v", table, count, err)
		}
	}
}
