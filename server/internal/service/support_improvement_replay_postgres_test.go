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
	if strings.Contains(string(data), "private note never expose") {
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
	inbox := uuid.NewString()
	if err := db.Exec("UPDATE support_conversations SET mailbox_id=? WHERE workspace_id=? AND id=?", inbox, ws, threads[0]).Error; err != nil {
		t.Fatal(err)
	}
	moved := preview()
	if len(moved.Comparisons) != 0 || moved.Report.Combined != 0 {
		t.Fatal("cross-inbox proposals")
	}
	candidates, err := repo.ListOpenGapsForClusterRebuild(ctx, ws, 10)
	if err != nil || len(candidates) != 2 {
		t.Fatalf("inbox candidates: %v %d", err, len(candidates))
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
	if err := db.Exec("UPDATE support_coverage_gaps SET title='New scope',updated_at=now() WHERE workspace_id=? AND id=?", ws, q.ID).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := replay.Check(ctx, a, req); !errors.Is(err, ErrImprovementChanged) {
		t.Fatalf("stale comparison: %v", err)
	}
	if preview().Report.Combined != 0 {
		t.Fatal("stale results reused")
	}
	if err := db.Exec("UPDATE support_conversations SET status='spam' WHERE workspace_id=? AND id=?", ws, threads[0]).Error; err != nil {
		t.Fatal(err)
	}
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
