//go:build integration

package service

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestImprovementNewWorkspacesPostgres(t *testing.T) {
	db := openCoverageRunPostgres(t)
	ctx := context.Background()
	policy, err := NewCoverageRolloutPolicy("v2_write", "{}")
	if err != nil {
		t.Fatal(err)
	}
	gaps := repository.NewSupportCoverageRepository(db)
	analyzer := NewSupportCoverageDailyAnalyzer(&conversationScriptedLLM{}, "", "").
		SetCoverageRolloutPolicy(policy).
		SetCoverageRepositories(gaps, repository.NewSupportCoverageAnalysisRepository(db)).
		SetCoverageV2Repository(repository.NewCoverageV2Repository(db)).
		SetConversationRepositories(repository.NewSupportConversationRepository(db), repository.NewSupportMessageRepository(db))
	judge := &scriptedImprovementJudge{}
	replay := NewImprovementReplay(gaps, judge)
	actor := authorization.Actor{Role: model.RoleOwner, UserID: uuid.NewString()}
	end := time.Now().UTC().Truncate(time.Second)
	start := end.Add(-12 * time.Hour)
	var first ImprovementCheck
	for i := range 2 {
		actor.WorkspaceID, actor.WorkspaceMemberID = uuid.NewString(), uuid.NewString()
		ws := actor.WorkspaceID
		seedCoverageRunWorkspace(t, db, ws)
		empty, err := replay.Preview(ctx, actor)
		if err != nil || len(empty.Items) != 0 || empty.Report.Items != 0 || len(empty.Results) != 0 {
			t.Fatalf("new workspace preview = %+v, err = %v", empty, err)
		}
		// This first resolution was too recent for the previous scheduled
		// run. A new workspace has no previous cursor to bridge the delay.
		thread := uuid.NewString()
		seedCoverageRunConversation(t, db, ws, thread, 1, start.Add(-coverageAnalysisSettleDelay/2))
		if i == 1 {
			analyzer.SetEmbeddingProvider(&fakeCoverageEmbeddingProvider{vectors: [][]float32{nil}}, "")
		}
		for _, offset := range []time.Duration{0, time.Minute} {
			if err := analyzer.RunWorkspaceDailyAnalysis(ctx, ws, start, end.Add(offset)); err != nil {
				t.Fatal(err)
			}
		}
		got, err := replay.Preview(ctx, actor)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Items) != 1 || got.Baseline.MissingVectors != 1 || len(got.Analyses) != 1 ||
			len(got.Comparisons) != 0 || len(got.Arrivals) != 0 || got.Report.Remaining != 1 ||
			!slices.Equal(got.Items[0].Conversations, []string{thread}) || len(got.Items[0].Evidence) != 1 {
			t.Fatalf("expected one independent first issue without embeddings or documents, got %+v", got.Baseline)
		}
		if i == 0 {
			first = ImprovementCheck{Kind: "analyze", Query: got.Analyses[0], Budget: 50000}
		} else if _, err := replay.Check(ctx, actor, first); !errors.Is(err, ErrImprovementChanged) {
			t.Fatalf("accepted another workspace's evidence: %v", err)
		}

		// Once the first gap exists, a second conversation with the same
		// confirmed need should add evidence only in the current workspace.
		second := uuid.NewString()
		seedCoverageRunConversation(t, db, ws, second, 2, end.Add(-time.Minute))
		if err := analyzer.RunWorkspaceDailyAnalysis(ctx, ws, end, end.Add(12*time.Hour)); err != nil {
			t.Fatal(err)
		}
		again, err := replay.Preview(ctx, actor)
		if err != nil {
			t.Fatal(err)
		}
		if len(again.Items) != 1 || again.Items[0].ID != got.Items[0].ID ||
			len(again.Items[0].Evidence) != 2 || len(again.Items[0].Conversations) != 2 ||
			!slices.Contains(again.Items[0].Conversations, thread) || !slices.Contains(again.Items[0].Conversations, second) {
			t.Fatalf("second conversation lost, duplicated or attached elsewhere: %+v", again.Baseline)
		}
	}
	if len(judge.requests) != 0 {
		t.Fatal("reading a preview or rejecting foreign evidence called a model")
	}
}
