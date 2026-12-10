package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm"
	"testing"
	"time"
)

func TestSupportImprovementsQueues(t *testing.T) {
	db := setupSupportCoverageTestDB(t)
	if err := db.AutoMigrate(&model.SupportImprovementFollow{}); err != nil {
		t.Fatal(err)
	}
	repo := NewSupportCoverageRepository(db)
	ctx := context.Background()
	now := time.Now().UTC()
	for _, g := range []struct{ id, ws, status string }{{"a", "w", "open"}, {"b", "w", "open"}, {"c", "w", "done"}, {"d", "foreign", "open"}} {
		gap := model.SupportCoverageGap{ID: g.id, WorkspaceID: g.ws, DedupeKey: g.id, Title: g.id, Status: g.status, Metadata: json.RawMessage(`{}`), FirstSeenAt: now, LastSeenAt: now}
		if err := db.Create(&gap).Error; err != nil {
			t.Fatal(err)
		}
	}
	queue := func(view, user string, n int) []model.SupportCoverageGapListItem {
		t.Helper()
		rows, total, err := repo.ListGaps(ctx, "w", model.SupportCoverageGapFilter{ImprovementView: view, ReviewerID: user})
		if err != nil || int(total) != n || len(rows) != n {
			t.Fatalf("%s: rows=%d total=%d want=%d err=%v", view, len(rows), total, n, err)
		}
		return rows
	}
	queue("review", "user", 2)
	if err := repo.SetImprovementFollow(ctx, "w", "user", "d", true, "watch"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("foreign gap: %v", err)
	}
	if err := repo.SetImprovementFollow(ctx, "w", "user", "a", true, "watch"); err != nil {
		t.Fatal(err)
	}
	first := queue("following", "user", 1)[0].FollowedAt
	if first == nil {
		t.Fatal("missing followed time")
	}
	for i, conv := range []string{"old", "old", "new", "new"} {
		at := first.Add(time.Hour)
		if i == 0 {
			at = first.Add(-time.Hour)
		}
		ev := model.SupportGapEvidence{ID: fmt.Sprint(i), WorkspaceID: "w", GapID: "a", EvidenceType: "message", ConversationID: &conv, CreatedAt: at}
		if err := repo.CreateEvidence(ctx, &ev); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.SetImprovementFollow(ctx, "w", "user", "a", true, "watch"); err != nil {
		t.Fatal(err)
	}
	row := queue("following", "user", 1)[0]
	if row.NewConversations != 1 || !row.FollowedAt.Equal(*first) {
		t.Fatalf("retry changed follow window or counted repeat evidence: %+v", row)
	}
	queue("review", "user", 1)
	queue("review", "another", 2)
	queue("following", "another", 0)
	queue("", "", 3)
	if err := repo.SetImprovementFollow(ctx, "w", "user", "a", false, "watch"); err != nil {
		t.Fatal(err)
	}
	queue("review", "user", 2)
	if err := repo.ResolveImprovement(ctx, "w", "user", "a"); err != nil {
		t.Fatal(err)
	}
	resolved := queue("following", "user", 1)[0]
	if resolved.Status != "done" || resolved.IssueResolved == nil || !*resolved.IssueResolved {
		t.Fatal("resolution missing from Following")
	}
	if err := repo.ResolveImprovement(ctx, "w", "user", "a"); err != nil {
		t.Fatal(err)
	}
	queue("review", "user", 1)
}
