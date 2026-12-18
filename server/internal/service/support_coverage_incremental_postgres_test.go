//go:build integration

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

// Savepoints let both paths see exactly the same gaps, reviewer decisions,
// embedding cache and prior history. The whole fixture rolls back at the end.
type coverageHybridFixture struct {
	db      *gorm.DB
	ws      string
	repo    *repository.SupportCoverageRepository
	checker *SupportCoverageClusterRebuildService
}

func newCoverageHybridFixture(t testing.TB) *coverageHybridFixture {
	t.Helper()
	db := openCoverageRunPostgres(t).Begin()
	if db.Error != nil {
		t.Fatal(db.Error)
	}
	t.Cleanup(func() {
		if err := db.Rollback().Error; err != nil {
			t.Error(err)
		}
	})
	ws := uuid.NewString()
	seedCoverageRunWorkspace(t, db, ws)
	repo := repository.NewSupportCoverageRepository(db)
	return &coverageHybridFixture{db: db, ws: ws, repo: repo, checker: NewSupportCoverageClusterRebuildService(repo, nil, "")}
}

func hybridVector(axis int) []float32 {
	v := make([]float32, coverageEmbeddingDimensions)
	v[axis] = 1
	return v
}

func (f *coverageHybridFixture) add(t testing.TB, need string, vector []float32) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC().Truncate(time.Microsecond)
	gap := model.SupportCoverageGap{
		ID: id, WorkspaceID: f.ws, DedupeKey: id, Title: "Issue " + id, Status: "open", GapKind: "content", GapCategory: model.SupportCoverageGapCategoryKnowledge,
		FirstSeenAt: now, LastSeenAt: now, Metadata: []byte("{}"),
		Embedding: coverageVectorLiteral(vector), EmbeddingTextHash: coverageEmbeddingTextHash(coverageJoinEmbeddingParts(need, "Issue "+id)),
		EmbeddingDimensions: len(vector), EmbeddingVersion: coverageGapEmbeddingVersion, EmbeddingUpdatedAt: &now,
		EmbeddingProvider: coverageEmbeddingProviderName, EmbeddingModel: coverageDefaultEmbeddingModel,
	}
	if err := f.db.Create(&gap).Error; err != nil {
		t.Fatal(err)
	}
	if need != "" {
		metadata, _ := json.Marshal(map[string]string{"customer_need": need})
		if err := f.repo.CreateEvidence(context.Background(), &model.SupportGapEvidence{
			ID: uuid.NewString(), WorkspaceID: f.ws, GapID: id, EvidenceType: "search", SourceKey: id, Metadata: metadata, CreatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func (f *coverageHybridFixture) run(t testing.TB, full bool) *SupportCoverageClusterRebuildResult {
	t.Helper()
	ctx := context.Background()
	var result *SupportCoverageClusterRebuildResult
	var err error
	if full {
		result, err = f.checker.RebuildWorkspace(ctx, f.ws)
	} else {
		result, err = f.checker.RebuildScheduled(ctx, f.ws, true)
	}
	for range 40 {
		if err != nil {
			t.Fatal(err)
		}
		if result.Progress == nil || result.Progress.Next == nil {
			return result
		}
		if result.Progress.Waiting > 0 {
			t.Fatal("unexpected unusable embedding")
		}
		result, err = f.checker.RebuildScheduled(ctx, f.ws, false)
	}
	t.Fatal("check did not terminate")
	return nil
}

func (f *coverageHybridFixture) pairs(t testing.TB) []string {
	t.Helper()
	var keys []string
	if err := f.db.Table("support_coverage_gap_merge_suggestions").Where("workspace_id=? AND status='pending'", f.ws).Order("pair_key").Pluck("pair_key", &keys).Error; err != nil {
		t.Fatal(err)
	}
	return keys
}

func TestCoverageIncrementalPostgresMatchesExhaustive(t *testing.T) {
	f := newCoverageHybridFixture(t)
	ctx := context.Background()
	keyword := f.add(t, "Contraseña olvidada", hybridVector(0))
	semantic := f.add(t, "Remove card", hybridVector(1))
	boundary := f.add(t, "Payment delayed", hybridVector(2))
	f.add(t, "Shipping question", hybridVector(3))
	separate := f.add(t, "Pause membership", hybridVector(4))
	for i := range 132 {
		f.add(t, "", hybridVector(20+i))
	}
	if result := f.run(t, false); result.GapsScanned != 137 || result.SuggestionsCreated != 0 {
		t.Fatalf("cold start: %+v", result)
	}
	// One normalized text match with orthogonal vectors and two semantic
	// matches, including a score just above the cutoff. The weaker fourth
	// candidate and a human keep-separate pair must be absent.
	withScore := func(axis int, score float64) []float32 {
		v := hybridVector(axis)
		v[axis] = float32(score)
		v[axis+10] = float32(math.Sqrt(1 - score*score))
		return v
	}
	newKeyword := f.add(t, "¡OLVIDADA, contraseña!", hybridVector(5))
	newSemantic := f.add(t, "Delete payment method", withScore(1, .92))
	newBoundary := f.add(t, "Late transfer", withScore(2, coverageClusterEmbeddingSuggest+.000001))
	f.add(t, "Late shipment", withScore(3, coverageClusterEmbeddingSuggest-.000001))
	newSeparate := f.add(t, "Stop membership", hybridVector(4))
	reviewer := uuid.NewString()
	if err := f.repo.UpsertGapPairDecision(ctx, &model.SupportCoverageGapPairDecision{
		WorkspaceID: f.ws, GapAID: separate, GapBID: newSeparate, DecidedBy: &reviewer,
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SavePoint("delta").Error; err != nil {
		t.Fatal(err)
	}
	delta := f.run(t, false)
	got := f.pairs(t)
	if delta.Progress == nil || delta.Progress.Reused != 137 || delta.GapsScanned != 5 || delta.EmbeddingsCreated != 0 || delta.AutoMerged != 0 {
		t.Fatalf("unexpected incremental pass: %+v / %+v", delta, delta.Progress)
	}
	if err := f.db.RollbackTo("delta").Error; err != nil {
		t.Fatal(err)
	}
	full := f.run(t, true)
	want := f.pairs(t)
	explicit := []string{repository.CoverageGapPairKey(keyword, newKeyword), repository.CoverageGapPairKey(semantic, newSemantic), repository.CoverageGapPairKey(boundary, newBoundary)}
	slices.Sort(explicit)
	if full.GapsScanned != 142 || !slices.Equal(want, explicit) || !slices.Equal(got, want) {
		t.Fatalf("incremental=%v full=%v expected=%v", got, want, explicit)
	}
}

func TestCoverageIncrementalPostgresInboxMoveAndSpam(t *testing.T) {
	f := newCoverageHybridFixture(t)
	ctx := context.Background()
	first, other := uuid.NewString(), uuid.NewString()
	mailbox, otherInbox := uuid.NewString(), uuid.NewString()
	add := func(id, inbox string, n int) {
		now := time.Now().UTC()
		seedCoverageRunConversation(t, f.db, f.ws, id, n, now)
		if err := f.db.Exec("UPDATE support_conversations SET mailbox_id=? WHERE workspace_id=? AND id=?", inbox, f.ws, id).Error; err != nil {
			t.Fatal(err)
		}
		gap := f.add(t, "", hybridVector(1))
		if err := f.repo.CreateEvidence(ctx, &model.SupportGapEvidence{ID: uuid.NewString(), WorkspaceID: f.ws, GapID: gap, ConversationID: &id, EvidenceType: model.SupportEventHumanReplyAfterAI, SourceKey: id, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	add(first, mailbox, 1)
	f.run(t, false)
	add(other, otherInbox, 2)
	if result := f.run(t, false); result.SuggestionsCreated != 0 || result.Progress.Reused != 1 {
		t.Fatalf("inbox leak: %+v", result)
	}
	if err := f.db.Exec("UPDATE support_conversations SET mailbox_id=? WHERE workspace_id=? AND id=?", mailbox, f.ws, other).Error; err != nil {
		t.Fatal(err)
	}
	if result := f.run(t, false); result.SuggestionsCreated != 1 || result.GapsScanned != 1 {
		t.Fatalf("inbox move missed: %+v", result)
	}
	if err := f.db.Exec("UPDATE support_conversations SET status='spam' WHERE workspace_id=? AND id=?", f.ws, first).Error; err != nil {
		t.Fatal(err)
	}
	f.run(t, false)
	if keys := f.pairs(t); len(keys) != 0 {
		t.Fatalf("spam pair retained: %v", keys)
	}
}

func TestCoverageIncrementalPostgresEligibleMatchAfterFullPage(t *testing.T) {
	f := newCoverageHybridFixture(t)
	var ids []string
	for range coverageRebuildPageSize + 3 {
		ids = append(ids, f.add(t, "", hybridVector(0)))
	}
	slices.Sort(ids)
	last := ids[len(ids)-1]
	setAction := func(id string) {
		if err := f.db.Exec("UPDATE support_coverage_gaps SET gap_kind='action' WHERE workspace_id=? AND id=?", f.ws, id).Error; err != nil {
			t.Fatal(err)
		}
	}
	// All rows clear the retrieval threshold. Only the final candidate is
	// compatible with the new gap, so any top-k cutoff loses the match.
	setAction(last)
	f.run(t, false)
	newID := f.add(t, "", hybridVector(0))
	setAction(newID)
	result := f.run(t, false)
	if result.Progress == nil || result.Progress.Reused != len(ids) || result.GapsScanned != 1 {
		t.Fatalf("expected one new gap: %+v", result)
	}
	pairs, err := f.repo.ListMergeSuggestionsForGap(context.Background(), f.ws, newID)
	if err != nil || len(pairs) != 1 || pairs[0].PairKey != repository.CoverageGapPairKey(newID, last) {
		t.Fatalf("later eligible match missed: %+v / %v", pairs, err)
	}
}

func BenchmarkCoverageIncrementalPostgres(b *testing.B) {
	for _, sample := range []struct {
		history, added int
		dense          bool
	}{
		{128, 1, false}, {1000, 1, false}, {1000, 16, true},
	} {
		b.Run(fmt.Sprintf("history=%d/added=%d/dense=%t", sample.history, sample.added, sample.dense), func(b *testing.B) {
			f := newCoverageHybridFixture(b)
			vector := func(i int) []float32 {
				if !sample.dense {
					return hybridVector(i)
				}
				random := rand.New(rand.NewPCG(uint64(i), 42))
				v := make([]float32, coverageEmbeddingDimensions)
				for j := range v {
					v[j] = random.Float32()*2 - 1
				}
				return v
			}
			original := make([]string, sample.history)
			for i := range sample.history {
				original[i] = f.add(b, fmt.Sprintf("Need %d", i), vector(i))
			}
			f.run(b, false)
			var expected []string
			for i := range sample.added {
				fresh := f.add(b, fmt.Sprintf("Fresh need %d", i), vector(i))
				expected = append(expected, repository.CoverageGapPairKey(original[i], fresh))
			}
			slices.Sort(expected)
			if err := f.db.SavePoint("before_check").Error; err != nil {
				b.Fatal(err)
			}
			for _, mode := range []string{"incremental", "exhaustive"} {
				b.Run(mode, func(b *testing.B) {
					b.ReportAllocs()
					b.StopTimer()
					for range b.N {
						if err := f.db.RollbackTo("before_check").Error; err != nil {
							b.Fatal(err)
						}
						b.StartTimer()
						result := f.run(b, mode == "exhaustive")
						b.StopTimer()
						if result.SuggestionsCreated != sample.added || result.EmbeddingsCreated != 0 || !slices.Equal(f.pairs(b), expected) {
							b.Fatalf("unexpected result %+v", result)
						}
						b.ReportMetric(float64(result.GapsScanned), "fresh-gaps/op")
					}
				})
			}
		})
	}
}
