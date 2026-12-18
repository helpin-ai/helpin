//go:build integration

package dbmigrate

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestCoverageResolutionPostgresBackfill(t *testing.T) {
	dsn := os.Getenv("COVERAGE_RUN_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set COVERAGE_RUN_TEST_POSTGRES_DSN to a disposable migrated PostgreSQL database")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	// Shadow all referenced tables so the repair can only see these fixtures.
	if _, err := tx.ExecContext(ctx, `
		CREATE TEMP TABLE support_coverage_gaps AS SELECT * FROM public.support_coverage_gaps WITH NO DATA;
		CREATE TEMP TABLE support_coverage_gap_articles (LIKE public.support_coverage_gap_articles INCLUDING ALL);
		CREATE TEMP TABLE docs_documents (id uuid, workspace_id uuid);
		INSERT INTO docs_documents VALUES (gen_random_uuid(), gen_random_uuid());
		INSERT INTO support_coverage_gaps (id, workspace_id, status, issue_resolved, closed_at, status_changed_at,
		    closed_evidence_count, result_document_id, rejection_reason, metadata)
		SELECT gen_random_uuid(), d.workspace_id, s.status, s.flag, s.closed, now(), 7, d.id, 'reason',
			'{"observation_signature":"keep","recurrence_reopened":true,"recurrence_watch":true}'::jsonb
		FROM docs_documents d CROSS JOIN (VALUES
			('open', true, now()), ('done', NULL, NULL), ('done', false, now() - interval '1 day'),
			('rejected', true, NULL), ('merged', NULL, NULL)
		) s(status, flag, closed);
		INSERT INTO support_coverage_gaps (id, workspace_id, status, metadata)
		SELECT gen_random_uuid(), workspace_id, 'open', '{"observation_signature":"keep"}'::jsonb FROM docs_documents;`); err != nil {
		t.Fatal(err)
	}
	repair, err := os.ReadFile("sql/20261217152303614987_support_resolution_state.sql")
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 2; i++ {
		if _, err := tx.ExecContext(ctx, string(repair)); err != nil {
			t.Fatal(err)
		}
		var ok bool
		err := tx.QueryRowContext(ctx, `
			SELECT count(*) = 6 AND bool_and(metadata->>'observation_signature' = 'keep')
			AND count(*) FILTER (WHERE status='open' AND issue_resolved IS NULL AND status_changed_at IS NULL) = 1
			AND count(*) FILTER (WHERE status='open' AND NOT issue_resolved AND closed_at IS NULL
				AND closed_evidence_count IS NULL AND result_document_id IS NULL AND rejection_reason IS NULL
				AND NOT metadata ? 'recurrence_watch') = 1
			AND count(*) FILTER (WHERE status='done' AND issue_resolved AND closed_at IS NOT NULL
				AND closed_evidence_count = 7 AND result_document_id IS NOT NULL AND rejection_reason IS NULL
				AND NOT metadata ? 'recurrence_reopened' AND metadata ? 'recurrence_watch') = 2
			AND count(*) FILTER (WHERE status='done' AND closed_at = now() - interval '1 day') = 1
			AND count(*) FILTER (WHERE status='rejected' AND NOT issue_resolved AND closed_at = status_changed_at
				AND result_document_id IS NULL AND rejection_reason='reason') = 1
			AND count(*) FILTER (WHERE status='merged' AND issue_resolved IS NULL AND closed_at IS NULL
				AND result_document_id IS NOT NULL AND metadata ? 'recurrence_reopened') = 1
			AND (SELECT count(*) FROM support_coverage_gap_articles) = 2
			FROM support_coverage_gaps`).Scan(&ok)
		if err != nil || !ok {
			t.Fatalf("unexpected resolution state after repair %d: ok=%v err=%v", i, ok, err)
		}
	}
}
