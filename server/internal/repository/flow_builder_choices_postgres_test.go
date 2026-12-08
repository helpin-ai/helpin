package repository

import (
	"context"
	"os"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// The production path filters JSONB targets, including the selected custom
// agent version, before applying the page limit. All tables are transaction-local.
func TestFlowBuilderPostgresAgentChoices(t *testing.T) {
	dsn := os.Getenv("FLOW_BUILDER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires a disposable PostgreSQL test database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	t.Cleanup(func() { tx.Rollback() })
	const ws = "00000000-0000-0000-0000-000000000001"
	const agent = "00000000-0000-0000-0000-000000000002"
	const team = "00000000-0000-0000-0000-000000000003"
	const version = "00000000-0000-0000-0000-000000000004"
	for _, ddl := range []string{
		"CREATE TEMP TABLE agents (id uuid, workspace_id uuid, name text, is_system bool, allowed_targets jsonb, active_version_id uuid, team_id uuid, preset_key text, preset_version_key text)",
		"CREATE TEMP TABLE agent_versions (id uuid, workspace_id uuid, agent_id uuid, version_key text, allowed_targets jsonb, deleted_at timestamptz)",
		"CREATE TEMP TABLE agent_team_access (agent_id uuid, team_id uuid)",
	} {
		if err := tx.Exec(ddl).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Exec(`INSERT INTO agents VALUES(?,?,'100% Reviewer',false,'["task"]',?,NULL,NULL,NULL)`, agent, ws, version).Error; err != nil {
		t.Fatal(err)
	}
	if err := tx.Exec(`INSERT INTO agent_versions VALUES(?,?,?,'v2','["repository"]',NULL)`, version, ws, agent).Error; err != nil {
		t.Fatal(err)
	}
	if err := tx.Exec("INSERT INTO agent_team_access VALUES(?,?)", agent, team).Error; err != nil {
		t.Fatal(err)
	}
	repo := NewDockChatRepository(tx)
	search := FlowBuilderLookup{Kind: "agents", Query: "100%", TargetType: "repository"}
	rows, err := repo.FetchFlowBuilderChoices(context.Background(), ws, search, false, []string{team}, 17)
	if err != nil || len(rows) != 1 || rows[0].ID != agent {
		t.Fatalf("effective targets: %+v, %v", rows, err)
	}
	rows, err = repo.FetchFlowBuilderChoices(context.Background(), ws, search, false, nil, 17)
	if err != nil || len(rows) != 0 {
		t.Fatalf("inaccessible agent: %+v, %v", rows, err)
	}
	search.TargetType = "task"
	rows, err = repo.FetchFlowBuilderChoices(context.Background(), ws, search, true, nil, 17)
	if err != nil || len(rows) != 0 {
		t.Fatalf("inactive targets: %+v, %v", rows, err)
	}
	// Legacy system agents can inherit preset targets from a JSON null.
	if err := tx.Exec(`UPDATE agents SET is_system=true, allowed_targets='null'::jsonb WHERE id=?`, agent).Error; err != nil {
		t.Fatal(err)
	}
	rows, err = repo.FetchFlowBuilderChoices(context.Background(), ws, search, true, nil, 17)
	if err != nil || len(rows) != 1 {
		t.Fatalf("system preset fallback: %+v, %v", rows, err)
	}
	search.ID = "invalid"
	rows, err = repo.FetchFlowBuilderChoices(context.Background(), ws, search, true, nil, 17)
	if err != nil || len(rows) != 0 {
		t.Fatalf("invalid reference: %+v, %v", rows, err)
	}
}
