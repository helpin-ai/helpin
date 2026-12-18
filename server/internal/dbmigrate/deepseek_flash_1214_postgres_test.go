//go:build integration

package dbmigrate

import (
	"context"
	"database/sql"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestDeepSeekFlash1214Postgres(t *testing.T) {
	for _, variant := range []string{"shipped", "provisioned", "consolidated", "model", "controls", "revision", "fallback", "name", "grant", "deleted", "connection"} {
		t.Run(variant, func(t *testing.T) {
			testStandardAIProfileResetPostgres(t, func(ctx context.Context, db *sql.DB, workspace string) {
				exec := func(query string, args ...any) {
					t.Helper()
					if _, err := db.ExecContext(ctx, query, args...); err != nil {
						t.Fatal(err)
					}
				}
				small := model.StandardAIProfileID(workspace, "small")
				const alternate = "00000000-0000-0000-0000-000000000075"
				if variant == "consolidated" {
					exec(`INSERT INTO ai_connections(id,workspace_id,scope,funding,name,provider,status)
						VALUES ($1,$2,'workspace','managed','Existing','openrouter','connected')`, alternate, workspace)
				}
				exec(`ALTER TABLE ai_profiles ADD COLUMN agent_grant_id uuid`)
				exec(`DELETE FROM schema_migrations WHERE version IN ('202609140012','202609140014','202610190002')`)
				if err := Up(ctx, db); err != nil {
					t.Fatal(err)
				}

				wantRevision := 4
				switch variant {
				case "provisioned":
					exec("UPDATE ai_profiles SET revision=1 WHERE id=$1", small)
					wantRevision = 1
				case "model":
					exec(`UPDATE ai_profiles SET "primary"=jsonb_set("primary",'{model,model}','"deepseek/deepseek-v4.1-flash-1017"') WHERE id=$1`, small)
				case "controls":
					exec(`UPDATE ai_profiles SET "primary"=jsonb_set("primary",'{model,controls}','{}') WHERE id=$1`, small)
				case "revision":
					exec("UPDATE ai_profiles SET revision=4 WHERE id=$1", small)
				case "fallback":
					exec(`UPDATE ai_profiles SET fallback="primary" WHERE id=$1`, small)
				case "name":
					exec("UPDATE ai_profiles SET name='Custom' WHERE id=$1", small)
				case "grant":
					exec("UPDATE ai_profiles SET agent_grant_id=$2 WHERE id=$1", small, alternate)
				case "deleted":
					exec("UPDATE ai_profiles SET deleted_at=now() WHERE id=$1", small)
				case "connection":
					exec(`INSERT INTO ai_connections(id,workspace_id,scope,funding,name,provider,status)
						VALUES ($1,$2,'workspace','customer','Custom','openrouter','connected')`, alternate, workspace)
					exec(`UPDATE ai_profiles SET "primary"=jsonb_set("primary",'{connection_id}',to_jsonb($2::text)) WHERE id=$1`, small, alternate)
				}

				// A different explicit model on a linked agent or version stays intact.
				for _, table := range []string{"agents", "agent_versions"} {
					exec("UPDATE " + table + " SET model='explicit' WHERE id='00000000-0000-0000-0000-000000000013'")
				}
				snapshot := func() string {
					t.Helper()
					var value string
					err := db.QueryRowContext(ctx, `SELECT jsonb_build_array(
						(SELECT jsonb_agg(to_jsonb(p) ORDER BY id) FROM ai_profiles p),
						(SELECT jsonb_agg(to_jsonb(c) ORDER BY id) FROM ai_connections c),
						(SELECT jsonb_agg(to_jsonb(a) ORDER BY id) FROM agents a),
						(SELECT jsonb_agg(to_jsonb(v) ORDER BY id) FROM agent_versions v),
						(SELECT jsonb_agg(to_jsonb(r) ORDER BY id) FROM agent_runs r),
						(SELECT jsonb_agg(to_jsonb(w) ORDER BY id) FROM workspace_agent_preset_versions w))::text`).Scan(&value)
					if err != nil {
						t.Fatal(err)
					}
					return value
				}
				before := snapshot()
				exec("DELETE FROM schema_migrations WHERE version='20261218183003812320'")
				if err := Up(ctx, db); err != nil {
					t.Fatal(err)
				}
				after := snapshot()
				if variant == "shipped" || variant == "provisioned" || variant == "consolidated" {
					const want = "deepseek/deepseek-v4.1-flash-1214:nitro"
					connection := model.StandardAIConnectionID(workspace, "openrouter")
					if variant == "consolidated" {
						connection = alternate
					}
					var revision int
					var route, conn string
					if err := db.QueryRowContext(ctx, `SELECT revision,"primary"->'model'->>'model',"primary"->>'connection_id' FROM ai_profiles WHERE id=$1`, small).Scan(&revision, &route, &conn); err != nil {
						t.Fatal(err)
					}
					if revision != wantRevision || route != want || conn != connection {
						t.Fatalf("revision=%d route=%s connection=%s", revision, route, conn)
					}
					for table, steps := range map[string]int{"agents": 88, "agent_versions": 77} {
						var actual, explicit string
						var limit int
						if err := db.QueryRowContext(ctx, "SELECT model,(execution_config->>'max_tool_steps')::int FROM "+table+" WHERE id='00000000-0000-0000-0000-000000000010'").Scan(&actual, &limit); err != nil {
							t.Fatal(err)
						}
						if err := db.QueryRowContext(ctx, "SELECT model FROM "+table+" WHERE id='00000000-0000-0000-0000-000000000013'").Scan(&explicit); err != nil {
							t.Fatal(err)
						}
						if actual != want || limit != steps || explicit != "explicit" {
							t.Fatalf("%s model=%s steps=%d explicit=%s", table, actual, limit, explicit)
						}
					}
					var accepted, copied string
					if err := db.QueryRowContext(ctx, "SELECT input->>'model_name', (SELECT model FROM workspace_agent_preset_versions) FROM agent_runs").Scan(&accepted, &copied); err != nil {
						t.Fatal(err)
					}
					if accepted != "accepted-old-model" || copied == want {
						t.Fatal("accepted run or copied preset changed")
					}
				} else if before != after {
					t.Fatal("customized profile or related rows changed")
				}
				data, err := migrationFiles.ReadFile("sql/20261218183003812320_deepseek_flash_1214.sql")
				if err != nil {
					t.Fatal(err)
				}
				exec(string(data))
				if snapshot() != after {
					t.Fatal("non-idempotent migration")
				}
			})
		})
	}
}
