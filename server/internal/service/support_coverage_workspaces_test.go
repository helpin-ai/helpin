package service

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/repository"
)

const coverageRebuildJobsDDL = `CREATE TABLE support_coverage_rebuild_jobs (
	workspace_id TEXT PRIMARY KEY, due_at DATETIME, lease_id TEXT, lease_until DATETIME,
	after_gap_id TEXT, failures INTEGER NOT NULL DEFAULT 0, refresh_requested BOOLEAN NOT NULL DEFAULT false)`

func TestCoverageDiscoveryIncludesNewAndQueuedWorkspacesBeyondFirstPage(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Add(-time.Hour)
	for _, stmt := range []string{
		coverageRebuildJobsDDL,
		"CREATE TABLE sample_data_items (entity_id TEXT)",
		"CREATE TABLE support_conversations (id TEXT, workspace_id TEXT, status TEXT, updated_at DATETIME, resolved_at DATETIME)",
		"CREATE TABLE coverage_analysis_attempts (id TEXT, logical_work_key TEXT, lease_expires_at DATETIME, workspace_id TEXT, source_kind TEXT, source_id TEXT, status TEXT, retry_at DATETIME, created_at DATETIME, attempt INT)",
		"CREATE TABLE coverage_findings (workspace_id TEXT, is_current BOOLEAN, assignment_status TEXT)",
		"CREATE TABLE support_coverage_conversation_analyses (workspace_id TEXT, status TEXT, has_gap BOOLEAN, gap_id TEXT, confidence REAL, analyzer_version TEXT NOT NULL DEFAULT 'v4')",
		"CREATE TABLE support_coverage_gap_merge_suggestions (workspace_id TEXT, status TEXT, review_required BOOLEAN DEFAULT 0, available_at DATETIME, lease_until DATETIME)",
		"INSERT INTO coverage_findings VALUES ('ws-0010',1,'pending'), ('zz-backlog',1,'retryable'), ('zz-obsolete',0,'pending')",
		"INSERT INTO coverage_analysis_attempts (workspace_id,status) VALUES ('zz-retry','queued')",
		"INSERT INTO support_coverage_conversation_analyses VALUES ('zz-superseded','analyzed',1,NULL,0.9,'v4:before:rebuild')",
		`INSERT INTO support_coverage_conversation_analyses (workspace_id,status,has_gap,gap_id,confidence) VALUES
			('ws-0001','analyzed',1,NULL,0.9), ('ws-0010','analyzed',1,NULL,0.9),
			('zz-unlinked','analyzed',1,NULL,0.9), ('zz-unlinked','analyzed',1,NULL,0.7),
			('zz-linked','analyzed',1,'completed',0.9), ('zz-low','analyzed',1,NULL,0.1),
			('zz-failed','failed',1,NULL,0.9), ('zz-no-gap','analyzed',0,NULL,0.9)`,
		`INSERT INTO support_coverage_gap_merge_suggestions (workspace_id,status,review_required) VALUES
			('ws-0001','pending',0), ('zz-new','pending',0), ('zz-ready','pending',0),
			('zz-human','pending',1), ('zz-rejected','rejected',0)`,
		"INSERT INTO sample_data_items VALUES ('sample')",
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Exec(`INSERT INTO support_coverage_rebuild_jobs(workspace_id,due_at,lease_until) VALUES
		('zz-resume',?,NULL), ('zz-paused',NULL,NULL), ('zz-sleeping',?,NULL), ('zz-claimed',?,?), ('ws-0001',?,NULL)`,
		now, now.Add(2*time.Hour), now, now.Add(2*time.Hour), now).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO support_coverage_gap_merge_suggestions (workspace_id,status,available_at,lease_until) VALUES
		('zz-expired','pending',?,?), ('zz-wait','pending',?,NULL), ('zz-leased','pending',NULL,?)`,
		now, now, now.Add(2*time.Hour), now.Add(2*time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`WITH RECURSIVE seq(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM seq WHERE i<1001)
		INSERT INTO support_conversations
		SELECT i, printf('ws-%04d',i), 'resolved', ?, ? FROM seq`, now, now).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO support_conversations VALUES
		('sample','zz-demo','resolved',?,?), ('spam','zz-spam','spam',?,?),
		('first','zz-new','resolved',?,?)`, now, now, now, now, now, now).Error; err != nil {
		t.Fatal(err)
	}
	policy, err := NewCoverageRolloutPolicy("v2_write", `{"ws-0001":"disabled"}`)
	if err != nil {
		t.Fatal(err)
	}
	gaps := repository.NewSupportCoverageRepository(db)
	analyzer := NewSupportCoverageDailyAnalyzer(nil, "", "").
		SetCoverageRepositories(gaps, repository.NewSupportCoverageAnalysisRepository(db)).
		SetDuplicateChecker(NewSupportCoverageClusterRebuildService(gaps, nil, "").SetNeedJudge(&needMatchLLM{})).
		SetConversationRepositories(repository.NewSupportConversationRepository(db), nil).
		SetCoverageV2Repository(repository.NewCoverageV2Repository(db)).
		SetCoverageRolloutPolicy(policy)
	got, err := analyzer.ListWorkspacesForDailyAnalysis(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for i := 2; i <= 1001; i++ {
		want = append(want, fmt.Sprintf("ws-%04d", i))
	}
	want = append(want, "zz-backlog", "zz-expired", "zz-new", "zz-ready", "zz-resume", "zz-retry", "zz-unlinked")
	if !slices.Equal(got, want) {
		t.Fatalf("got %d workspaces, want %d including a new workspace and queued-only work", len(got), len(want))
	}
}
