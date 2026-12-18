//go:build integration

package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

// Exercise the actual daily worker, PostgreSQL JSON and vector candidate
// queries, workspace queues and restore decision. Only model I/O is scripted.
func TestCoverageIgnoredPostgresDailyAnalysis(t *testing.T) {
	db := openCoverageRunPostgres(t)
	ctx := context.Background()
	policy, err := NewCoverageRolloutPolicy("v2_write", "{}")
	if err != nil {
		t.Fatal(err)
	}
	repo := repository.NewSupportCoverageRepository(db)
	actor := uuid.NewString()
	for _, tc := range []struct {
		name    string
		vectors bool
	}{
		{name: "normalized question"},
		{name: "semantic match", vectors: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := uuid.NewString()
			seedCoverageRunWorkspace(t, db, ws)
			seed := ignoredFinding(t, ws, uuid.NewString())
			answer := string(seed.RawOutput)
			next := answer
			if tc.vectors {
				next = strings.Replace(answer, "Can I get a custom quote?", "Can sales give me a tailored price?", 1)
			}
			judge := &scriptedImprovementJudge{answers: []string{answer, next, ignoredRepeatAnswer, answer}}
			s := newIgnoredAnalyzer(t, db, judge).SetCoverageRolloutPolicy(policy).
				SetCoverageV2Repository(repository.NewCoverageV2Repository(db)).
				SetConversationRepositories(repository.NewSupportConversationRepository(db), repository.NewSupportMessageRepository(db))
			if tc.vectors {
				s.SetEmbeddingProvider(fixedCoverageEmbeddings{}, "")
			}
			start := time.Now().UTC().Truncate(time.Second).Add(-48 * time.Hour)
			run := func(i int, restricted bool) {
				t.Helper()
				thread := uuid.NewString()
				window := start.Add(time.Duration(i) * 12 * time.Hour)
				seedCoverageRunConversation(t, db, ws, thread, i+1, window.Add(time.Hour))
				if restricted {
					if err := db.Exec("UPDATE support_conversations SET mailbox_id=? WHERE workspace_id=? AND id=?", uuid.NewString(), ws, thread).Error; err != nil {
						t.Fatal(err)
					}
				}
				if err := s.RunWorkspaceDailyAnalysis(ctx, ws, window, window.Add(12*time.Hour)); err != nil {
					t.Fatal(err)
				}
			}
			queue := func(view string, n int) []model.SupportCoverageGapListItem {
				t.Helper()
				rows, total, err := repo.ListGaps(ctx, ws, model.SupportCoverageGapFilter{ImprovementView: view, ReviewerID: actor})
				if err != nil || len(rows) != n || total != int64(n) {
					t.Fatalf("%s: rows=%d total=%d expected=%d err=%v", view, len(rows), total, n, err)
				}
				return rows
			}
			run(0, false)
			gap := queue("needs_action", 1)[0]
			if !tc.vectors {
				// Previously created improvements have just the primary analysis ID.
				if err := db.Exec(`UPDATE support_coverage_gaps SET metadata = metadata - 'primary_evidence_key'
					WHERE workspace_id = ? AND id = ?`, ws, gap.ID).Error; err != nil {
					t.Fatal(err)
				}
			}
			if err := repo.MarkGapRejected(ctx, ws, gap.ID, actor, nil); err != nil {
				t.Fatal(err)
			}
			run(1, false)
			queue("needs_action", 0)
			queue("resolved", 0)
			row := queue("ignored", 1)[0]
			if row.ID != gap.ID || row.EvidenceCount != 2 || row.ConversationsAll != 2 || row.RecurrenceReopened {
				t.Fatalf("ignored history: id=%s evidence=%d conversations=%d", row.ID, row.EvidenceCount, row.ConversationsAll)
			}
			run(2, true)
			if len(judge.requests) != 4 {
				t.Fatalf("unexpected model calls across inboxes: %d", len(judge.requests))
			}
			if queue("needs_action", 1)[0].ID == gap.ID || queue("ignored", 1)[0].ConversationsAll != 2 {
				t.Fatal("cross-inbox match")
			}
			if err := repo.RestoreImprovement(ctx, ws, actor, gap.ID, model.SupportCoverageGapStatusRejected); err != nil {
				t.Fatal(err)
			}
			queue("ignored", 0)
			queue("needs_action", 2)
		})
	}
}
